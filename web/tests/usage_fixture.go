//go:build ignore

// Local Codex stand-in with synthetic account and sparse history scenarios.
// Pairing, encrypted requests, the monitor and the notification feed are real.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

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
func scenario() string {
	b, _ := os.ReadFile("scenario")
	return strings.TrimSpace(string(b))
}

// Return only one visible message in each raw window. The rest are
// unlabelled reasoning entries and tools collapsed by the mobile UI.
func historyResult(q codex.Message, short bool) M {
	root, err := os.Getwd()
	check(err)
	if scenario() == "history-rich" && (q.Method == "thread/items/list" || q.Method == "thread/items/read") {
		body, err := os.ReadFile("reply.md")
		check(err)
		items := []M{
			{"id": "mcp", "type": "mcpToolCall", "status": "completed", "tool": "test", "server": "preview", "arguments": M{"note": "PRIVATE"}, "result": M{"content": []M{{"type": "text", "text": "**工具返回** $x^2$"}}, "structuredContent": M{"数量": 3, "_meta": "PRIVATE"}}},
			{"id": "search", "type": "webSearch", "query": "结果", "results": []M{{"url": "https://example.org/docs", "title": "参考手册"}, {"url": "javascript:alert(1)", "title": "PRIVATE"}}},
			{"id": "rich", "type": "agentMessage", "text": string(body)},
		}
		var p struct{ ItemIds []string }
		check(json.Unmarshal(q.Params, &p))
		data := []M{}
		for _, item := range items {
			if len(p.ItemIds) == 0 || p.ItemIds[0] == item["id"] {
				data = append(data, M{"turnId": "turn", "item": item})
			}
		}
		return M{"data": data}
	}
	switch q.Method {
	case "thread/loaded/list":
		if strings.HasPrefix(scenario(), "history-native") {
			return M{"data": []string{"history"}}
		}
		return M{"data": []string{}}
	case "thread/resume", "thread/read":
		provider, status := "custom", "notLoaded"
		if scenario() == "history-openai" || strings.HasPrefix(scenario(), "history-native") {
			provider, status = "openai", "idle"
		}
		return M{"thread": M{"id": "history", "cwd": root, "modelProvider": provider, "model": "sample-model", "name": "分页验证", "preview": "对话", "status": M{"type": status}}}
	case "thread/turns/list":
		return M{"data": []M{{"id": "turn", "status": "completed"}}}
	case "thread/items/list":
		var p struct{ Cursor string }
		check(json.Unmarshal(q.Params, &p))
		n := 16
		if scenario() == "history-long" {
			n = 49
		}
		if scenario() == "history-stress" {
			n = 145
		}
		if p.Cursor != "" {
			n, err = strconv.Atoi(p.Cursor)
			check(err)
		}
		text := fmt.Sprintf("对话编号 %02d", n)
		if scenario() == "history-math" {
			text = "行内 $x_i^2 + y^2$ 和 \\(\\frac{a}{b}\\)，价格 $12 和 $20。\n\n" +
				"\\[\n\\begin{aligned}\na &= b + c \\\\\n  &= \\sqrt{d}\n\\end{aligned}\n\\]\n\n" +
				"$$\\sum_{i=1}^n " + strings.Repeat("a_i + ", 18) + "b_i$$\n\n" +
				"```math\n\\int_0^1 x\\,dx\n```\n\n源码 `$z$`\n\n```txt\n$$a$$\n```\n\n" +
				"错误 $\\badcommand{x}$ 和 $\\href{https://example.org/}{x}$\n\n" +
				"[下载报告](file://" + root + "/报告 (终稿).pdf)\n\n[下载数据](sandbox:" + root + "/数据%20表.csv)\n\n" +
				"[下载图片](./样图.png)\n\n[已移除](missing.pdf) [远程](https://example.org/ok) [拒绝](file://host/private.txt) [上级](../x.pdf) [秘钥](private.key)"
			return M{"data": []M{{"turnId": "turn", "item": M{"id": "math", "type": "agentMessage", "text": text}}}}
		}
		if scenario() == "history-stress" {
			text += "\n\n" + strings.Repeat("滚动段落", n%15) + "\n\n" + "```go\nconst n = " + fmt.Sprint(n) + "\n```"
		}
		if n == 16 && !short {
			// Fill the viewport so the scroll anchor isn't clamped by its lower bound.
			text += strings.Repeat("\n\n正在阅读的段落。", 24)
		}
		if n == 9 {
			text += strings.Repeat("历史内容", 480) + "完整结尾"
		}
		data := []M{{"turnId": "turn", "item": M{"id": fmt.Sprint(n), "type": "agentMessage", "text": text}}}
		for i := 1; i < 24; i++ {
			kind := "reasoning"
			if i%2 == 0 {
				kind = "webSearch"
			}
			data = append(data, M{"turnId": "turn", "item": M{"id": fmt.Sprintf("%d-%d", n, i), "type": kind}})
		}
		response := M{"data": data}
		if n > 1 {
			response["nextCursor"] = fmt.Sprint(n - 1)
		}
		return response
	}
	return M{"data": []M{}}
}

