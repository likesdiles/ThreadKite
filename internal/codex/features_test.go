package codex

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/websocket"
)

func TestMixedActivityPrivacy(t *testing.T) {
	var turn Turn
	b := []byte(`{"items":[{"type":"reasoning","content":["private-internal"],"summary":["short"]},{"type":"mcpToolCall","tool":"read","server":"docs","arguments":{"key":"private-internal"}},{"type":"futureThing","content":{"secret":"private-internal"}},{"type":"userMessage","content":[{"text":"hello"}]}]}`)
	if err := json.Unmarshal(b, &turn); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(turn)
	if strings.Contains(string(out), "private-internal") || turn.Items[0].Text != "short" || turn.Items[1].Text != "docs · read" || turn.Items[3].Content[0].Text != "hello" {
		t.Fatal("bad projection")
	}
}
func TestApprovalFamilies(t *testing.T) {
	root := Root(t.TempDir())
	s := &Session{id: "a", writable: true, approvals: map[string]Approval{}, allowed: func(id, path string) bool { return id == "a" && path == root }}
	send := func(method string, fields M) Approval {
		fields["threadId"] = "a"
		fields["turnId"] = "t"
		fields["cwd"] = root
		fields["itemId"] = "i"
		b, _ := json.Marshal(fields)
		s.observe(Message{Method: method, Params: b, ID: json.RawMessage("1")})
		return s.approvals["1"]
	}
	const command = "item/commandExecution/requestApproval"
	for kind, want := range map[string]string{"humanCommand": "checkpoint", "writeStdin": "stdin", "command": "command"} {
		q := send(command, M{"kind": kind, "command": "echo ok", "availableDecisions": []string{"accept", "cancel"}})
		if q.Type != want || q.Alternative != "cancel" {
			t.Fatal(kind)
		}
	}
	network := send(command, M{"networkApprovalContext": M{"host": "example.test", "protocol": "https"}})
	if network.Target != "https · example.test" || network.Type != "network" {
		t.Fatal("missing destination")
	}
	sessionOnly := send(command, M{"command": "abc", "availableDecisions": []string{"acceptForSession", "decline"}})
	if sessionOnly.Key == "" || len(s.desktop) != 0 || !sessionOnly.supportsDecision("acceptForSession") || sessionOnly.supportsDecision("accept") {
		t.Fatal("acceptForSession-only request should stay in approvals")
	}
	for _, fields := range []M{
		{"command": "abc", "availableDecisions": []string{"acceptWithExecpolicyAmendment", "decline"}},
		{"command": "abc", "networkApprovalContext": M{"protocol": "https", "host": "a\nb"}},
		{"command": "abc", "additionalPermissions": M{"network": M{"enabled": true}}},
		{"command": "abc", "kind": "newKind"},
	} {
		if send(command, fields).Key != "" || len(s.desktop) != 1 {
			t.Fatal("unsafe command")
		}
	}
	const permission = "item/permissions/requestApproval"
	for _, profile := range []M{
		{"network": M{"enabled": true}, "x": true},
		{"fileSystem": M{"read": []string{"/"}}},
		{"fileSystem": M{"entries": []M{{"access": "write", "path": M{"type": "glob_pattern", "pattern": "*"}}}}},
	} {
		if send(permission, M{"permissions": profile}).Key != "" || len(s.desktop) != 1 {
			t.Fatal("unsupported grant")
		}
	}
	q := send(permission, M{"permissions": M{"network": M{"enabled": true}, "fileSystem": M{"entries": []M{{"access": "read", "path": M{"type": "path", "path": root}}}}}})
	if q.Type != "permission" || !strings.Contains(q.Command, root) || len(s.desktop) != 0 {
		t.Fatal("missing permission")
	}
	if _, e := q.permissionReply(Action{Kind: "accept", Patch: "other"}); e == nil {
		t.Fatal("stale grant")
	}
	reply, e := q.permissionReply(Action{Kind: "accept", Patch: q.Command})
	if e != nil || reply["scope"] != "turn" {
		t.Fatal("not turn-scoped")
	}
	if _, e := q.permissionReply(Action{Kind: "acceptForSession", Patch: "other"}); e == nil {
		t.Fatal("stale session grant")
	}
	reply, e = q.permissionReply(Action{Kind: "acceptForSession", Patch: q.Command})
	if e != nil || reply["scope"] != "session" {
		t.Fatal("not session-scoped")
	}
	reply, e = q.permissionReply(Action{Kind: "decline"})
	if e != nil || len(reply["permissions"].(M)) != 0 {
		t.Fatal("not empty")
	}
	const mcp = "mcpServer/elicitation/request"
	q = send(mcp, M{"mode": "form", "message": "Pick", "serverName": "docs", "requestedSchema": M{"type": "object", "required": []string{"a", "b"}, "properties": M{"a": M{"type": "boolean"}, "b": M{"type": "string", "enum": []string{"one", "two"}}}}})
	if q.Type != "mcp" {
		t.Fatal("missing form")
	}
	if _, e = q.mcpReply(Action{Kind: "answer", Answers: []string{"否", "forged"}}); e == nil {
		t.Fatal("unlisted value")
	}
	reply, e = q.mcpReply(Action{Kind: "answer", Answers: []string{"是", "two"}})
	if e != nil || reply["content"].(M)["a"] != true {
		t.Fatal("bad form")
	}
	if send(mcp, M{"mode": "url", "url": "https://example.test"}).Key != "" || len(s.desktop) != 1 {
		t.Fatal("url should stay on desktop")
	}
	s.observe(Message{Method: "thread/closed", Params: json.RawMessage(`{"threadId":"a"}`)})
	if s.writable || !s.awaitLoad || len(s.desktop) != 0 {
		t.Fatal("did not reset on close")
	}
}

