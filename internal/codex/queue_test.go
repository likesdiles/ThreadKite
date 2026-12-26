package codex

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"
)

func TestLiveMobileQueue(t *testing.T) {
	for _, mode := range []string{"native", "local"} {
		t.Run(mode, func(t *testing.T) { verifyQueue(t, mode) })
	}
}
func verifyQueue(t *testing.T, mode string) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires codex CLI")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 22*time.Second)
	defer cancel()
	lab, err := StartLab(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lab.Close()
	phone, err := Dial(ctx, lab.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	w := &Workspace{Client: phone, Root: Root(lab.Dir), Control: true}
	w.Start()
	s, err := w.Open(ctx, lab.ID)
	if err != nil {
		t.Fatal(err)
	}
	if mode == "local" {
		s.mu.Lock()
		s.queueMode = "local"
		s.mu.Unlock()
	}
	queue := func(device string) []Prompt {
		t.Helper()
		v, e := w.Timeline(ctx, lab.ID, 0, "", QueueAccess{Device: device})
		if e != nil {
			t.Fatal(e)
		}
		d := v.(State)
		if d.QueueMode != mode {
			t.Fatalf("mode %s expected %s", d.QueueMode, mode)
		}
		return d.Queue
	}
	snapshot := func() State {
		t.Helper()
		d, e := s.Mobile(ctx)
		if e != nil {
			t.Fatal(e)
		}
		return d
	}
	st := snapshot()
	for len(st.Approvals) == 0 {
		time.Sleep(25 * time.Millisecond)
		st = snapshot()
	}
	before := st.Turns[len(st.Turns)-1].ID
	action := func(device, kind, key, text string) {
		t.Helper()
		a := Action{Kind: kind, Nonce: RandomKey(), Turn: before, Key: key, Text: text}
		active := func(id string) bool { return true }
		if err := s.ActFor(ctx, a, QueueAccess{Device: device}, active); err != nil {
			t.Fatal(kind, err)
		}
		if err := s.ActFor(ctx, a, QueueAccess{Device: device}, active); err != ErrStale {
			t.Fatal("duplicate accepted")
		}
	}
	action("phone", "queue", "", "A")
	action("other", "queue", "", "revoked")
	action("phone", "queue", "", "B")
	action("phone", "queue", "", "cancel")
	mine := queue("phone")
	if len(mine) != 3 {
		t.Fatal("device isolation")
	}
	action("phone", "remove", mine[2].Key, "")
	action("phone", "first", mine[1].Key, "")
	action("phone", "edit", mine[0].Key, "edited")
	if err := s.ActFor(ctx, Action{Kind: "remove", Key: mine[1].Key, Nonce: RandomKey()}, QueueAccess{Device: "other"}, func(string) bool { return true }); err != ErrStale {
		t.Fatal("removed another device's prompt")
	}
	w.DropPrompts("other")
	for _, id := range []string{"", "other", "phone"} {
		result, err := w.Timeline(ctx, lab.ID, 0, "", QueueAccess{Device: id})
		if err != nil {
			t.Fatal(err)
		}
		d := result.(State)
		if (id != "phone" && len(d.Queue) > 0) || (id == "phone" && (len(d.Queue) != 2 || d.Queue[0].Text != "B" || d.Queue[1].Text != "edited")) {
			t.Fatal("wrong queue", id)
		}
	}
	action("phone", "accept", st.Approvals[0].Key, "")
	// No browser polls while the queue drains.
	for n := 0; n < 3; {
		select {
		case <-ctx.Done():
			t.Fatal("queue stopped", n)
		case ev := <-lab.Client.Events():
			if ev.Method == "turn/completed" {
				n++
			}
		}
	}
	st = snapshot()
	var sent []string
	for _, turn := range st.Turns {
		if turn.ID == before {
			continue
		}
		for _, item := range turn.Items {
			if item.Type == "userMessage" {
				sent = append(sent, item.Content[0].Text)
			}
		}
	}
	if !slices.Equal(sent, []string{"B", "edited"}) {
		t.Fatal(sent)
	}
	if len(queue("phone")) != 0 {
		t.Fatal("did not drain")
	}
	s.advanceQueue(before)
	if err := s.Act(ctx, Action{Kind: "send", SteerOnly: true, Text: "too late", Nonce: RandomKey(), Turn: st.Turns[len(st.Turns)-1].ID}); err != ErrStale {
		t.Fatal("supplement unexpectedly started a new turn")
	}
	if err := s.ActFor(ctx, Action{Kind: "queue", Turn: before, Nonce: RandomKey(), Text: "late"}, QueueAccess{Device: "phone"}, func(string) bool { return true }); err != ErrStale {
		t.Fatal("stale prompt accepted")
	}
}
