package link

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	push "github.com/SherClockHolmes/webpush-go"
)

type Notifier struct {
	quotaMu                           sync.Mutex
	quotaVersion                      uint64
	channels                          channelHub
	Native                            Feed
	Store                             *Store
	transport                         http.RoundTripper
	Public, private, Contact, Webhook string
}

func (s *Store) Notifications(contact, webhook string) (*Notifier, error) {
	n := &Notifier{Store: s, Contact: contact, Webhook: webhook}
	if err := n.Native.restore(s); err != nil {
		return nil, err
	}
	if err := n.loadChannels(); err != nil {
		return nil, err
	}
	if contact == "" {
		return n, nil
	}
	priv, pub, e := push.GenerateVAPIDKeys()
	if e != nil {
		return nil, e
	}
	if _, e = s.db.Exec("INSERT OR IGNORE INTO config VALUES ('vapid',?)", priv+"."+pub); e != nil {
		return nil, e
	}
	var pair string
	if e = s.db.QueryRow("SELECT v FROM config WHERE k='vapid'").Scan(&pair); e != nil {
		return nil, e
	}
	n.private, n.Public, _ = strings.Cut(pair, ".")
	return n, nil
}
func validEndpoint(raw string) bool {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	h := u.Hostname()
	return h == "fcm.googleapis.com" || h == "web.push.apple.com" || strings.HasSuffix(h, ".push.apple.com") || h == "updates.push.services.mozilla.com" || strings.HasSuffix(h, ".notify.windows.com")
}
func (n *Notifier) parse(b []byte) (push.Subscription, bool) {
	var sub push.Subscription
	ok := n.Public != "" && len(b) <= 4096 && json.Unmarshal(b, &sub) == nil && sub.Keys.Auth != "" && sub.Keys.P256dh != "" && validEndpoint(sub.Endpoint)
	return sub, ok
}

func (n *Notifier) Subscribe(id string, b []byte) error {
	if string(b) == "null" {
		b = []byte{}
	} else if _, ok := n.parse(b); !ok {
		return fmt.Errorf("invalid subscription")
	}
	r, e := n.Store.db.Exec("UPDATE devices SET push=? WHERE scope=? AND id=? AND invite=0 AND role IN ('owner','operator')", string(b), n.Store.scope, id)
	if e != nil {
		return e
	}
	if rows, _ := r.RowsAffected(); rows != 1 {
		return Denied
	}
	return nil
}

func (n *Notifier) subscription(id string) string {
	var value string
	if n.Store.db.QueryRow("SELECT push FROM devices WHERE scope=? AND id=? AND invite=0 AND role IN ('owner','operator')", n.Store.scope, id).Scan(&value) != nil {
		return ""
	}
	return value
}

// HasSubscription lets the direct receiver skip querying the browser's
// push provider when this device has nothing registered on the agent.
func (n *Notifier) HasSubscription(id string) bool {
	_, ok := n.parse([]byte(n.subscription(id)))
	return ok
}

// Check both ends without returning a saved push endpoint to the browser.
func (n *Notifier) Matches(id string, b []byte) bool {
	current, ok := n.parse(b)
	if !ok {
		return false
	}
	saved, ok := n.parse([]byte(n.subscription(id)))
	return ok && saved.Endpoint == current.Endpoint && saved.Keys.P256dh == current.Keys.P256dh && saved.Keys.Auth == current.Keys.Auth
}

