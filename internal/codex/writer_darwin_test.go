package codex

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestDesktopLockSafety(t *testing.T) {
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