// Same encrypted pipeline as a real conversation, with multiple native
// image blocks and enough space between them to exercise viewport loading.
func imageResult(q codex.Message) M {
	if q.Method != "thread/items/list" && q.Method != "thread/items/read" {
		return historyResult(q, true)
	}
	data, err := os.ReadFile("kite.png")
	check(err)
	if q.Method == "thread/items/read" {
		data = append(data, make([]byte, 1024*1024)...)
	}
	png := base64.StdEncoding.EncodeToString(data)
	tool := M{"type": "image", "data": png, "mimeType": "image/png"}
	rows := []M{
		{"type": "agentMessage", "id": "caption", "text": "新版图标已同步到 Web 和安卓。\n\n![纸鸢图标](kite.png)\n\n![同一图标](kite.png)"},
		{"type": "mcpToolCall", "id": "tools", "status": "completed", "server": "演练", "tool": "图片", "result": M{"content": []M{tool, tool}}},
		{"type": "userMessage", "id": "link", "content": codex.Text("![项目图片](kite.png) ![外站](https://example.invalid/skip.png)")},
		{"type": "agentMessage", "id": "description", "text": strings.Repeat("正在核对各端的显示效果。\n\n", 42)},
		{"type": "userMessage", "id": "sent", "content": []M{{"type": "image", "url": "data:image/png;base64," + png}, {"type": "image", "url": "https://example.invalid/skip.png"}}},
	}
	if scenario() == "android" {
		root, err := os.Getwd()
		check(err)
		path := filepath.Join(root, ".local/packages/ThreadKite-android-0.3.3.apk")
		rows = []M{{"type": "agentMessage", "id": "delivery", "text": "![图标](kite.png)\n\n[📥 下载 ThreadKite 安卓最新版（APK）](" + path + ")\n\n[下载测试文件](example.bin)\n\n```mermaid\nflowchart TD\nA-->B\n```"}}
	}
	var p struct{ ItemIDs []string }
	check(json.Unmarshal(q.Params, &p))
	var items []M
	for _, row := range rows {
		if q.Method == "thread/items/list" || len(p.ItemIDs) == 1 && p.ItemIDs[0] == row["id"] {
			items = append(items, M{"turnId": "turn", "item": row, "completedAtMs": time.Now().UnixMilli()})
		}
	}
	return M{"data": items}
}

type retryState struct {
	mu    sync.Mutex
	turns []M
	items []M
	seq   int
}

var retryData retryState

func initRetry(mode string) {
	retryData.mu.Lock()
	defer retryData.mu.Unlock()
	retryData.seq = 1
	switch mode {
	case "retry-failed", "retry-readonly":
		retryData.turns = []M{{
			"id":     "turn-fail",
			"status": "failed",
			"error":  M{"message": "upstream rate limit exceeded", "hint": "请稍后重试"},
		}}
		retryData.items = []M{{
			"turnId": "turn-fail",
			"item": M{
				"id":      "u-fail",
				"type":    "userMessage",
				"content": codex.Text("修复构建脚本的超时问题"),
			},
		}}
	case "retry-failed-media":
		retryData.turns = []M{{
			"id":     "turn-media",
			"status": "failed",
			"error":  M{"message": "model request timed out"},
		}}
		retryData.items = []M{{
			"turnId": "turn-media",
			"item": M{
				"id":   "u-media",
				"type": "userMessage",
				"content": []M{
					{"type": "image", "url": "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="},
					{"type": "text", "text": "检查这张截图里的按钮对齐"},
				},
			},
		}}
	case "retry-interrupted":
		retryData.turns = []M{{
			"id":     "turn-int",
			"status": "interrupted",
		}}
		retryData.items = []M{{
			"turnId": "turn-int",
			"item": M{
				"id":      "u-int",
				"type":    "userMessage",
				"content": codex.Text("把变更整理成发布说明"),
			},
		}}
	}
}

