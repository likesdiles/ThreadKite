package codex

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
	"threadline/internal/platform"
	"threadline/internal/wintest"
)

func TestDesktopWriterWindows(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	dir := filepath.Join(home, "thread-writer-locks")
	c := Client{writerDir: localWriterDirectory(filepath.Join(home, "app-server-control", "app-server-control.sock"))}
	id := "018fefad-1234-7111-8901-000000000001"
	if c.writer(id) != writerUnknown || c.writerDir != dir {
		t.Fatal("missing dir")
	}
	if e := platform.MakePrivateDir(dir); e != nil {
		t.Fatal(e)
	}
	if c.writer(id) != writerFree || c.writer("../"+id) != writerUnknown {
		t.Fatal("bad probe")
	}
	path := filepath.Join(dir, id+".lock")
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("probe created lock")
	}
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	h := windows.Handle(f.Fd())
	var ov windows.Overlapped
	if e = windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &ov); e != nil {
		t.Fatal(e)
	}
	if c.writer(id) != writerHeld {
		t.Fatal("writer missed")
	}
	if windows.UnlockFileEx(h, 0, 1, 0, &ov) != nil || c.writer(id) != writerFree {
		t.Fatal("writer release missed")
	}
}

func TestMain(m *testing.M) { os.Exit(wintest.Run(m)) }
