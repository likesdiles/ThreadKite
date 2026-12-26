package codex

import (
	"encoding/json"
	"testing"
	"time"
)

func TestCompletedTurnRetainsAsyncNotice(t *testing.T) {
	c := &Client{events: make(chan Message, 5)}
	s := &Session{id: "chat", writable: true}
	a, b := make(chan string, 4), make(chan string, 4)
	w := &Workspace{Client: c, sessions: map[string]*Session{"chat": s}, Native: func(k, _ string) { a <- k }, Notify: func(k, _ string) { b <- k }}
	w.Start()
	send := func(method string, p M) {
		p["threadId"] = "chat"
		p["turnId"] = "turn"
		data, _ := json.Marshal(p)
		c.events <- Message{Method: method, Params: data}
	}
	send("item/started", M{"item": M{"type": "agentMessage", "delivery": "async", "id": "call_xyz", "questions": []M{{"title": "Continue?"}}}})
	send("turn/completed", M{"turn": M{"id": "turn", "status": "completed"}})
	close(c.events)
	for _, ch := range []chan string{a, b} {
		select {
		case v := <-ch:
			if v != "question" {
				t.Fatal(v)
			}
		case <-time.After(time.Second):
			t.Fatal("timeout")
		}
		select {
		case v := <-ch:
			if v != "finished" {
				t.Fatal(v)
			}
		case <-time.After(time.Second):
			t.Fatal("timeout")
		}
	}
	view, _ := s.decorate(State{Turns: []Turn{{ID: "turn", Status: "completed"}}})
	_, pending := w.NoticeCounts()
	if pending != 1 || view.AsyncInput == nil || !w.PendingNotice("chat", "question") {
		t.Fatal("missing live question")
	}
}
