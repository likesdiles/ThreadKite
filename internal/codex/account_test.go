package codex

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestAccountProjection(t *testing.T) {
	for input, want := range map[string]AccountMode{
		`{"requiresOpenaiAuth":true,"account":{"type":"chatgpt","email":"private@example.test","workspaceName":"hidden","planType":"team"},"userId":"personal"}`: AccountChatGPT,
		`{"requiresOpenaiAuth":true,"account":{"type":"apiKey"}}`: AccountKey,
		`{"requiresOpenaiAuth":true,"account":null}`:              AccountRequired,
		`{"requiresOpenaiAuth":false,"account":null}`:             AccountProvider,
		`{"requiresOpenaiAuth":true,"account":{"type":"future"}}`: AccountUnknown,
		`{"account":null}`: AccountUnknown,
		`not-json`:         AccountUnknown,
	} {
		if got := classifyAccount(json.RawMessage(input)); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// Exercise the real request envelope against a local scripted App Server.
// The desktop switches authentication while an older provider thread stays open.
func TestAccountSwitchAndThreadModels(t *testing.T) {
	root, outside := Root(t.TempDir()), Root(t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		conn, e := up.Upgrade(w, r, nil)
		if e != nil {
			t.Error(e)
			return
		}
		defer conn.Close()
		reads := 0
		resumed, continued := false, false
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
			switch q.Method {
			case "account/read":
				if len(q.Params) != 1 || q.Params["refreshToken"] != false {
					t.Error("unexpected account request")
				}
				reads++
				result = M{"requiresOpenaiAuth": true, "account": nil}
				if reads == 2 {
					result["account"] = M{"type": "chatgpt", "email": "hidden@example.test"}
				}
				if reads == 3 {
					result["account"] = M{"type": "apiKey"}
				}
				if reads == 4 {
					conn.WriteJSON(M{"id": q.ID, "error": M{"code": -32601, "message": "private"}})
					continue
				}
			case "thread/start":
				if len(q.Params) != 1 || q.Params["cwd"] != root || reads != 2 {
					t.Error("unexpected login or provider override")
				}
				result["thread"] = M{"id": "created", "cwd": root}
			case "turn/start":
				if len(q.Params) != 2 || q.Params["input"] == nil || reads != 2 {
					t.Error("turn did not inherit desktop settings")
				}
				if q.Params["threadId"] == "desktop" && resumed {
					continued = true
				} else if q.Params["threadId"] != "created" {
					t.Error("wrong conversation")
				}
			case "thread/loaded/list":
				result["data"] = []string{"desktop"}
			case "thread/resume":
				if len(q.Params) != 2 || q.Params["threadId"] != "desktop" || q.Params["excludeTurns"] != true || reads != 2 {
					t.Error("resume changed desktop login or provider")
				}
				resumed = true
				result["thread"] = M{"id": "desktop", "cwd": root}
			case "thread/turns/list":
				turns := []M{{"id": "before", "status": "completed"}}
				if continued {
					turns = append([]M{{"id": "after", "status": "completed"}}, turns...)
				}
				result["data"] = turns
			case "thread/items/list":
				items := []M{{"turnId": "before", "item": M{"id": "i1", "type": "agentMessage", "text": "desktop history"}}}
				if continued {
					items = append([]M{{"turnId": "after", "item": M{"id": "i2", "type": "agentMessage", "text": "follow-up"}}}, items...)
				}
				result["data"] = items
			case "thread/read":
				if q.Params["includeTurns"] != false {
					t.Error("read history unnecessarily")
				}
				cwd := root
				if q.Params["threadId"] == "outside" {
					cwd = outside
				}
				result["thread"] = M{"id": q.Params["threadId"], "cwd": cwd, "modelProvider": "retained"}
				if q.Params["threadId"] == "desktop" {
					result["thread"] = M{"id": "desktop", "cwd": root, "modelProvider": "openai", "preview": "original"}
				}
			case "model/list":
				if len(q.Params) == 0 {
					result["data"] = []M{{"model": "default"}}
				} else {
					if q.Params["modelProvider"] != "retained" {
						t.Error("lost provider")
					}
					result["data"] = []M{{"model": "first"}, {"model": "internal", "hidden": true}}
					if q.Params["cursor"] == nil {
						result["nextCursor"] = "page2"
					} else {
						result["data"] = []M{{"model": "first"}, {"model": "second"}}
					}
				}
			default:
				t.Errorf("unexpected operation %q", q.Method)
				return
			}
			if conn.WriteJSON(M{"id": q.ID, "result": result}) != nil {
				return
			}
		}
	}))
	defer srv.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{ws: ws, events: make(chan Message, 8), done: make(chan struct{})}
	go c.read()
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	w := &Workspace{Client: c, Root: root, Control: true}
	w.SetGroup(nil)
	for _, want := range []AccountMode{AccountRequired, AccountChatGPT, AccountKey, AccountUnknown} {
		if got := c.AccountMode(ctx); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
		if want == AccountChatGPT {
			session, err := w.Open(ctx, "desktop")
			if err != nil {
				t.Fatal(err)
			}
			state, err := session.Mobile(ctx)
			if err != nil || !state.Writable || state.ID != "desktop" || len(state.Turns) != 1 || len(state.Turns[0].Items) != 1 || state.Turns[0].Items[0].Text != "desktop history" {
				t.Fatal("desktop history missing", err)
			}
			if err := session.Act(ctx, Action{Kind: "send", Turn: "before", Text: "continue", Nonce: RandomKey()}); err != nil {
				t.Fatal(err)
			}
			state, err = session.Mobile(ctx)
			if err != nil || state.ID != "desktop" || len(state.Turns) != 2 || state.Turns[1].ID != "after" {
				t.Fatal("failed continuation", err)
			}
			if id, err := w.New(ctx, Action{Text: "local test", Nonce: RandomKey()}); err != nil || id != "created" {
				t.Fatal("chatgpt start failed", err)
			}
		}
	}
	if _, err := w.Models(ctx, "outside"); err != ErrStale {
		t.Fatal("cross-project model discovery")
	}
	if list, err := w.Models(ctx, "current"); err != nil || len(list) != 2 || list[0].Model != "first" || list[1].Model != "second" {
		t.Fatal("existing thread", list, err)
	}
	if list, err := w.Models(ctx, ""); err != nil || len(list) != 1 || list[0].Model != "default" {
		t.Fatal("new thread", list, err)
	}
}
