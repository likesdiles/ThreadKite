//go:build !windows

package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const discoveredID = "cccccccc-1111-2222-3333-444444444444"
const independentID = "dddddddd-1111-2222-3333-444444444444"
const testExe = "/opt/Thread Kite/threadline"

func TestProjectAccessLifecycle(t *testing.T) {
	l, q, _ := fixture(t)
	if _, err := l.Configure(testExe, q.Root, q.Device, "read"); err != nil {
		t.Fatal(err)
	}
	hook := func(root, id, parent string) {
		b, _ := json.Marshal(map[string]any{"conversationId": id, "rootConversationId": parent, "workspacePaths": []string{root}, "hookEventName": "SessionStart", "lastUserInput": "not for storage"})
		l.Hook(bytes.NewReader(b))
	}
	hook(q.Root, discoveredID, q.Thread)
	hook(l.Home, discoveredID, "")
	hook(q.Root, "../other", "")
	if len(l.Grants()) != 1 {
		t.Fatal("foreign grant")
	}
	hook(q.Root, discoveredID, "")
	query := Request{Device: q.Device, Root: q.Root, Thread: discoveredID}
	if g, ok := l.grant(query); !ok || g.Send || g.Independent() || strings.Contains(g.Name, "storage") {
		t.Fatal("wrong discovered access")
	}
	if _, err := l.Configure(testExe, q.Root, q.Device, "read"); err != nil || len(l.Grants()) != 2 {
		t.Fatal("repeat setup", err)
	}
	if l.CanAttach(q.Device, q.Root, discoveredID) {
		t.Fatal("read-only upload")
	}
	if _, err := l.Configure(testExe, q.Root, q.Device, "send"); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.grant(query); ok {
		t.Fatal("old index reused across permission change")
	}
	hook(q.Root, discoveredID, "")
	if !l.CanAttach(q.Device, q.Root, discoveredID) || l.CanAttach(strings.Repeat("a", 32), q.Root, discoveredID) {
		t.Fatal("bad device scope")
	}
	// Explicit per-conversation read-only selection takes precedence.
	write(t, filepath.Join(l.dir(), "grants.json"), []byte(`[{"device":"`+q.Device+`","root":"`+q.Root+`","thread":"`+discoveredID+`","name":"only","send":false}]`))
	if l.CanAttach(q.Device, q.Root, discoveredID) {
		t.Fatal("overrode read-only grant")
	}
	write(t, filepath.Join(l.dir(), "grants.json"), []byte("[]"))
	if _, err := l.Configure(testExe, q.Root, q.Device, "off"); err != nil {
		t.Fatal(err)
	}
	hook(q.Root, discoveredID, "")
	if len(l.Grants()) != 0 {
		t.Fatal("revoked permission survived")
	}
	if _, err := l.Configure(testExe, q.Root, q.Device, "send"); err != nil || len(l.Grants()) != 0 {
		t.Fatal("old sessions resurrected")
	}
}

func TestPreserveExistingHooks(t *testing.T) {
	l, q, _ := fixture(t)
	dir := filepath.Join(q.Root, ".agents")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "hooks.json")
	prior := []byte(`{"keep":"unchanged"}`)
	write(t, path, prior)
	if _, err := l.Configure(testExe, q.Root, q.Device, "all"); err == nil || len(l.Accesses()) != 0 {
		t.Fatal("granted despite conflict")
	}
	if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, prior) {
		t.Fatal("overwrote user hook")
	}
	merged := hookConfig(testExe)
	merged["keep"] = "unchanged"
	data, _ := json.Marshal(merged)
	write(t, path, data)
	if _, err := l.Configure(testExe, q.Root, q.Device, "all"); err != nil {
		t.Fatal(err)
	}
	if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, data) {
		t.Fatal("changed merged hook")
	}
}

func TestNewConversationOwnership(t *testing.T) {
	l, q, path := fixture(t)
	newPath := strings.Replace(path, q.Thread, independentID, 1)
	if err := os.MkdirAll(filepath.Dir(newPath), 0700); err != nil {
		t.Fatal(err)
	}
	write(t, newPath, []byte(transcript))
	start := Request{Device: q.Device, Root: q.Root, Start: true, Send: true, Model: "pro", Text: "test"}
	called := 0
	meta := `{"response":{"conversationMetadata":{"metadata":{"rootConversationId":"` + independentID + `","workspaces":[],"workspaceUris":[]}}}}`
	srv := server{local: l, canStart: true, writable: true, run: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "get-conversation-metadata" {
			return []byte(meta), nil
		}
		called++
		if !slices.Equal(args, []string{"new-conversation", "--model=pro", "test"}) {
			t.Fatalf("bad start %v", args)
		}
		return []byte(`{"response":{"newConversation":{"conversationId":"` + independentID + `","prompt":"test"}}}`), nil
	}}
	if srv.handle(t.Context(), start).Created != "" || called != 0 {
		t.Fatal("existing grant allowed creation")
	}
	if _, err := l.Configure(testExe, q.Root, q.Device, "create"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(q.Root, ".agents")); !os.IsNotExist(err) {
		t.Fatal("independent setup modified workspace")
	}
	invalid := start
	invalid.Thread = testThread
	if srv.handle(t.Context(), invalid).Created != "" || called != 0 {
		t.Fatal("accepted supplied id")
	}
	if srv.handle(t.Context(), start).Created != independentID || called != 1 {
		t.Fatal("start failed")
	}
	read := Request{Device: q.Device, Root: q.Root, Thread: independentID}
	if v := srv.handle(t.Context(), read).Snapshot; v == nil || !v.Writable {
		t.Fatal("lost new conversation")
	}
	if l.CanAttach(q.Device, q.Root, independentID) {
		t.Fatal("project attachments enabled for independent conversation")
	}
	other := read
	other.Device = strings.Repeat("a", 32)
	if srv.handle(t.Context(), other).Snapshot != nil {
		t.Fatal("exposed to another owner")
	}
	meta = string(metadata(read))
	if srv.handle(t.Context(), read).Snapshot != nil {
		t.Fatal("unexpected workspace allowed")
	}
	if _, err := l.Configure(testExe, q.Root, q.Device, "off"); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.grant(read); ok {
		t.Fatal("retained independent thread after revocation")
	}
}

func TestStartRefusalEndsAtDispatch(t *testing.T) {
	l, q, _ := fixture(t)
	if _, err := l.Configure(testExe, q.Root, q.Device, "create"); err != nil {
		t.Fatal(err)
	}
	start := Request{Device: q.Device, Root: q.Root, Start: true, Send: true, Text: "test"}
	called := 0
	s := server{local: l, writable: true, run: func(context.Context, ...string) ([]byte, error) {
		called++
		return nil, context.DeadlineExceeded
	}}
	refused := func() {
		t.Helper()
		if !s.handle(t.Context(), start).Refused || called != 0 {
			t.Fatal("expected refusal before dispatch")
		}
	}
	refused() // AgentAPI lacks new-conversation.
	s.canStart = true
	grants := filepath.Join(l.dir(), "grants.json")
	write(t, grants, []byte("{"))
	refused()
	write(t, grants, []byte("[]"))
	a, ok := l.access(start)
	if !ok {
		t.Fatal("no rule")
	}
	dir := l.records(a)
	if err := os.Rename(dir, dir+"-original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir+"-original", dir); err != nil {
		t.Fatal(err)
	}
	refused()
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir+"-original", dir); err != nil {
		t.Fatal(err)
	}
	if r := s.handle(t.Context(), start); r != (response{}) || called != 1 {
		t.Fatal("timeout after dispatch must stay unconfirmed")
	}
}
