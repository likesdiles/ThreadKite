package link

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	push "github.com/SherClockHolmes/webpush-go"
)

func TestQuotaOptInScopeAndReplay(t *testing.T) {
	s, err := Open(":memory:", "test")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	n, err := s.Notifications("", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []struct{ id, role, scope string }{{"a", "owner", "test"}, {"b", "owner", "test"}, {"c", "operator", "test"}, {"d", "owner", "other"}} {
		if _, err := s.db.Exec("INSERT INTO devices(id,scope,role,invite) VALUES(?,?,?,0)", d.id, d.scope, d.role); err != nil {
			t.Fatal(err)
		}
	}
	if s.AnyQuotaAlerts() || s.SetQuotaAlerts("c", true) != Denied || s.SetQuotaAlerts("d", true) != Denied {
		t.Fatal("unrequested or foreign subscription")
	}
	if s.SetQuotaAlerts("a", true) != nil || !s.AnyQuotaAlerts() {
		t.Fatal("opt in")
	}
	a := Device{ID: "a", Role: "owner"}
	start := readBatch(t, &n.Native, a, Batch{})
	n.NotifyQuota("quota5h20")
	n.NotifyQuota("quotaWeek10")
	n.NotifyQuota("invalid")
	if got := readBatch(t, &n.Native, a, start); len(got.Events) != 2 {
		t.Fatal(got)
	}
	n.Native.Sender("", false)("done", "normal")
	for _, other := range []Device{{ID: "b", Role: "owner"}, {ID: "c", Role: "operator"}, {ID: "a", Role: "operator"}} {
		if got := readBatch(t, &n.Native, other, start); len(got.Events) != 1 || got.Events[0].Kind != "done" {
			t.Fatal("foreign quota")
		}
	}
	got := compactNative([]Event{{Kind: "quota5h20"}, {Kind: "quotaWeek10"}, {Kind: "quota5h10"}, {Kind: "quotaRestored"}})
	if len(got) != 3 || got[0].Kind != "quotaWeek10" || got[1].Kind != "quota5h10" {
		t.Fatal(got)
	}
	n.Native.ClearQuota("a")
	if got := readBatch(t, &n.Native, a, start); len(got.Events) != 1 || got.Events[0].Kind != "done" {
		t.Fatal("stale after opt-out")
	}
	n.NotifyQuota("quotaWeek20")
	n.ClearQuotas()
	if got := readBatch(t, &n.Native, a, start); len(got.Events) != 1 || got.Events[0].Kind != "done" {
		t.Fatal("stale after switching account")
	}
	if s.Revoke("a") != nil || s.AnyQuotaAlerts() {
		t.Fatal("revoked")
	}
}

func TestQuotaPushDestinationsAndFallback(t *testing.T) {
	s, err := Open(":memory:", "test")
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
	for _, id := range []string{"accepted", "expired", "silent", "operator"} {
		role := "owner"
		if id == "operator" {
			role = "operator"
		}
		if _, err = s.db.Exec("INSERT INTO devices(id,scope,role,invite) VALUES(?,?,?,0)", id, "test", role); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]any{"endpoint": "https://web.push.apple.com/" + id, "keys": map[string]string{"auth": "AAECAwQFBgcICQoLDA0ODw", "p256dh": pub}})
		if n.Subscribe(id, body) != nil {
			t.Fatal("subscribe")
		}
		if id == "accepted" || id == "expired" {
			if err = s.SetQuotaAlerts(id, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	// All requests stay on this mock transport. An expired endpoint must
	// fall back only to its own direct receiver, without a second push.
	sent := make(chan string, 8)
	n.transport = simulatedPush(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		sent <- r.URL.Path
		code := http.StatusCreated
		if r.URL.Path == "/expired" {
			code = http.StatusGone
		}
		return &http.Response{StatusCode: code, Body: http.NoBody}, nil
	})
	expired := Device{ID: "expired", Role: "owner"}
	start := readBatch(t, &n.Native, expired, Batch{})
	n.NotifyQuota("quotaWeek10")
	seen := map[string]int{}
	for range 2 {
		select {
		case path := <-sent:
			seen[path]++
		case <-time.After(3 * time.Second):
			t.Fatal("missing push")
		}
	}
	if seen["/accepted"] != 1 || seen["/expired"] != 1 {
		t.Fatal("wrong destinations", seen)
	}
	if got := readBatch(t, &n.Native, expired, start); len(got.Events) != 1 || got.Events[0].Kind != "quotaWeek10" || n.HasSubscription(expired.ID) {
		t.Fatal("missing direct fallback", got)
	}
	select {
	case <-sent:
		t.Fatal("duplicate or out of scope")
	case <-time.After(100 * time.Millisecond):
	}
	n.Native.Sender("", false)("done", "thread")
	if got := readBatch(t, &n.Native, Device{ID: "accepted", Role: "owner"}, start); len(got.Events) != 1 || got.Events[0].Kind != "done" {
		t.Fatal("duplicate alert after successful push", got)
	}
}
