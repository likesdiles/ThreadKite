package codex

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestSwitchReattachesOnlyLoadedDesktopSessions(t *testing.T) {
	root, outside := Root(t.TempDir()), Root(t.TempDir())
	joins := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		conn, e := up.Upgrade(rw, r, nil)
		if e != nil {
			t.Error(e)
			return
		}
		defer conn.Close()
		ids := []string{"old", "unapproved"}
		for {
			var q struct {
				ID     int
				Method string
				Params M
			}
			if conn.ReadJSON(&q) != nil {
				return
			}
			result := M{}
			id, _ := q.Params["threadId"].(string)
			switch q.Method {
			case "fixture/change":
				ids = []string{"new", "unapproved"}
				// No thread/closed, to exercise reconciliation after a missed unload.
				conn.WriteJSON(M{"method": "account/updated", "params": M{"authMode": "chatgpt"}})
			case "fixture/reopen":
				ids = []string{"old", "unapproved"}
				conn.WriteJSON(M{"method": "thread/closed", "params": M{"threadId": "new"}})
				conn.WriteJSON(M{"method": "account/updated", "params": M{"authMode": "chatgpt"}})
				conn.WriteJSON(M{"method": "thread/started", "params": M{"thread": M{"id": "old"}}})
			case "fixture/stable":
				conn.WriteJSON(M{"method": "account/updated", "params": M{"authMode": "chatgpt"}})
			case "thread/loaded/list":
				result["data"] = ids
			case "thread/read", "thread/resume":
				cwd := root
				if id == "unapproved" {
					cwd = outside
				}
				if q.Method == "thread/resume" {
					if id != ids[0] || len(q.Params) != 2 || q.Params["excludeTurns"] != true {
						t.Errorf("unexpected resume for %q", id)
					}
					joins <- id
				}
				result["thread"] = M{"id": id, "cwd": cwd, "preview": "local"}
			default:
				t.Errorf("unexpected command %s", q.Method)
				return
			}
			if conn.WriteJSON(M{"id": q.ID, "result": result}) != nil {
				return
			}
		}
	}))
	defer server.Close()
	ws, _, e := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if e != nil {
		t.Fatal(e)
	}
	c := &Client{ws: ws, events: make(chan Message, 16), done: make(chan struct{})}
	go c.read()
	defer c.Close()
	w := &Workspace{Client: c, Control: true, Shared: true, Root: root}
	w.Start()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go w.Watch(ctx)
	send := func(method string) {
		t.Helper()
		if _, err := c.Call(ctx, method, M{}); err != nil {
			t.Fatal(err)
		}
	}
	join := func(id string) *Session {
		t.Helper()
		select {
		case v := <-joins:
			if v != id {
				t.Fatal("unexpected join", v)
			}
		case <-time.After(1800 * time.Millisecond):
			t.Fatal("did not wake for", id)
		}
		s, err := w.Open(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.writable {
			t.Fatal("not connected")
		}
		return s
	}
	old := join("old")
	old.mu.Lock()
	old.queue = []Prompt{{}}
	old.approvals["old"] = Approval{Key: "local"}
	old.mu.Unlock()
	send("fixture/change")
	next := join("new")
	old.mu.Lock()
	detached := !old.writable && old.awaitLoad && len(old.queue) == 0 && len(old.approvals) == 0
	old.mu.Unlock()
	if !detached {
		t.Fatal("carried actions across logins")
	}
	send("fixture/reopen")
	if join("old") == old {
		t.Fatal("reused old session state")
	}
	next.mu.Lock()
	detached = !next.writable && next.awaitLoad
	next.mu.Unlock()
	if !detached {
		t.Fatal("stale login remained writable")
	}
	send("fixture/stable")
	select {
	case id := <-joins:
		t.Fatal("duplicate resume", id)
	case <-time.After(350 * time.Millisecond):
	}
}
