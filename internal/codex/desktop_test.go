package codex

import (
	"encoding/json"
	"testing"
)

func TestRunningCountForSleep(t *testing.T) {
	w := &Workspace{}
	w.SetGroup(nil)
	a, b := w.register("a"), w.register("b")
	a.writable = true
	live := map[string]*Workspace{"a": w, "b": w, "unscoped": nil}
	for _, s := range []*Session{a, b} {
		raw, _ := json.Marshal(M{"threadId": s.id, "turn": M{"id": "t"}})
		s.observe(Message{Method: "turn/started", Params: raw})
	}
	if runningCount(live) != 1 {
		t.Fatal("unjoined task counted")
	}
	b.writable = true
	if runningCount(live) != 2 {
		t.Fatal("missing second task")
	}
	a.observe(Message{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"a","turn":{"id":"t","status":"failed"}}`)})
	if runningCount(live) != 1 {
		t.Fatal("failure did not release")
	}
	b.observe(Message{Method: "thread/closed", Params: json.RawMessage(`{"threadId":"b"}`)})
	if runningCount(live) != 0 {
		t.Fatal("closed task left assertion")
	}
	a.observe(Message{Method: "thread/status/changed", Params: json.RawMessage(`{"threadId":"a","status":{"type":"active"}}`)})
	if runningCount(live) != 1 {
		t.Fatal("status-only update missing")
	}
	a.observe(Message{Method: "thread/status/changed", Params: json.RawMessage(`{"threadId":"a","status":{"type":"idle"}}`)})
	if runningCount(live) != 0 {
		t.Fatal("idle thread left assertion")
	}
}

func TestDesktopLifecycle(t *testing.T) {
	end := int64(44)
	for _, tc := range []struct {
		turn Turn
		want bool
	}{
		{Turn{ID: "x", Status: "interrupted", StartedAt: 11}, true},
		{Turn{ID: "x", Status: "interrupted", StartedAt: 11, CompletedAt: &end}, false},
		{Turn{ID: "x", Status: "interrupted"}, false},
		{Turn{ID: "x", Status: "inProgress"}, true},
		{Turn{ID: "x", Status: "failed", StartedAt: 11}, false},
		{Turn{ID: "x", Status: "completed", StartedAt: 11}, false},
	} {
		if externalRunning(tc.turn) != tc.want {
			t.Fatal(tc)
		}
	}
}
