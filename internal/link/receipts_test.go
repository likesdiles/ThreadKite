package link

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func channelFixture(t *testing.T) (*Notifier, channelInfo) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "receipts.sqlite"), "mine")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if _, err = s.db.Exec("INSERT INTO devices(id,scope,role,invite) VALUES('me','mine','owner',0)"); err != nil {
		t.Fatal(err)
	}
	n, err := s.Notifications("", "")
	if err != nil {
		t.Fatal(err)
	}
	input := json.RawMessage(`{"provider":"webhook","name":"Demo","target":"https://private.example.org/token","events":["failed","question","approval","done"],"enabled":true}`)
	out, err := n.Channels(t.Context(), Device{ID: "me", Role: "owner"}, "channels.save", input)
	if err != nil {
		t.Fatal(err)
	}
	c := out.(channelResponse).Channels[0]
	t.Cleanup(func() {
		n.channels.mu.Lock()
		defer n.channels.mu.Unlock()
		for _, w := range n.channels.workers {
			w.stop()
		}
	})
	return n, c
}

func TestReceiptsBoundedAndPrivate(t *testing.T) {
	n, c := channelFixture(t)
	for i := 0; i < 35; i++ {
		if !n.recordDelivery(c.ID, c.Version, channelReceiptEntry{Event: "done", Result: "accepted", Elapsed: int64(i)}) {
			t.Fatal("missing receipt")
		}
	}
	if n.recordDelivery(c.ID, "old", channelReceiptEntry{Event: "failed", Result: "private"}) {
		t.Fatal("stale receipt")
	}
	list, err := n.history(t.Context(), c.ID)
	if err != nil || len(list) != 20 || list[0].Elapsed != 34 || list[19].Elapsed != 15 {
		t.Fatal("history ordering or retention", err)
	}
	// Requests without an explicit selection do not include history.
	fresh, err := n.Store.Notifications("", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, selected := range []string{"", c.ID, "foreign"} {
		raw, _ := json.Marshal(map[string]string{"historyId": selected})
		out, err := fresh.Channels(t.Context(), Device{ID: "me", Role: "owner"}, "channels.list", raw)
		if err != nil {
			t.Fatal(err)
		}
		v := out.(channelResponse)
		b, _ := json.Marshal(v)
		if (len(v.Receipts) > 0) != (selected == c.ID) || strings.Contains(string(b), "private") || v.Channels[0].Result != "accepted" {
			t.Fatal("receipt exposure")
		}
	}
	if err := n.Store.Revoke("me"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := n.Store.db.QueryRow("SELECT count(*) FROM channel_receipts").Scan(&count); err != nil || count != 0 {
		t.Fatal("receipts outlived creator", count, err)
	}
}

func TestChannelCooldownAndResolution(t *testing.T) {
	n, c := channelFixture(t)
	sent := make(chan string, 8)
	first := true
	n.channels.transport = simulatedPush(func(req *http.Request) (*http.Response, error) {
		var body map[string]string
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if len(body) != 3 || strings.Contains(body["message"], "private") {
			t.Error("unexpected metadata")
		}
		sent <- body["event"]
		if first {
			first = false
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"1"}}, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	})
	receive := func(expected string) {
		t.Helper()
		select {
		case got := <-sent:
			if got != expected {
				t.Fatalf("expected %q got %q", expected, got)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no delivery", expected)
		}
	}
	n.Notify("done", "private-a")
	receive("done")
	deadline := time.Now().Add(2 * time.Second)
	for {
		n.channels.mu.Lock()
		waiting := time.Now().Before(n.channels.workers[c.ID].resume)
		n.channels.mu.Unlock()
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("missing cooldown")
		}
		time.Sleep(5 * time.Millisecond)
	}
	n.Notify("approval", "private-b")
	n.Notify("question", "private-c")
	n.NativeSender("", false)("clear", "private-b")
	n.Notify("approval", "private-d")
	n.Notify("failed", "private-d")
	raw, _ := json.Marshal(c)
	out, err := n.Channels(t.Context(), Device{ID: "me", Role: "owner"}, "channels.test", raw)
	if err != nil || out.(channelResponse).Issue != "cooldown" {
		t.Fatal("bypassed rate limit", err)
	}
	out, err = n.Channels(t.Context(), Device{ID: "me", Role: "owner"}, "channels.list", raw)
	if err != nil {
		t.Fatal(err)
	}
	state := out.(channelResponse).Channels[0]
	if state.Pending != 3 || state.ResumeAt == 0 {
		t.Fatalf("queue %d", state.Pending)
	}
	select {
	case <-sent:
		t.Fatal("ignored retry-after")
	case <-time.After(300 * time.Millisecond):
	}
	receive("question")
	receive("failed")
	receive("done")
	for deadline := time.Now().Add(time.Second); ; {
		list, err := n.history(t.Context(), c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) == 3 {
			if list[0].First != "http:429" || list[0].Result != "accepted" || list[0].Elapsed < 1000 {
				t.Fatal("bad retry entry", list[0])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("receipt missing")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestChannelBackoff(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for _, v := range []struct {
		code   int
		header string
		want   time.Duration
	}{
		{401, "1", 0}, {400, "2", 0}, {429, "", 5 * time.Second}, {429, "14", 14 * time.Second},
		{429, "-1", 5 * time.Second}, {503, now.Add(189 * time.Second).Format(http.TimeFormat), 189 * time.Second},
		{503, "0", time.Second}, {504, "90000", time.Hour}, {502, "", time.Second},
	} {
		if got := channelBackoff(v.code, v.header, now); got != v.want {
			t.Fatalf("%v got %v", v, got)
		}
	}
}

func TestExpiredAlertNeverSentDuringLongCooldown(t *testing.T) {
	n, c := channelFixture(t)
	n.channels.transport = simulatedPush(func(*http.Request) (*http.Response, error) {
		t.Error("sent expired alert")
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	})
	w := n.channels.workers[c.ID]
	w.resume = time.Now().Add(time.Hour)
	w.queue = []pendingAlert{{kind: "done", created: time.Now().Add(-channelTTL)}}
	n.drain(c.ID, w)
	items, err := n.history(t.Context(), c.ID)
	if err != nil || len(items) != 1 || items[0].Result != "expired" {
		t.Fatal(items, err)
	}
}

func TestNativeFallbackPolicy(t *testing.T) {
	n, c := channelFixture(t)
	owner := Device{Role: "owner", ID: "me"}
	raw, _ := json.Marshal(map[string]any{"provider": c.Provider, "name": c.Name, "id": c.ID, "version": c.Version, "enabled": true, "events": c.Events, "fallback": true})
	res, err := n.Channels(t.Context(), owner, "channels.save", raw)
	if err != nil || !res.(channelResponse).Channels[0].Fallback {
		t.Fatal(res, err)
	}
	heartbeat := func(d Device, on bool) {
		body, _ := json.Marshal(map[string]bool{"immediate": true, "receiving": on})
		if _, err := n.Native.Next(t.Context(), d, "native.wait", body, nil); err != nil {
			t.Fatal(err)
		}
	}
	heartbeat(Device{Role: "operator", ID: "other"}, true)
	if n.Native.available(time.Now()) {
		t.Fatal("operator blocked owner fallback")
	}
	heartbeat(owner, true)
	if !n.Native.available(time.Now()) {
		t.Fatal("missing owner lease")
	}
	// Pin the worker for deterministic queue inspection without external I/O.
	w := n.channels.workers[c.ID]
	w.running = true
	n.enqueue("approval", "a")
	n.enqueue("question", "b")
	if len(w.queue) != 2 {
		t.Fatal("missing queued requests")
	}
	now := w.queue[0].created
	if w.queue[0].due.Sub(now) != time.Minute || w.queue[1].due.Sub(w.queue[1].created) != 2*time.Minute {
		t.Fatal("grace period")
	}
	if _, wait := w.next(now, true); wait <= 0 {
		t.Fatal("sent too early")
	}
	n.enqueue("failed", "c")
	if idx, wait := w.next(now, true); wait != 0 || w.queue[idx].kind != "failed" {
		t.Fatal("failure blocked")
	}
	n.enqueue("clear", "a")
	if len(w.queue) != 2 || w.queue[0].requestThread != "b" {
		t.Fatal("already resolved")
	}
	if !w.queue[0].expires().After(w.queue[0].due) {
		t.Fatal("expired before sending")
	}
	heartbeat(owner, false)
	if n.Native.available(time.Now()) {
		t.Fatal("disabled alerts")
	}
	if idx, wait := w.next(now, false); idx != 0 || wait != 0 {
		t.Fatal("offline fallback blocked")
	}
	heartbeat(owner, true)
	if n.Native.available(now.Add(time.Minute)) {
		t.Fatal("expired lease")
	}
}

func TestReplayOnlyPending(t *testing.T) {
	var feed Feed
	send := feed.Sender("", false)
	send("approval", "open")
	send("approval", "closed")
	send("question", "recovered")
	send("clear", "gone")
	for i := range feed.events {
		feed.events[i].At = time.Now().Add(-time.Hour).UnixMilli()
	}
	feed.events[2].recovered = true
	raw, _ := json.Marshal(map[string]any{"epoch": feed.epoch, "latest": true, "immediate": true})
	response, err := feed.Wait(t.Context(), Device{Role: "owner"}, "native.wait", raw, nil, func(_, thread, kind string) bool {
		return thread == "open" && kind == "approval" || thread == "recovered" && kind == "question"
	})
	if err != nil {
		t.Fatal(err)
	}
	batch := response.(Batch)
	if !batch.Gap || batch.After != 4 || len(batch.Events) != 3 || batch.Events[0].Thread != "open" || batch.Events[1].Thread != "recovered" || batch.Events[2].Kind != "clear" {
		t.Fatal(batch)
	}
}

func TestDesktopProjectlessChannelRechecksGrantBeforeDelivery(t *testing.T) {
	n, c := channelFixture(t)
	w := n.channels.workers[c.ID]
	w.running = true // Hold the queue until the local index changes.
	shared := true
	allowed := func() bool { return shared }
	n.NotifyOwnersWhile("approval", "private", allowed)
	n.NotifyOwnersWhile("done", "other", allowed)
	shared = false
	n.NotifyOwnersWhile("question", "removed", allowed)
	if len(w.queue) != 2 {
		t.Fatal("unexpected queued notifications", len(w.queue))
	}
	n.channels.transport = simulatedPush(func(*http.Request) (*http.Response, error) {
		t.Error("sent a notification for a withdrawn conversation")
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	})
	n.drain(c.ID, w)
	if len(w.queue) != 0 || w.running {
		t.Fatal("withdrawn events retained")
	}
}
