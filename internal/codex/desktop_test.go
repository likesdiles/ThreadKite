package codex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

func TestRunningCountForSleep(t *testing.T) {
	w := &Workspace{}
	w.SetGroup(nil)
	a, b := w.register("a"), w.register("b")
	a.writable = true
	live := map[string]*Workspace{"a": w, "b": w, "unscoped": nil}
	for _, s := range []*Session{a, b} {
		raw, _ := json.Marshal(M{"threadId": s.id, "turn": M{"id": "t"}})
		s.observe(Message{Method: "turn/started", Params: raw})
	}
	if runningCount(live) != 1 {
		t.Fatal("unjoined task counted")
	}
	b.writable = true
	if runningCount(live) != 2 {
		t.Fatal("missing second task")
	}
	a.observe(Message{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"a","turn":{"id":"t","status":"failed"}}`)})
	if runningCount(live) != 1 {
		t.Fatal("failure did not release")
	}
	b.observe(Message{Method: "thread/closed", Params: json.RawMessage(`{"threadId":"b"}`)})
	if runningCount(live) != 0 {
		t.Fatal("closed task left assertion")
	}
	a.observe(Message{Method: "thread/status/changed", Params: json.RawMessage(`{"threadId":"a","status":{"type":"active"}}`)})
	if runningCount(live) != 1 {
		t.Fatal("status-only update missing")
	}
	a.observe(Message{Method: "thread/status/changed", Params: json.RawMessage(`{"threadId":"a","status":{"type":"idle"}}`)})
	if runningCount(live) != 0 {
		t.Fatal("idle thread left assertion")
	}
}

func TestDesktopLifecycle(t *testing.T) {
	end := int64(44)
	for _, tc := range []struct {
		turn Turn
		want bool
	}{
		{Turn{ID: "x", Status: "interrupted", StartedAt: 11}, true},
		{Turn{ID: "x", Status: "interrupted", StartedAt: 11, CompletedAt: &end}, false},
		{Turn{ID: "x", Status: "interrupted"}, false},
		{Turn{ID: "x", Status: "inProgress"}, true},
		{Turn{ID: "x", Status: "failed", StartedAt: 11}, false},
		{Turn{ID: "x", Status: "completed", StartedAt: 11}, false},
	} {
		if externalRunning(tc.turn) != tc.want {
			t.Fatal(tc)
		}
	}
}

func TestDesktopLockSafety(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS flock visibility")
	}
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	dir := filepath.Join(home, "thread-writer-locks")
	id := "018fefad-1234-7111-8901-000000000001"
	if localWriterDirectory(filepath.Join(home, "custom.sock")) != "" {
		t.Fatal("custom socket")
	}
	c := &Client{writerDir: localWriterDirectory(filepath.Join(home, "app-server-control", "app-server-control.sock"))}
	if c.writer(id) != writerUnknown {
		t.Fatal("missing lock directory")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if c.writer(id) != writerFree || c.writer("../"+id) != writerUnknown {
		t.Fatal("bad path check")
	}
	file := filepath.Join(dir, id+".lock")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("probe created a file")
	}
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if c.writer(id) != writerFree {
		t.Fatal("unlocked file counted as writer")
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if c.writer(id) != writerHeld {
		t.Fatal("exclusive writer not detected")
	}
	w := &Workspace{Root: home, Shared: true, Control: true, Client: c}
	if w.Restore(context.Background(), id) != ErrStale {
		t.Fatal("resumed while owned")
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_UN); err != nil || c.writer(id) != writerFree {
		t.Fatal("release not detected")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/null", file); err != nil {
		t.Fatal(err)
	}
	if c.writer(id) != writerUnknown {
		t.Fatal("followed untrusted lock")
	}
}
