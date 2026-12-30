package link

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestLateWorkspaceAndSeparateCompletion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.sqlite")
	open := func() *Notifier {
		s, e := Open(path, "my")
		if e != nil {
			t.Fatal(e)
		}
		n, e := s.Notifications("", "")
		if e != nil {
			t.Fatal(e)
		}
		return n
	}
	n := open()
	owner := Device{Role: "owner", ID: "tester"}
	next := func(b Batch, ready, allowed, pending bool) Batch {
		raw, _ := json.Marshal(map[string]any{"latest": true, "immediate": true, "separate": true, "review": b.Review, "epoch": b.Epoch, "after": b.After})
		v, e := n.Native.Wait(t.Context(), owner, "native.wait", raw, projectAccess(func(string) bool { return allowed }), func(_, thread, kind string) bool { return pending }, func(string, string) bool { return ready })
		if e != nil {
			t.Fatal(e)
		}
		return v.(Batch)
	}
	b := next(Batch{}, false, true, true)
	n.NativeSender("private", true)("approval", "chat")
	n.Store.Close()
	n = open()
	defer n.Store.Close()
	a := next(b, false, true, true)
	if len(a.Review) != 1 || len(a.Events) != 0 || a.After != 1 {
		t.Fatal(a)
	}
	for _, v := range []Batch{next(a, true, false, true), next(a, true, true, false)} {
		if len(v.Events)+len(v.Review) != 0 {
			t.Fatal(v)
		}
	}
	c := next(a, true, true, true)
	if len(c.Events) != 1 || len(c.Review) > 0 || c.After != a.After {
		t.Fatal(c)
	}
	send := n.NativeSender("", false)
	send("question", "chat")
	send("finished", "chat")
	x := next(c, true, true, true)
	if len(x.Events) != 2 || x.Events[0].Kind != "question" || x.Events[1].Kind != "finished" {
		t.Fatal(x)
	}
	send("clear", "chat")
	x = next(x, true, true, false)
	if len(x.Events) != 1 || x.Events[0].Kind != "clear" {
		t.Fatal(x)
	}
}

func TestDeferredQuestionSurvivesCompletion(t *testing.T) {
	n, c := channelFixture(t)
	if err := n.Store.UseHostChannels("lan"); err != nil {
		t.Fatal(err)
	}
	w := n.channels.workers[c.ID]
	w.running = true
	w.fallback = true
	d := Device{Role: "owner", ID: "tester"}
	n.Native.Next(t.Context(), d, "native.wait", json.RawMessage("{\"immediate\":true,\"receiving\":true}"), nil)
	send := n.NativeSender("", false)
	send("question", "chat")
	n.enqueue("question", "chat")
	send("finished", "chat")
	n.enqueue("finished", "chat")
	if len(w.queue) != 2 || w.queue[0].due.Sub(w.queue[0].created) != 2*time.Minute {
		t.Fatal(w.queue)
	}
	q := w.queue[0]
	if q.seq == 0 {
		t.Fatal("missing event id")
	}
	w.queue = nil
	n.RestoreDeferred(t.Context(), func(_, thread, kind string) (bool, bool) { return true, thread == "chat" && kind == "question" })
	if len(w.queue) != 1 || w.queue[0].seq != q.seq {
		t.Fatal(w.queue)
	}
	receipt := func(device Device, state string) {
		raw, _ := json.Marshal(map[string]any{"epoch": n.Native.epoch, "after": q.seq, "receipts": []map[string]any{{"seq": q.seq, "state": state}}})
		n.ReceiveNotices(device, raw)
	}
	receipt(Device{Role: "operator"}, "failed")
	receipt(d, "submitted")
	if w.queue[0].due.IsZero() {
		t.Fatal("early fallback")
	}
	receipt(d, "muted")
	if !w.queue[0].due.IsZero() {
		t.Fatal("ignored muted receipt")
	}
	send("clear", "chat")
	if stored, err := n.deferredRequests(); err != nil || len(stored)+len(w.queue) != 0 {
		t.Fatal(stored, w.queue, err)
	}
}
