package codex

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestApprovalScope(t *testing.T) {
	s := &Session{id: "a", writable: true, approvals: map[string]Approval{}}
	event := Message{ID: json.RawMessage("1"), Method: "item/commandExecution/requestApproval", Params: json.RawMessage(`{"threadId":"b","turnId":"t","command":"date"}`)}
	s.observe(event)
	if len(s.approvals) != 0 {
		t.Fatal("another thread's approval leaked")
	}
	event.Params = json.RawMessage(`{"threadId":"a","turnId":"t","command":"date"}`)
	s.observe(event)
	key := s.approvals["1"].Key
	if key == "" {
		t.Fatal("missing key")
	}
	s.observe(Message{Method: "serverRequest/resolved", Params: json.RawMessage(`{"requestId":1,"threadId":"a"}`)})
	if len(s.approvals) != 0 {
		t.Fatal("resolved approval retained")
	}
	if err := s.Act(context.Background(), Action{Nonce: RandomKey(), Kind: "accept", Key: key}); !errors.Is(err, ErrStale) {
		t.Fatal("stale approval accepted")
	}
	s.writable = false
	s.observe(event)
	if len(s.approvals) != 0 {
		t.Fatal("read-only approval")
	}
	if err := s.Act(context.Background(), Action{Nonce: RandomKey(), Kind: "send", Text: "do not send"}); !errors.Is(err, ErrStale) {
		t.Fatal("read-only mobile write")
	}
}

func TestFileScopeAndQuestions(t *testing.T) {
	s := &Session{id: "a", writable: true, approvals: map[string]Approval{}}
	emit := func(method, params string) {
		s.observe(Message{ID: json.RawMessage("12"), Method: method, Params: json.RawMessage(params)})
	}
	emit("item/fileChange/requestApproval", `{"threadId":"a","itemId":"i","turnId":"t","grantRoot":"/"}`)
	if len(s.approvals) != 0 {
		t.Fatal("permanent permissions")
	}
	emit("item/tool/requestUserInput", `{"threadId":"a","turnId":"t","questions":[{"id":"q","question":"secret","isSecret":true}]}`)
	if len(s.approvals) != 0 {
		t.Fatal("secret prompt")
	}
	emit("item/tool/requestUserInput", `{"threadId":"a","turnId":"t","questions":[{"id":"q","question":"ok?"}]}`)
	q := s.approvals["12"]
	if q.Type != "input" {
		t.Fatal("missing prompt")
	}
	if _, e := answers(q.Questions, []string{""}); e == nil {
		t.Fatal("empty answer")
	}
	if _, e := answers(q.Questions, []string{"yes"}); e != nil {
		t.Fatal(e)
	}
	emit("item/fileChange/requestApproval", `{"threadId":"a","itemId":"i","turnId":"t"}`)
	var st State
	if err := json.Unmarshal([]byte(`{"turns":[{"id":"t","items":[{"id":"i","type":"fileChange","changes":[{"kind":{"type":"update","move_path":"b"},"path":"a","diff":"+ok"}]}]}]}`), &st); err != nil {
		t.Fatal(err)
	}
	if v := s.approvals["12"].patch(st); v != "update a → b\n+ok\n" {
		t.Fatal(v)
	}
	st.Turns[0].ID = "stale"
	if s.approvals["12"].patch(st) != "" {
		t.Fatal("stale file change")
	}
}