func retryResult(q codex.Message, ws *websocket.Conn) (M, bool) {
	root, err := os.Getwd()
	check(err)
	switch q.Method {
	case "thread/loaded/list":
		return M{"data": []string{"history"}}, true
	case "thread/resume", "thread/read":
		return M{"thread": M{"id": "history", "cwd": root, "modelProvider": "openai", "model": "sample-model", "name": "重试验证", "preview": "对话", "status": M{"type": "idle"}}}, true
	case "thread/turns/list":
		retryData.mu.Lock()
		defer retryData.mu.Unlock()
		turns := make([]M, len(retryData.turns))
		for i, t := range retryData.turns {
			turns[len(retryData.turns)-1-i] = t
		}
		return M{"data": turns}, true
	case "thread/items/list":
		retryData.mu.Lock()
		defer retryData.mu.Unlock()
		items := make([]M, len(retryData.items))
		for i, it := range retryData.items {
			items[len(retryData.items)-1-i] = it
		}
		return M{"data": items}, true
	case "turn/start":
		var p struct {
			Input []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"input"`
		}
		check(json.Unmarshal(q.Params, &p))
		var parts []string
		for _, in := range p.Input {
			if in.Text != "" {
				parts = append(parts, in.Text)
			}
		}
		prompt := strings.Join(parts, "\n")
		retryData.mu.Lock()
		retryData.seq++
		tid := fmt.Sprintf("turn-retry-%d", retryData.seq)
		uid := fmt.Sprintf("u-retry-%d", retryData.seq)
		aid := fmt.Sprintf("a-retry-%d", retryData.seq)
		userItem := M{"id": uid, "type": "userMessage", "content": codex.Text(prompt)}
		agentItem := M{"id": aid, "type": "agentMessage", "text": "已重试成功：" + prompt}
		retryData.turns = append(retryData.turns, M{"id": tid, "status": "completed"})
		retryData.items = append(retryData.items,
			M{"turnId": tid, "item": userItem},
			M{"turnId": tid, "item": agentItem},
		)
		retryData.mu.Unlock()
		if ws.WriteJSON(M{"id": q.ID, "result": M{"turn": M{"id": tid, "status": "inProgress"}}}) != nil {
			return nil, false
		}
		_ = ws.WriteJSON(M{"method": "turn/started", "params": M{"threadId": "history", "turn": M{"id": tid, "status": "inProgress"}}})
		_ = ws.WriteJSON(M{"method": "item/completed", "params": M{"threadId": "history", "turnId": tid, "item": userItem}})
		_ = ws.WriteJSON(M{"method": "item/completed", "params": M{"threadId": "history", "turnId": tid, "item": agentItem}})
		_ = ws.WriteJSON(M{"method": "turn/completed", "params": M{"threadId": "history", "turn": M{"id": tid, "status": "completed"}}})
		return nil, true
	}
	return M{"data": []M{}}, true
}

func serve(w http.ResponseWriter, r *http.Request) {
	up := websocket.Upgrader{}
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
		if len(q.ID) == 0 {
			continue
		}
		mode := scenario()
		res := M{"data": []M{}}
		switch q.Method {
		case "thread/list":
			if mode == "many" {
				list := make([]M, 0, 100)
				var p struct{ Cursor string }
				json.Unmarshal(q.Params, &p)
				start, _ := strconv.Atoi(p.Cursor)
				for i := start; i < start+100; i++ {
					cwd, _ := os.Getwd()
					list = append(list, M{"id": fmt.Sprint(i), "name": fmt.Sprintf("测试会话-%04d", i), "cwd": cwd, "preview": "message", "status": M{"type": "idle"}})
				}
				res["data"] = list
				if start < 900 {
					res["nextCursor"] = fmt.Sprint(start + 100)
				}
			}
		case "account/read":
			res = M{"requiresOpenaiAuth": true, "account": M{"type": "chatgpt", "email": "private@example.invalid", "planType": "pro"}}
			if mode == "signedout" {
				res = M{"requiresOpenaiAuth": true}
			}
			if mode == "provider" {
				res = M{"requiresOpenaiAuth": false}
			}
		case "account/rateLimits/read":
			five, week := 18, 54
			if mode == "low" {
				five, week = 82, 92
			}
			if mode == "blocked" {
				five, week = 100, 92
			}
			if mode == "restored" {
				five, week = 0, 0
			}
			now := time.Now().Unix()
			bucket := M{"limitId": "codex", "credits": M{"balance": "12.50", "hasCredits": true, "unlimited": false},
				"primary":   M{"usedPercent": week, "windowDurationMins": 10080, "resetsAt": now + 3*86400},
				"secondary": M{"usedPercent": five, "windowDurationMins": 300, "resetsAt": now + 7200}}
			if mode == "partial" {
				delete(bucket, "primary")
			}
			res = M{"rateLimits": bucket, "accountId": "private-account-id", "ordinaryUsageAllowed": mode != "blocked"}
			if mode == "offline" {
				res = nil
			}
		}
		if strings.HasPrefix(mode, "history") && strings.HasPrefix(q.Method, "thread/") {
			res = historyResult(q, mode == "history-short")
		}
		if (mode == "images" || mode == "android") && strings.HasPrefix(q.Method, "thread/") {
			res = imageResult(q)
		}
		if strings.HasPrefix(mode, "retry-") && (strings.HasPrefix(q.Method, "thread/") || q.Method == "turn/start") {
			r2, ok := retryResult(q, ws)
			if !ok {
				return
			}
			if r2 == nil {
				continue
			}
			res = r2
		}
		if ws.WriteJSON(M{"id": q.ID, "result": res}) != nil {
			return
		}
	}
}

func main() {
	temp, err := os.Getwd()
	check(err)
	info, err := os.Stat(temp)
	check(err)
	if !strings.HasPrefix(filepath.Base(temp), "tl-usage-") || filepath.Dir(temp) != codex.Root("/tmp") || info.Mode().Perm() != 0700 {
		panic("expected private temporary directory")
	}
	socket := filepath.Join(temp, "test.sock")
	unix, err := net.Listen("unix", socket)
	check(err)
	defer unix.Close()
	go http.Serve(unix, http.HandlerFunc(serve))
	lifetime := 15 * time.Minute
	if h, err := strconv.ParseFloat(os.Getenv("THREADKITE_SOAK_HOURS"), 64); err == nil && h > 0 && h <= 72 && scenario() == "history-native" {
		lifetime += time.Duration(h * float64(time.Hour))
	}
	ctx, cancel := context.WithTimeout(context.Background(), lifetime)
	defer cancel()
	client, err := codex.Dial(ctx, socket)
	check(err)
	defer client.Close()
	store, err := link.Open(":memory:", "test")
	check(err)
	defer store.Close()
	push, err := store.Notifications("", "")
	check(err)
	space := &codex.Workspace{Client: client, Root: temp, Host: "Test Mac", Control: true, Shared: true, Usage: codex.NewUsageMonitor(client, store.AnyQuotaAlerts, push.NotifyQuota, push.ClearQuotas)}
	if scenario() == "images" || scenario() == "android" {
		data, err := os.ReadFile(filepath.Join(os.Args[1], "icon-512.png"))
		check(err)
		check(os.WriteFile("kite.png", data, 0600))
	}
	if strings.HasPrefix(scenario(), "retry-") {
		initRetry(scenario())
	}
	if strings.HasPrefix(scenario(), "history") || scenario() == "images" || scenario() == "android" || strings.HasPrefix(scenario(), "retry-") {
		space.Initial = "history"
	}
	space.Start()
	go space.Usage.Watch(ctx)
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	check(err)
	defer ln.Close()
	origin := "http://" + ln.Addr().String()
	app := bridge.App{Origin: origin, Store: store, Space: space, Push: push, Preview: &preview.Hub{}, Tools: &workspace.Tools{Root: temp}}
	if scenario() == "history-math" {
		png, err := os.ReadFile(filepath.Join(os.Args[1], "icon-192.png"))
		check(err)
		check(os.WriteFile("样图.png", png, 0600))
		for _, name := range []string{"报告 (终稿).pdf", "数据 表.csv"} {
			check(os.WriteFile(name, []byte("fixture:"+name), 0600))
		}
	}
	if scenario() == "android" || scenario() == "history-native" {
		data := make([]byte, 1<<20+37)
		for i := range data {
			data[i] = byte(i >> 19)
		}
		check(os.WriteFile("example.bin", data, 0600))
		if len(os.Args) == 3 {
			data, err = os.ReadFile(os.Args[2])
			check(err)
		}
		check(os.MkdirAll(".local/packages", 0700))
		check(os.WriteFile(".local/packages/ThreadKite-android-0.3.3.apk", data, 0600))
		app.APK = data
		app.APKHash = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	if scenario() == "peer" || scenario() == "transfer" || scenario() == "relay" {
		content := make([]byte, 3<<20+37)
		if scenario() == "relay" {
			app.Peers = &link.Peers{}
			defer app.Peers.Close()
			for i := range content {
				content[i] = byte(i >> 19)
			}
		}
		check(os.WriteFile("bulk.bin", content, 0600))
		if scenario() == "peer" {
			pic, err := os.ReadFile(filepath.Join(os.Args[1], "icon-512.png"))
			check(err)
			check(os.WriteFile("direct.png", append(pic, make([]byte, 1024*1024)...), 0600))
			app.Peers = &link.Peers{}
			defer app.Peers.Close()
			service, e := net.Listen("tcp4", "127.0.0.1:0")
			check(e)
			defer service.Close()
			go http.Serve(service, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/test.js" {
					w.Header().Set("Content-Type", "text/javascript")
					fmt.Fprint(w, `document.body.dataset.loaded='yes'`)
					return
				}
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, `<!doctype html><body><button id="check" onclick="document.body.appendChild(Object.assign(document.createElement('script'),{src:'/test.js'}))">Load</button></body>`)
			}))
			app.Preview = &preview.Hub{Origin: origin, Ports: []int{service.Addr().(*net.TCPAddr).Port}}
			defer app.Preview.CloseOwner("")
		}
	}
	role := "owner"
	if scenario() == "retry-readonly" {
		role = "reader"
	}
	token, err := store.Invite("Lab", role)
	check(err)
	check(os.WriteFile("invite", []byte(origin+"/#"+token), 0600))
	defer os.Remove("invite")
	go func() {
		prev := scenario()
		for {
			select {
			case <-ctx.Done():
				ln.Close()
				return
			case <-time.After(250 * time.Millisecond):
				next := scenario()
				if next == "stop" {
					ln.Close()
					return
				}
				if next != prev {
					prev = next
					if next == "history-native-revoke" {
						devices, err := store.Devices()
						check(err)
						for _, d := range devices {
							check(store.Revoke(d.ID))
						}
						fresh, err := store.Invite("Lab", "owner")
						check(err)
						check(os.WriteFile("replacement", []byte(origin+"/#"+fresh), 0600))
					}
					if next == "history-native-notice" {
						push.NativeSender("", false)("done", "history")
					}
					space.Usage.Changed()
				}
			}
		}
	}()
	handler := app.Handler(web.Static(os.DirFS(os.Args[1])))
	http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if scenario() == "history-native-proxy403" && strings.HasPrefix(r.URL.Path, "/api/") {
			http.Error(w, "temporarily unavailable", http.StatusForbidden)
			return
		}
		if scenario() == "history-native-revoke" && strings.HasPrefix(r.URL.Path, "/api/link/") && store.Active(strings.TrimPrefix(r.URL.Path, "/api/link/")) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, r)
			for name, vals := range rec.Header() {
				w.Header()[name] = vals
			}
			w.WriteHeader(rec.Code)
			w.Write(rec.Body.Bytes())
			if rec.Code == 200 && rec.Body.Len() > 0 {
				check(os.WriteFile("reconnected", []byte("ok"), 0600))
			}
			return
		}
		handler.ServeHTTP(w, r)
	}))
}