func TestApprovalPolicyFollowsAttachedSession(t *testing.T) {
	s := &Session{id: "th", writable: true, speed: "fast", approvalPolicy: "never", changed: make(chan struct{})}
	raw, _ := json.Marshal(M{"threadId": "th", "threadSettings": M{"approvalPolicy": "on-request"}})
	s.observe(Message{Method: "thread/settings/updated", Params: raw})
	if s.approvalPolicy != "on-request" || s.speed != "fast" {
		t.Fatal("independent settings update lost")
	}
	s.detach()
	s.observe(Message{Method: "thread/settings/updated", Params: raw})
	if s.approvalPolicy != "" {
		t.Fatal("detached thread kept approval policy")
	}
}

func TestGranularPolicyIsDisplayOnly(t *testing.T) {
	var meta threadMetadata
	if err := json.Unmarshal([]byte("{\"approvalPolicy\":{\"granular\":{\"sandbox_approval\":true}}}"), &meta); err != nil {
		t.Fatal(err)
	}
	if reportedPolicy(meta.ApprovalPolicy) != "custom" {
		t.Fatal("custom policy misreported")
	}
	if (Action{ApprovalPolicy: "custom"}).options(M{}) == nil {
		t.Fatal("custom policy forwarded")
	}
}

func TestSessionApprovalsBatchAndPolicy(t *testing.T) {
	root := Root(t.TempDir())
	var mu sync.Mutex
	var calls []Message
	var replies []Message
	turnID := "t1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		for {
			var msg Message
			if conn.ReadJSON(&msg) != nil {
				return
			}
			if msg.Method == "" {
				mu.Lock()
				replies = append(replies, msg)
				mu.Unlock()
				continue
			}
			if msg.Method == "initialized" {
				continue
			}
			mu.Lock()
			calls = append(calls, msg)
			curTurn := turnID
			mu.Unlock()
			var res any = M{}
			switch msg.Method {
			case "initialize":
				res = M{"userAgent": "codex/0.120.0"}
			case "thread/start":
				res = M{"thread": M{"id": "th1", "cwd": root}, "serviceTier": "priority"}
			case "turn/start":
				res = M{"turn": M{"id": curTurn, "status": "inProgress"}}
			case "thread/read":
				res = M{"thread": M{
					"id": "th1", "cwd": root, "status": M{"type": "active"},
					"turns": []M{{
						"id": curTurn, "status": "completed",
						"items": []M{{
							"id": "fc1", "type": "fileChange",
							"changes": []M{{"kind": M{"type": "update"}, "path": "a.go", "diff": "+ok"}},
						}},
					}},
				}}
			case "thread/turns/list":
				res = M{"data": []M{{"id": curTurn, "status": "completed"}}}
			case "thread/items/list":
				res = M{"data": []M{{
					"turnId": curTurn,
					"item": M{
						"id": "fc1", "type": "fileChange",
						"changes": []M{{"kind": M{"type": "update"}, "path": "a.go", "diff": "+ok"}},
					},
				}}}
			}
			if err := conn.WriteJSON(M{"id": msg.ID, "result": res}); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	client, err := initialize(ctx, ws, "")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	if err := client.Decide(json.RawMessage("99"), "bogus"); err == nil {
		t.Fatal("invalid decision accepted")
	}

	w := &Workspace{Client: client, Root: root, Host: "host", Control: true, sessions: map[string]*Session{}}
	if _, err := w.New(ctx, Action{Kind: "send", Text: "hi", ApprovalPolicy: "bogus", Nonce: RandomKey()}); !errors.Is(err, ErrStale) {
		t.Fatalf("invalid approvalPolicy accepted: %v", err)
	}
	id, err := w.New(ctx, Action{Kind: "send", Text: "start", Speed: "fast", Model: "example", ApprovalPolicy: "on-request", Nonce: RandomKey()})
	if err != nil || id != "th1" {
		t.Fatalf("Workspace.New failed: id=%q err=%v", id, err)
	}
	mu.Lock()
	var threadStartPolicy, turnStartPolicy string
	for _, c := range calls {
		var p map[string]any
		_ = json.Unmarshal(c.Params, &p)
		if c.Method == "thread/start" {
			threadStartPolicy, _ = p["approvalPolicy"].(string)
			if p["serviceTier"] != "priority" || p["model"] != "example" {
				t.Error("lost speed or model when setting approval policy")
			}
		}
		if c.Method == "turn/start" {
			turnStartPolicy, _ = p["approvalPolicy"].(string)
		}
	}
	mu.Unlock()
	if threadStartPolicy != "on-request" || turnStartPolicy != "on-request" {
		t.Fatalf("approvalPolicy not forwarded: thread/start=%q turn/start=%q", threadStartPolicy, turnStartPolicy)
	}

	w.mu.Lock()
	s := w.sessions[id]
	w.mu.Unlock()
	if s == nil {
		t.Fatal("missing session")
	}
	st, err := s.Mobile(ctx)
	if err != nil || st.Speed != "fast" || st.ApprovalPolicy != "on-request" {
		t.Fatalf("State.ApprovalPolicy = %q, err = %v", st.ApprovalPolicy, err)
	}

	observe := func(reqID, method string, fields M) Approval {
		fields["threadId"] = id
		fields["turnId"] = turnID
		fields["cwd"] = root
		b, _ := json.Marshal(fields)
		s.observe(Message{ID: json.RawMessage(reqID), Method: method, Params: b})
		return s.approvals[reqID]
	}

	// Command with acceptForSession + permission grant
	cmdQ := observe("10", "item/commandExecution/requestApproval", M{"command": "go test ./...", "availableDecisions": []string{"accept", "acceptForSession", "decline"}})
	permQ := observe("11", "item/permissions/requestApproval", M{"itemId": "p1", "permissions": M{"network": M{"enabled": true}}})

	// Non-owner must be rejected without mutating Codex state
	op := QueueAccess{Device: "op1", Owner: false}
	owner := QueueAccess{Device: "own1", Owner: true}
	if err := s.ActFor(ctx, Action{Kind: "acceptForSession", Key: cmdQ.Key, Nonce: RandomKey()}, op, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("operator acceptForSession allowed: %v", err)
	}
	if err := s.ActFor(ctx, Action{Kind: "acceptAll", Batch: []BatchApproval{{Key: cmdQ.Key}}, Nonce: RandomKey()}, op, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("operator acceptAll allowed: %v", err)
	}
	if err := s.ActFor(ctx, Action{Kind: "send", Text: "next", Turn: turnID, ApprovalPolicy: "never", Nonce: RandomKey()}, op, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("operator approvalPolicy override allowed: %v", err)
	}

	// Owner submits acceptForSession for command and permission
	if err := s.ActFor(ctx, Action{Kind: "acceptForSession", Key: cmdQ.Key, Nonce: RandomKey()}, owner, nil); err != nil {
		t.Fatalf("owner command acceptForSession failed: %v", err)
	}
	if err := s.ActFor(ctx, Action{Kind: "acceptForSession", Key: permQ.Key, Patch: permQ.Command, Nonce: RandomKey()}, owner, nil); err != nil {
		t.Fatalf("owner permission acceptForSession failed: %v", err)
	}

	// Batch approve: command + file change
	q1 := observe("20", "item/commandExecution/requestApproval", M{"command": "echo 1", "availableDecisions": []string{"accept", "decline"}})
	q2 := observe("21", "item/fileChange/requestApproval", M{"itemId": "fc1"})
	inQ := observe("22", "item/tool/requestUserInput", M{"questions": []M{{"id": "q1", "question": "ok?"}}})
	// Mismatched diff aborts entire batch
	if err := s.ActFor(ctx, Action{Kind: "acceptAll", Batch: []BatchApproval{{Key: q1.Key}, {Key: q2.Key, Patch: "wrong"}}, Nonce: RandomKey()}, owner, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("mismatched diff in batch accepted: %v", err)
	}
	// Input question excluded from batch
	if err := s.ActFor(ctx, Action{Kind: "acceptAll", Batch: []BatchApproval{{Key: q1.Key}, {Key: inQ.Key}}, Nonce: RandomKey()}, owner, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("input question in batch accepted: %v", err)
	}
	// Prior-turn approval rejected in batch
	qOld := observe("23", "item/commandExecution/requestApproval", M{"command": "echo old", "turnId": "t0"})
	s.mu.Lock()
	aOld := s.approvals["23"]
	aOld.turn = "t0"
	s.approvals["23"] = aOld
	s.mu.Unlock()
	if err := s.ActFor(ctx, Action{Kind: "acceptAll", Batch: []BatchApproval{{Key: q1.Key}, {Key: qOld.Key}}, Nonce: RandomKey()}, owner, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("prior-turn item in batch accepted: %v", err)
	}
	// Valid batch succeeds
	st, _ = s.Mobile(ctx)
	var filePatch string
	for _, a := range st.Approvals {
		if a.Key == q2.Key {
			filePatch = a.Command
		}
	}
	if err := s.ActFor(ctx, Action{Kind: "acceptAll", Batch: []BatchApproval{{Key: q1.Key}, {Key: q2.Key, Patch: filePatch}}, Nonce: RandomKey()}, owner, nil); err != nil {
		t.Fatalf("valid batch acceptAll failed: %v", err)
	}
	// Batch decline remaining compatible item (qOld)
	if err := s.ActFor(ctx, Action{Kind: "declineAll", Batch: []BatchApproval{{Key: qOld.Key}}, Nonce: RandomKey()}, owner, nil); err != nil {
		t.Fatalf("declineAll failed: %v", err)
	}
	// Clear input question so send can run
	s.mu.Lock()
	delete(s.approvals, "22")
	s.mu.Unlock()

	// Owner updates approvalPolicy on next turn/start
	if err := s.ActFor(ctx, Action{Kind: "send", Text: "next", Turn: turnID, ApprovalPolicy: "never", Nonce: RandomKey()}, owner, nil); err != nil {
		t.Fatalf("owner send with approvalPolicy failed: %v", err)
	}
	st, err = s.Mobile(ctx)
	if err != nil || st.ApprovalPolicy != "never" {
		t.Fatalf("State.ApprovalPolicy after turn/start = %q, err = %v", st.ApprovalPolicy, err)
	}

	// Inspect recorded JSON-RPC replies
	mu.Lock()
	gotReplies := append([]Message(nil), replies...)
	mu.Unlock()
	byID := map[string]string{}
	for _, r := range gotReplies {
		byID[string(r.ID)] = string(r.Result)
	}
	if !strings.Contains(byID["10"], `"decision":"acceptForSession"`) {
		t.Fatalf("missing acceptForSession reply for 10: %s", byID["10"])
	}
	if !strings.Contains(byID["11"], `"scope":"session"`) {
		t.Fatalf("missing session scope reply for 11: %s", byID["11"])
	}
	if !strings.Contains(byID["20"], `"decision":"accept"`) || !strings.Contains(byID["21"], `"decision":"accept"`) {
		t.Fatalf("missing batch accept replies: 20=%s 21=%s", byID["20"], byID["21"])
	}
	if !strings.Contains(byID["23"], `"decision":"decline"`) {
		t.Fatalf("missing declineAll reply for 23: %s", byID["23"])
	}
}
