package codex

import (
	"encoding/json"
	"strings"
	"testing"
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
	for _, fields := range []M{
		{"command": "abc", "availableDecisions": []string{"acceptForSession", "decline"}},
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
