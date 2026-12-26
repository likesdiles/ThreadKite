package link

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFeedRestartAndScope(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.sqlite")
	open := func(scope string) *Notifier {
		s, err := Open(path, scope)
		if err != nil {
			t.Fatal(err)
		}
		n, err := s.Notifications("", "")
		if err != nil {
			t.Fatal(err)
		}
		if !n.Native.Persistent() {
			t.Fatal("missing storage")
		}
		return n
	}
	owner := Device{ID: "device", Role: "owner"}
	n := open("first")
	baseline := readBatch(t, &n.Native, owner, Batch{})
	send := n.Native.Sender("", false)
	send("approval", "resolved")
	send("done", "resolved")
	send("clear", "resolved")
	send("question", "stale")
	n.Native.Sender("extra", true)("failed", "private")
	n.Native.Sender("gone", true)("done", "gone")
	n.Native.RemoveProject("gone")
	n.Native.publish(Event{Kind: "test", TestID: "test-id", device: owner.ID})
	n.Native.publish(Event{Kind: "quota5h10", device: owner.ID})
	n.Store.Close()
	other := open("other")
	if b := readBatch(t, &other.Native, owner, Batch{}); b.After != 0 || b.Epoch == baseline.Epoch {
		t.Fatal("scope mixup")
	}
	other.Store.Close()
	n = open("first")
	defer n.Store.Close()
	next := func(d Device, c Batch) Batch {
		raw, _ := json.Marshal(map[string]any{"epoch": c.Epoch, "after": c.After, "latest": true, "immediate": true})
		v, e := n.Native.Next(context.Background(), d, "native.wait", raw, func(id string) bool { return id == "extra" || id == "gone" })
		if e != nil {
			t.Fatal(e)
		}
		return v.(Batch)
	}
	b := next(owner, baseline)
	if b.Gap || b.Epoch != baseline.Epoch || b.After != 8 || len(b.Events) != 2 || b.Events[0].Kind != "done" || b.Events[1].Kind != "failed" {
		t.Fatal("restart", b)
	}
	if len(next(owner, b).Events) != 0 || len(next(Device{Role: "operator"}, baseline).Events) != 1 {
		t.Fatal("duplicate or private")
	}
	if newDevice := next(owner, Batch{}); newDevice.After != 8 || len(newDevice.Events) > 0 {
		t.Fatal("backlog on enrollment")
	}
	n.Native.Sender("", false)("question", "stale")
	if live := next(owner, b); len(live.Events) != 1 || live.Events[0].Seq != 9 {
		t.Fatal("new live question")
	}
	if err := n.Store.Reset(); err != nil {
		t.Fatal(err)
	}
	clean := open("first")
	defer clean.Store.Close()
	if head := readBatch(t, &clean.Native, owner, Batch{}); head.After != 9 || len(head.Events) != 0 {
		t.Fatal("retained old events after reset")
	}
	gap := readBatch(t, &clean.Native, owner, baseline)
	raw, _ := json.Marshal(map[string]any{"epoch": gap.Epoch, "after": gap.After, "immediate": true})
	again, err := clean.Native.Next(context.Background(), owner, "native.wait", raw, nil)
	if !gap.Gap || gap.After != 9 || len(gap.Events) != 0 || err != nil || again.(Batch).Gap {
		t.Fatal("gap must resolve in one poll", gap)
	}
	send("done", "after-reset")
	if !n.Native.Persistent() {
		t.Fatal("reset broke the live writer")
	}
}

func TestOperationLossAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.sqlite")
	s, err := Open(path, "scope")
	if err != nil {
		t.Fatal(err)
	}
	enroll := func() string {
		token, e := s.Invite("owner", "owner")
		if e != nil {
			t.Fatal(e)
		}
		id, _, _ := strings.Cut(token, ".")
		if _, e = s.claim(Device{ID: id}, "test"); e != nil {
			t.Fatal(e)
		}
		return id
	}
	id, other := enroll(), enroll()
	nonce := Random(16)
	raw := []byte("never retain private text")
	var count atomic.Int32
	hold := make(chan struct{})
	ready := make(chan struct{})
	submit := func() (any, error) {
		return s.TrackOperation(id, "project", nonce, "start", raw, func() (any, error) {
			count.Add(1)
			close(ready)
			<-hold
			return "original", nil
		})
	}
	done := make(chan error, 1)
	go func() { _, e := submit(); done <- e }()
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("no dispatch")
	}
	if _, e := submit(); !errors.Is(e, ErrUnconfirmed) {
		t.Fatal("duplicate allowed")
	}
	if r, e := s.Receipt(id, "project", nonce); e != nil || r.Status != "pending" {
		t.Fatal(r, e)
	}
	close(hold)
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path, "scope")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if r, e := s.Receipt(id, "project", nonce); e != nil || r.Status != "accepted" || r.Thread != "original" {
		t.Fatal(r, e)
	}
	if got, e := submit(); e != nil || got != "original" || count.Load() != 1 {
		t.Fatal("duplicate on restart", got, e)
	}
	if _, e := s.TrackOperation(id, "project", nonce, "start", []byte("other"), nil); e == nil {
		t.Fatal("collision accepted")
	}
	for _, pair := range [][2]string{{other, "project"}, {id, "different"}} {
		if r, e := s.Receipt(pair[0], pair[1], nonce); e != nil || r.Status != "missing" {
			t.Fatal("leaked receipt")
		}
	}
	lost := Random(16)
	s.TrackOperation(id, "project", lost, "action", raw, func() (any, error) { return nil, context.DeadlineExceeded })
	if r, _ := s.Receipt(id, "project", lost); r.Status != "unknown" {
		t.Fatal("rpc timeout shown as accepted")
	}
	if e := s.Revoke(id); e != nil {
		t.Fatal(e)
	}
	if r, _ := s.Receipt(id, "project", nonce); r.Status != "missing" {
		t.Fatal("receipt retained")
	}
}
