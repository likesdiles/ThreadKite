package antigravity

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Run the same contract against Unix sockets and user-scoped Windows pipes.
// Only the external agentapi command is substituted.
func TestDesktopIPC(t *testing.T) {
	base := t.TempDir()
	if runtime.GOOS == "darwin" {
		dir, e := os.MkdirTemp("/tmp", "tkipc-")
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { os.RemoveAll(dir) })
		base = dir
	}
	home, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	l := Local{Home: home}
	exe := filepath.Join(home, "Thread Kite", "ThreadKite.exe")
	q := Request{Device: strings.Repeat("a", 32), Thread: "27777777-5555-4444-3333-111111111111", Root: filepath.Join(home, "项目 one")}
	path := filepath.Join(home, ".gemini/antigravity/brain", q.Thread, ".system_generated/logs/transcript.jsonl")
	for _, dir := range []string{q.Root, filepath.Dir(path)} {
		if err = os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(path, []byte("{\"step_index\":0,\"type\":\"PLANNER_RESPONSE\",\"source\":\"MODEL\",\"content\":\"ok\"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = l.Configure(exe, q.Root, q.Device, "review"); err != nil {
		t.Fatal(err)
	}
	if s := l.Status(); !s.Configured || s.Online || len(s.Rules) != 1 {
		t.Fatal("bad offline status", s)
	}
	listener, err := l.listen()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	defer listener.Close()
	uriPath := filepath.ToSlash(q.Root)
	if runtime.GOOS == "windows" {
		uriPath = "/" + uriPath
	}
	uri := (&url.URL{Scheme: "file", Path: uriPath}).String()
	srv := server{local: l, writable: true, run: func(ctx context.Context, a ...string) ([]byte, error) {
		if len(a) != 2 || a[0] != "get-conversation-metadata" || a[1] != q.Thread {
			return nil, unavailable
		}
		return []byte("{\"response\":{\"conversationMetadata\":{\"metadata\":{\"rootConversationId\":\"" + q.Thread + "\",\"workspaces\":[{\"workspaceFolderAbsoluteUri\":\"" + uri + "\"}]}}}}"), nil
	}}
	go srv.serve(ctx, listener)
	if !l.Status().Online {
		t.Fatal("private transport unavailable")
	}
	if other, e := l.listen(); e == nil {
		other.Close()
		t.Fatal("duplicate sidecar")
	}
	hook := func(event string) hookOutput {
		input, _ := json.Marshal(map[string]any{"hookEventName": event, "workspacePaths": []string{filepath.ToSlash(q.Root)}, "transcriptPath": filepath.ToSlash(path), "conversationId": q.Thread, "rootConversationId": q.Thread, "invocationNum": 0, "toolCall": map[string]any{"id": "call", "name": "read_file", "args": map[string]string{"path": "sample.txt"}}})
		return l.Hook(strings.NewReader(string(input)))
	}
	if hook("PreInvocation") != (hookOutput{}) {
		t.Fatal("unexpected initial decision")
	}
	s := l.Status()
	raw, _ := json.Marshal(s)
	if len(s.Rules) != 1 || s.Rules[0].Sessions != 1 || strings.Contains(string(raw), l.Accesses()[0].Key) {
		t.Fatal("unsafe or missing grant status")
	}
	out := make(chan hookOutput, 1)
	go func() { out <- hook("PreToolUse") }()
	var snap Snapshot
	for {
		snap, err = l.Do(ctx, q)
		if err != nil || snap.Control == nil {
			t.Fatalf("read active turn: %v, %+v", err, snap)
		}
		if len(snap.Control.Pending) == 1 {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("missing request")
		}
		time.Sleep(15 * time.Millisecond)
	}
	action := q
	action.Send = true
	action.Action = "approve"
	action.Ticket = snap.Control.Pending[0].ID
	if _, err = l.Do(ctx, action); err != nil {
		t.Fatal(err)
	}
	select {
	case reply := <-out:
		if reply.Decision != "auto_approve" {
			t.Fatal(reply)
		}
	case <-ctx.Done():
		t.Fatal("missing approval")
	}
	if _, err = l.Do(ctx, action); err == nil {
		t.Fatal("replayed approval")
	}
	action.Action, action.Ticket = "stop", snap.Control.Turn
	if _, err = l.Do(ctx, action); err != nil || hook("PostInvocation").TerminationBehavior != "terminate" {
		t.Fatal("stop", err)
	}
	if _, err = l.Configure(exe, q.Root, q.Device, "off"); err != nil {
		t.Fatal(err)
	}
	if _, err = l.Do(ctx, q); err == nil {
		t.Fatal("read after revoke")
	}
}
