package link

import (
	"context"
	"encoding/json"
	push "github.com/SherClockHolmes/webpush-go"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPersistentStorageAndPush(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device.sqlite")
	s, e := Open(path, "alpha")
	if e != nil {
		t.Fatal(e)
	}
	if f, err := os.Stat(path); err != nil || f.Mode().Perm() != 0600 {
		t.Fatal("private database mode")
	}
	n, e := s.Notifications("ops@example.org", "")
	if e != nil || n.Public == "" {
		t.Fatal("missing VAPID pair", e)
	}
	for _, bad := range []string{"http://web.push.apple.com", "https://localhost/", "https://fcm.googleapis.com.invalid/", "https://web.push.apple.com:9090/"} {
		if validEndpoint(bad) {
			t.Fatal(bad)
		}
	}
	s.record("123456789012", Request{Op: "action", Body: json.RawMessage(`{"action":{"kind":"send","text":"private"}}`)}, true)
	s.Close()
	s, e = Open(path, "alpha")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	next, e := s.Notifications("ops@example.org", "")
	if e != nil || n.Public != next.Public {
		t.Fatal("push keys changed across restart")
	}
	log, e := s.Audit()
	if e != nil || len(log) != 1 || log[0].Op != "action.send" || log[0].Device != "789012" {
		t.Fatal("unexpected log", e)
	}
	other, e := Open(path, "beta")
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	if list, e := other.Audit(); e != nil || len(list) != 0 {
		t.Fatal("foreign events")
	}
}
func TestWebhookPrivacy(t *testing.T) {
	got := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- string(b)
	}))
	defer srv.Close()
	n := Notifier{Webhook: srv.URL}
	n.Notify("approval", "private-thread")
	select {
	case body := <-got:
		if body != `{"event":"approval"}` {
			t.Fatal("unexpected payload")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing callback")
	}
}

type simulatedPush func(*http.Request) (*http.Response, error)

func (f simulatedPush) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPushAcceptanceAndExpiration(t *testing.T) {
	s, err := Open(":memory:", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	n, err := s.Notifications("test@example.invalid", "")
	if err != nil {
		t.Fatal(err)
	}
	_, pub, err := push.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	subscription := func(path string) []byte {
		b, _ := json.Marshal(map[string]any{"endpoint": "https://web.push.apple.com/" + path, "keys": map[string]string{"auth": "AAECAwQFBgcICQoLDA0ODw", "p256dh": pub}})
		return b
	}
	first, other := subscription("first"), subscription("other")
	for _, id := range []string{"first", "other", "reader"} {
		role := "owner"
		if id == "reader" {
			role = "reader"
		}
		_, err = s.db.Exec("INSERT INTO devices(id,scope,role,invite) VALUES(?,?,?,0)", id, s.scope, role)
		if err != nil {
			t.Fatal(err)
		}
	}
	if n.Subscribe("first", first) != nil || n.Subscribe("other", other) != nil || n.Subscribe("reader", first) == nil || n.Subscribe("missing", first) == nil {
		t.Fatal("owner enrollment")
	}
	if !n.HasSubscription("first") || n.HasSubscription("reader") || n.HasSubscription("missing") {
		t.Fatal("wrong saved subscription status")
	}
	requests, status := 0, 201
	n.transport = simulatedPush(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		requests++
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != "POST" || r.URL.Path != "/first" || len(body) < 100 || strings.Contains(string(body), "private-thread") || r.Header.Get("Content-Encoding") != "aes128gcm" || !strings.Contains(r.Header.Get("Authorization"), n.Public) {
			t.Error("unexpected web push request")
		}
		if requests == 1 && r.Header.Get("TTL") != "120" || requests > 1 && r.Header.Get("TTL") != "600" || requests <= 2 && r.Header.Get("Urgency") != "high" {
			t.Error("unexpected TTL or priority")
		}
		return &http.Response{StatusCode: status, Body: http.NoBody}, nil
	})
	ctx := context.Background()
	if n.Test(ctx, "first", first, "invalid") != "failed" || n.Test(ctx, "first", first, strings.Repeat("x", 24)) != "failed" || requests != 0 {
		t.Fatal("invalid receipt id was accepted")
	}
	if n.Matches("other", first) || n.Test(ctx, "first", other, "") != "expired" || requests != 0 {
		t.Fatal("cross-device delivery")
	}
	if !n.Matches("first", first) || n.Test(ctx, "first", first, Random(12)) != "accepted" || requests != 1 {
		t.Fatal("push not accepted")
	}
	status = 503
	if n.deliver(ctx, "first", string(first), pushMessage{Event: "approval", Thread: "private-thread"}) != "failed" || !n.Matches("first", first) {
		t.Fatal("temporary error removed the subscription")
	}
	status = 410
	if n.deliver(ctx, "first", string(first), pushMessage{Event: "done", Thread: "private-thread"}) != "expired" || n.Matches("first", first) || !n.Matches("other", other) || requests != 3 {
		t.Fatal("subscription cleanup")
	}
	if n.HasSubscription("first") || !n.HasSubscription("other") {
		t.Fatal("expiration crossed devices")
	}
	if err := s.Revoke("other"); err != nil || n.Test(ctx, "other", other, "") != "expired" || requests != 3 {
		t.Fatal("revoked device")
	}
}

