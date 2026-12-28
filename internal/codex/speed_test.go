package codex

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSpeedProjectionAndIsolation(t *testing.T) {
	for raw, want := range map[string]string{
		`"priority"`: "fast", `"fast"`: "fast", `"default"`: "standard",
		"null": "standard", "": "", `"private-provider-tier"`: "other", "false": "",
	} {
		if got := speedOf(json.RawMessage(raw)); got != want {
			t.Fatalf("%q: got %q", raw, got)
		}
	}
	s := Session{id: "one", joining: true, changed: make(chan struct{}), revision: 1}
	update := func(id string, settings M) {
		raw, _ := json.Marshal(M{"threadId": id, "threadSettings": settings})
		s.observe(Message{Method: "thread/settings/updated", Params: raw})
	}
	update("two", M{"serviceTier": "fast"})
	if s.revision != 1 || s.speed != "" {
		t.Fatal("another thread changed speed")
	}
	update("one", M{"serviceTier": "priority"})
	s.seedSpeed(json.RawMessage("null"))
	if s.speed != "fast" || s.revision != 2 {
		t.Fatal("stale resume masked new speed")
	}
	s.writable, s.joining = true, false
	update("one", M{"model": "unrelated"})
	if s.speed != "fast" {
		t.Fatal("partial payload cleared speed")
	}
	update("one", M{"serviceTier": nil})
	d, err := s.decorate(State{})
	if err != nil || d.Speed != "standard" {
		t.Fatal("explicit clearing lost", err)
	}
	s.detach()
	update("one", M{"serviceTier": "fast"})
	if s.speed != "" {
		t.Fatal("speed retained after detach")
	}
}

func TestSpeedCatalogAndBoundaries(t *testing.T) {
	root := Root(t.TempDir())
	c := &Client{done: make(chan struct{})}
	mock := &compatRPC{client: c, replies: map[string]M{
		"model/list": {"data": []M{
			{"model": "one", "serviceTiers": []M{{"id": "priority", "description": "private-description"}}},
			{"model": "two", "additionalSpeedTiers": []string{"fast"}},
			{"model": "three", "serviceTiers": []M{}},
			{"model": "legacy"},
		}},
		"config/read": {"config": M{"service_tier": "fast", "secret": "private"}},
		"thread/read": {"thread": M{"id": "one", "cwd": root}},
	}}
	c.ws = mock
	w := Workspace{Client: c, Root: root, Control: true}
	models, err := w.Models(t.Context(), "")
	if err != nil || len(models) != 4 || models[0].Fast == nil || !*models[0].Fast || models[1].Fast == nil || !*models[1].Fast || models[2].Fast == nil || *models[2].Fast || models[3].Fast != nil {
		t.Fatal("model capabilities", err)
	}
	b, _ := json.Marshal(models)
	if strings.Contains(string(b), "private") || w.NewThreadSpeed(t.Context()) != "fast" {
		t.Fatal("default or payload")
	}
	s := &Session{id: "one", client: c, allowed: w.allowed, speed: "standard", changed: make(chan struct{})}
	act := func(speed string) error {
		return s.Act(t.Context(), Action{Kind: "speed", Speed: speed, Nonce: RandomKey()})
	}
	if act("fast") == nil {
		t.Fatal("reader changed settings")
	}
	s.writable = true
	if act("injected") == nil {
		t.Fatal("accepted arbitrary tier")
	}
	s.running = true
	if act("fast") == nil {
		t.Fatal("allowed during running turn")
	}
	s.running = false
	thread := mock.replies["thread/read"]["thread"].(M)
	thread["status"] = M{"type": "active"}
	before := mock.calls
	if act("fast") != ErrStale || mock.calls != before+1 {
		t.Fatal("changed settings before a desktop turn notification arrived")
	}
	thread["status"] = M{"type": "idle"}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if s.Act(ctx, Action{Kind: "speed", Speed: "fast", Nonce: RandomKey()}) == nil || s.speed != "standard" {
		t.Fatal("empty acknowledgement published as confirmed speed")
	}
	w.SetGroup(nil)
	for _, reply := range []M{
		{"thread": thread}, {"thread": thread, "serviceTier": "default"},
	} {
		mock.replies["thread/start"] = reply
		before = mock.calls
		id, err := w.New(t.Context(), Action{Text: "keep draft", Nonce: RandomKey(), Speed: "fast"})
		if _, rejected := err.(requestRejection); !rejected || id != "" || mock.calls != before+1 {
			t.Fatal("submitted a turn without confirmation of the requested tier")
		}
	}
}

// A second real App Server client changes settings while the shared session
// has a pending approval. No turn or approval is submitted from the phone.
func TestLiveDesktopSpeed(t *testing.T) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires codex CLI")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	lab, err := StartLab(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lab.Close()
	c, err := Dial(ctx, lab.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	w := Workspace{Client: c, Root: Root(lab.Dir), Control: true}
	w.Start()
	for {
		turns, err := c.lastTurn(ctx, lab.ID)
		if err == nil && len(turns) > 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("no materialized turn")
		case <-time.After(40 * time.Millisecond):
		}
	}
	s, err := w.Open(ctx, lab.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tier any
		want string
	}{{"priority", "fast"}, {nil, "standard"}} {
		if _, err = lab.Client.Call(ctx, "thread/settings/update", M{"threadId": lab.ID, "serviceTier": tc.tier}); err != nil {
			t.Fatal(err)
		}
		for {
			d, err := s.Mobile(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if d.Speed == tc.want {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatalf("got %q want %q", d.Speed, tc.want)
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
}
