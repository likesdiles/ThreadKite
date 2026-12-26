package codex

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCompatibilityShapeAndCache(t *testing.T) {
	c := &Client{done: make(chan struct{}), version: serverVersion(json.RawMessage(`{"userAgent":"codex/0.180.0-alpha.5.1 private-host"}`))}
	replies := map[string]M{
		"thread/loaded/list": {"data": []string{"private-id"}},
		"thread/list":        {"items": []M{}},
		"model/list":         {"data": []M{{"name": "private"}}},
		"account/read":       {"requiresOpenaiAuth": false},
	}
	mock := &compatRPC{client: c, replies: replies}
	c.ws = mock
	v := c.Compatibility(context.Background())
	if v.Version != "0.180.0-alpha.5.1" || !v.Loaded || v.Models || !v.Account || v.History || v.Report() == nil {
		t.Fatal(v)
	}
	payload, _ := json.Marshal(v)
	if strings.Contains(string(payload), "private") {
		t.Fatal("metadata leak")
	}
	if c.Compatibility(context.Background()) != v || mock.calls != 4 {
		t.Fatal("duplicate probe")
	}
}

type compatRPC struct {
	client  *Client
	replies map[string]M
	calls   int
}

func (*compatRPC) Close() error                     { return nil }
func (*compatRPC) SetWriteDeadline(time.Time) error { return nil }
func (*compatRPC) ReadJSON(any) error               { return nil }
func (s *compatRPC) WriteJSON(value any) error {
	s.calls++
	q := value.(M)
	id, _ := json.Marshal(q["id"])
	result, _ := json.Marshal(s.replies[q["method"].(string)])
	ch, _ := s.client.pending.Load(string(id))
	ch.(chan Message) <- Message{ID: id, Result: result}
	return nil
}