func (n *Notifier) client() *http.Client {
	return &http.Client{Transport: n.transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type pushMessage struct {
	Event  string `json:"event"`
	Thread string `json:"thread"`
	TestID string `json:"testId,omitempty"`
}

func (n *Notifier) deliver(ctx context.Context, id, value string, message pushMessage) string {
	sub, ok := n.parse([]byte(value))
	if !ok || n.subscription(id) != value {
		return "expired"
	}
	data, _ := json.Marshal(message)
	opts := &push.Options{Subscriber: n.Contact, VAPIDPublicKey: n.Public, VAPIDPrivateKey: n.private, HTTPClient: n.client(), TTL: 600}
	if message.Event == "approval" || message.Event == "question" || message.Event == "failed" || message.Event == "test" {
		opts.Urgency = push.UrgencyHigh
	}
	if message.Event == "test" {
		opts.TTL = 120
	}
	res, err := push.SendNotificationWithContext(ctx, data, &sub, opts)
	if err != nil {
		return "failed"
	}
	res.Body.Close()
	if res.StatusCode == 410 || res.StatusCode == 404 {
		n.Store.db.Exec("UPDATE devices SET push='' WHERE scope=? AND id=? AND push=?", n.Store.scope, id, value)
		return "expired"
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "failed"
	}
	return "accepted"
}

// Test only the authenticated browser. Never fan out to webhooks or peers.
func (n *Notifier) Test(ctx context.Context, id string, b []byte, testID string) string {
	// Older clients omit the optional receipt ID. Never forward arbitrary text.
	if testID != "" {
		if len(testID) != 24 {
			return "failed"
		}
		if _, err := hex.DecodeString(testID); err != nil {
			return "failed"
		}
	}
	value := n.subscription(id)
	if !n.Matches(id, b) {
		return "expired"
	}
	return n.deliver(ctx, id, value, pushMessage{Event: "test", TestID: testID})
}

func (n *Notifier) Notify(kind, thread string) {
	n.notify(kind, thread, false, nil)
}
func (n *Notifier) NotifyOwners(kind, thread string) {
	n.notify(kind, thread, true, nil)
}

// NotifyOwnersWhile rechecks a revocable grant before each delayed delivery.
func (n *Notifier) NotifyOwnersWhile(kind, thread string, allowed func() bool) {
	if allowed() {
		n.notify(kind, thread, true, allowed)
	}
}

// Resolution only clears queued requests. Never forward clear externally.
func (n *Notifier) NativeSender(project string, ownerOnly bool) func(string, string) {
	send := n.Native.Sender(project, ownerOnly)
	return func(kind, thread string) {
		switch kind {
		case "remainingQuestion", "remainingApproval":
			n.retainRequest(thread, kind == "remainingQuestion")
			if kind == "remainingQuestion" {
				kind = "question"
			} else {
				kind = "approval"
			}
		case "clear":
			n.enqueue(kind, thread)
		}
		send(kind, thread)
	}
}
func (n *Notifier) notify(kind, thread string, ownersOnly bool, allowed func() bool) {
	n.enqueueWhile(kind, thread, allowed)
	if kind == "finished" {
		kind = "done"
	}
	if n.Webhook != "" && !ownersOnly {
		// A slow legacy endpoint must not delay Web Push.
		go func() {
			ctx, stop := context.WithTimeout(context.Background(), 12*time.Second)
			defer stop()
			client := n.client()
			// Keep the existing two-event webhook contract.
			event := kind
			if event == "question" {
				event = "approval"
			} else if event == "failed" {
				event = "done"
			}
			data, _ := json.Marshal(map[string]string{"event": event})
			req, e := http.NewRequestWithContext(ctx, "POST", n.Webhook, bytes.NewReader(data))
			if e == nil {
				req.Header.Set("Content-Type", "application/json")
				res, err := client.Do(req)
				if err == nil {
					res.Body.Close()
				}
				if err != nil || res.StatusCode >= 300 {
					log.Print("webhook delivery failed")
				}
			}
		}()
	}
	if n.Public == "" {
		return
	}
	go func() {
		ctx, stop := context.WithTimeout(context.Background(), 12*time.Second)
		defer stop()
		rows, e := n.Store.db.QueryContext(ctx, "SELECT id,push FROM devices WHERE scope=? AND invite=0 AND (role='owner' OR (role='operator' AND NOT ?)) AND push<>''", n.Store.scope, ownersOnly)
		if e != nil {
			return
		}
		targets := map[string]string{}
		for rows.Next() {
			var id, v string
			if rows.Scan(&id, &v) == nil {
				targets[id] = v
			}
		}
		rows.Close()
		for id, v := range targets {
			go func() {
				ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
				defer stop()
				if allowed != nil && !allowed() {
					return
				}
				if n.deliver(ctx, id, v, pushMessage{Event: kind, Thread: thread}) == "failed" {
					log.Print("push delivery failed")
				}
			}()
		}
	}()
}