// Probe delivery destinations with a local transport; no payload leaves the test.
func TestAutomaticFolderNotificationsOnlyReachOwners(t *testing.T) {
	store, err := Open(":memory:", "test")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	n, err := store.Notifications("test@example.invalid", "")
	if err != nil {
		t.Fatal(err)
	}
	_, pub, err := push.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"owner", "operator"} {
		_, err = store.db.Exec("INSERT INTO devices(id,scope,role,invite) VALUES(?,?,?,0)", role, "test", role)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]any{"endpoint": "https://web.push.apple.com/" + role, "keys": map[string]string{"auth": "AAECAwQFBgcICQoLDA0ODw", "p256dh": pub}})
		if n.Subscribe(role, body) != nil {
			t.Fatal("subscribe")
		}
	}
	destinations := make(chan string, 4)
	n.transport = simulatedPush(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		destinations <- r.URL.Path
		return &http.Response{StatusCode: 201, Body: http.NoBody}, nil
	})
	n.NotifyOwners("done", "owner-only-thread")
	select {
	case path := <-destinations:
		if path != "/owner" {
			t.Fatal("operator notified")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("owner not notified")
	}
	select {
	case <-destinations:
		t.Fatal("duplicate or out-of-scope notification")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestLegacyWebhookDoesNotBlockWebPush(t *testing.T) {
	s, err := Open(":memory:", "demo")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	n, err := s.Notifications("test@example.invalid", "https://legacy.example.org/hook")
	if err != nil {
		t.Fatal(err)
	}
	_, pub, err := push.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("INSERT INTO devices(id,scope,role,invite) VALUES('me','demo','owner',0)"); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"endpoint": "https://web.push.apple.com/demo", "keys": map[string]string{"auth": "AAECAwQFBgcICQoLDA0ODw", "p256dh": pub}})
	if err := n.Subscribe("me", b); err != nil {
		t.Fatal(err)
	}
	arrived, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	pushed := make(chan string, 1)
	n.transport = simulatedPush(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		if r.URL.Host == "legacy.example.org" {
			payload, _ := io.ReadAll(r.Body)
			if string(payload) != `{"event":"done"}` {
				t.Error("legacy contract")
			}
			close(arrived)
			<-release
		} else {
			pushed <- r.Header.Get("Urgency")
		}
		return &http.Response{StatusCode: 201, Body: http.NoBody}, nil
	})
	n.Notify("failed", "private")
	select {
	case <-arrived:
	case <-time.After(2 * time.Second):
		t.Fatal("legacy request missing")
	}
	select {
	case urgency := <-pushed:
		if urgency != "high" {
			t.Fatal("wrong urgency", urgency)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked push")
	}
}
