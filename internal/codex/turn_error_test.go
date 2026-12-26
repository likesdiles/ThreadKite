package codex

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestTurnErrorLifecycle(t *testing.T) {
	s := &Session{id: "thread", changed: make(chan struct{})}
	show := func(id, status string) *TurnError {
		st, _ := s.decorate(State{Turns: []Turn{{ID: id, Status: status}}})
		return st.Turns[0].Error
	}
	s.observe(Message{Method: "error", Params: json.RawMessage(`{"threadId":"thread","turnId":"t","willRetry":true,"error":{"message":"429, retry 1/3 https://private.example.org/path?token=abcd","additionalDetails":"private"}}`)})
	if v := show("t", "inProgress"); v == nil || !v.Retrying || !strings.Contains(v.Message, "429") || strings.Contains(v.Message, "private") {
		t.Fatal("missing live issue")
	}
	if show("other", "inProgress") != nil || show("t", "completed") != nil {
		t.Fatal("stale warning")
	}
	s.observe(Message{Method: "item/agentMessage/delta", Params: json.RawMessage(`{"threadId":"thread","turnId":"t","itemId":"item","delta":"ok"}`)})
	if show("t", "inProgress") != nil {
		t.Fatal("retry notice persisted after recovery")
	}
	s.observe(Message{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread","turn":{"id":"t","status":"completed"}}`)})
	if show("t", "inProgress") != nil {
		t.Fatal("stale retry")
	}
	s.observe(Message{Method: "error", Params: json.RawMessage(`{"threadId":"thread","turnId":"next","willRetry":false,"error":{"message":"401 Authorization: Bearer confidential"}}`)})
	s.observe(Message{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread","turn":{"id":"next","status":"failed"}}`)})
	if v := show("next", "failed"); v == nil || v.Retrying || !strings.Contains(v.Message, "401") || strings.Contains(v.Message, "confidential") {
		t.Fatal("lost error details")
	}
	var snapshot Turn
	if json.Unmarshal([]byte(`{"id":"saved","status":"failed","error":{"message":"bad sk-secret9876","additionalDetails":"private","codexErrorInfo":"other"}}`), &snapshot) != nil {
		t.Fatal("snapshot")
	}
	b, _ := json.Marshal(snapshot)
	if strings.Contains(string(b), "private") || strings.Contains(string(b), "secret9876") || !strings.Contains(string(b), "bad") {
		t.Fatal("error fields leaked")
	}
	var it Item
	if json.Unmarshal([]byte(`{"id":"m","type":"mcpToolCall","tool":"query","error":{"message":"unavailable token=private"},"status":"failed"}`), &it) != nil || !strings.Contains(it.Text, "unavailable") || strings.Contains(it.Text, "private") {
		t.Fatal("MCP error")
	}
}

func TestFailedTurnNotificationParity(t *testing.T) {
	c := &Client{events: make(chan Message)}
	s := &Session{id: "thread"}
	ch := make(chan string, 6)
	w := &Workspace{Client: c, sessions: map[string]*Session{"thread": s}, Native: func(kind, id string) { ch <- "native-" + kind }, Notify: func(kind, id string) { ch <- "push-" + kind }}
	w.Start()
	c.events <- Message{Method: "error", Params: json.RawMessage(`{"threadId":"thread","turnId":"t","willRetry":true,"error":{"message":"retry"}}`)}
	c.events <- Message{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread","turn":{"id":"t","status":"failed","error":{"message":"failed request"}}}`)}
	close(c.events)
	for _, want := range []string{"native-failed", "push-failed"} {
		select {
		case got := <-ch:
			if got != want {
				t.Fatal(got)
			}
		case <-time.After(time.Second):
			t.Fatal("no result")
		}
	}
}

func TestIssueHintsAreStructured(t *testing.T) {
	for _, v := range []struct{ info, want string }{
		{`"contextWindowExceeded"`, "上下文已满"},
		{`"sessionBudgetExceeded"`, "使用上限"},
		{`{"responseTooManyFailedAttempts":{"httpStatusCode":429}}`, "HTTP 429"},
		{`{"httpConnectionFailed":{"httpStatusCode":401}}`, "HTTP 401"},
		{`{"responseStreamDisconnected":{"httpStatusCode":503}}`, "HTTP 503"},
		{`{"private":{"httpStatusCode":401}}`, ""},
		{`"other"`, ""},
	} {
		var issue TurnError
		err := json.Unmarshal([]byte(`{"message":"untrusted 401","codexErrorInfo":`+v.info+`}`), &issue)
		if err != nil || !strings.Contains(issue.Hint, v.want) || v.want == "" && issue.Hint != "" {
			t.Fatal(v.info, issue.Hint, err)
		}
	}
}
