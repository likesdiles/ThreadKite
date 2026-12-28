//go:build ignore

// Standalone fixture for Playwright composer @file search and /command palette tests.
// Uses the real bridge.App, workspace.Tools, link.Store, and encrypted API pipeline.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/gorilla/websocket"
	"threadline/internal/bridge"
	"threadline/internal/codex"
	"threadline/internal/link"
	"threadline/internal/preview"
	"threadline/internal/workspace"
	"threadline/web"
)

type M = codex.M

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	root, err := os.Getwd()
	check(err)

	var mu sync.Mutex
	threadName := "初始会话"

	up := websocket.Upgrader{}
	socket := filepath.Join(os.TempDir(), fmt.Sprintf("tk-composer-%d.sock", os.Getpid()))
	_ = os.Remove(socket)
	unix, err := net.Listen("unix", socket)
	check(err)
	defer func() {
		unix.Close()
		_ = os.Remove(socket)
	}()
	go http.Serve(unix, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		for {
			var q codex.Message
			if ws.ReadJSON(&q) != nil {
				return
			}
			if q.Method == "" && len(q.Result) > 0 {
				if id := string(q.ID); id == "500" || id == "501" {
					check(os.WriteFile("decision-"+id, q.Result, 0600))
				}
				continue
			}
			if len(q.ID) == 0 {
				continue
			}
			mu.Lock()
			name := threadName
			mu.Unlock()
			res := M{"data": []M{}}
			switch q.Method {
			case "initialize":
				res = M{"userAgent": "fixture"}
			case "thread/list":
				res = M{"data": []M{{
					"id":      "t1",
					"name":    name,
					"cwd":     root,
					"preview": "demo",
					"status":  M{"type": "idle"},
				}}}
			case "thread/loaded/list":
				res = M{"data": []string{"t1"}}
			case "thread/resume", "thread/read":
				res = M{"thread": M{
					"id":            "t1",
					"cwd":           root,
					"modelProvider": "openai",
					"model":         "gpt-5-codex",
					"name":          name,
					"preview":       "demo",
					"status":        M{"type": "idle"},
				}}
			case "thread/turns/list":
				res = M{"data": []M{{"id": "turn-1", "status": "completed"}}}
			case "thread/items/list":
				res = M{"data": []M{{
					"turnId": "turn-1",
					"item":   M{"id": "i1", "type": "agentMessage", "text": "已就绪，请输入指令或使用 @ 引用项目文件。"},
				}}}
			case "model/list":
				res = M{"data": []M{{
					"model":                     "gpt-5-codex",
					"displayName":               "GPT-5 Codex",
					"supportedReasoningEfforts": []M{{"reasoningEffort": "medium"}, {"reasoningEffort": "high"}},
				}}}
			case "turn/start":
				for i, command := range []string{"echo first\necho second", "echo third"} {
					check(ws.WriteJSON(M{"id": 500 + i, "method": "item/commandExecution/requestApproval", "params": M{
						"threadId": "t1", "turnId": "turn-1", "cwd": root, "command": command,
						"availableDecisions": []string{"accept", "acceptForSession", "decline"},
					}}))
				}
				res = M{"turn": M{"id": "turn-1", "status": "inProgress"}}
			case "thread/name/set":
				var p struct{ Name string }
				_ = json.Unmarshal(q.Params, &p)
				if strings.TrimSpace(p.Name) != "" {
					mu.Lock()
					threadName = strings.TrimSpace(p.Name)
					mu.Unlock()
				}
				res = M{}
			case "account/read":
				res = M{"requiresOpenaiAuth": false}
			}
			if ws.WriteJSON(M{"id": json.RawMessage(q.ID), "result": res}) != nil {
				return
			}
		}
	}))

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	check(err)
	defer ln.Close()
	origin := fmt.Sprintf("http://127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port)

	store, err := link.Open(":memory:", "test")
	check(err)
	defer store.Close()

	client, err := codex.Dial(context.Background(), socket)
	check(err)
	defer client.Close()

	push, err := store.Notifications("", "")
	check(err)
	space := &codex.Workspace{Client: client, Root: root, Host: "Test Mac", Control: true, Shared: true}
	space.Start()
	tools := &workspace.Tools{Root: root, Terminal: true}
	app := &bridge.App{
		Origin:  origin,
		Store:   store,
		Push:    push,
		Space:   space,
		Tools:   tools,
		Preview: &preview.Hub{},
	}

	ownerTok, err := store.Invite("Owner", "owner")
	check(err)
	opTok, err := store.Invite("Operator", "operator")
	check(err)
	check(os.WriteFile("owner-invite", []byte(origin+"/#"+ownerTok), 0600))
	check(os.WriteFile("operator-invite", []byte(origin+"/#"+opTok), 0600))

	fmt.Println(origin)
	_ = http.Serve(ln, app.Handler(web.Static(os.DirFS(os.Args[1]))))
}
