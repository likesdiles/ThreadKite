package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGitInOneVisibleChild(t *testing.T) {
	root := t.TempDir()
	tools := Tools{Root: root}
	t.Setenv("HOME", t.TempDir())
	initRepo := func(path string) {
		t.Helper()
		if err := exec.Command("git", "init", "-q", path).Run(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "work.txt"), []byte("project"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	other := t.TempDir()
	initRepo(other)
	if err := os.Symlink(other, filepath.Join(root, "outside")); err != nil {
		t.Fatal(err)
	}
	initRepo(filepath.Join(root, ".hidden"))
	if _, err := tools.Git(context.Background()); err == nil {
		t.Fatal("selected hidden or external repository")
	}
	initRepo(filepath.Join(root, "visible"))
	if status, err := tools.Git(context.Background()); err != nil || !strings.Contains(status, "visible/\n?? work.txt") {
		t.Fatal(status, err)
	}
	initRepo(filepath.Join(root, "another"))
	if _, err := tools.Git(context.Background()); err == nil {
		t.Fatal("ambiguous repository")
	}
}

func TestConfinedFiles(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{".env", "example.key", "readme.md"} {
		if e := os.WriteFile(filepath.Join(root, name), []byte("text"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.Symlink(".env", filepath.Join(root, "shortcut")); e != nil {
		t.Fatal(e)
	}
	tools := &Tools{Root: root}
	if v, e := tools.Files("readme.md"); e != nil || v != "text" {
		t.Fatal(v, e)
	}
	for _, p := range []string{"shortcut", "../", "example.key", ".env", "/", "node_modules", "../other/file"} {
		if _, e := tools.Files(p); e == nil {
			t.Fatalf("allowed %v", p)
		}
	}
	if _, e := tools.Shell("one", "start", ""); e == nil {
		t.Fatal("default terminal enabled")
	}
}
func TestTerminalIsolation(t *testing.T) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires a PTY")
	}
	t.Setenv("HOME", t.TempDir())
	tools := &Tools{Root: t.TempDir(), Terminal: true}
	defer tools.Close("")
	if _, e := tools.Shell("one", "start", ""); e != nil {
		t.Fatal(e)
	}
	if _, e := tools.Shell("two", "read", ""); e == nil {
		t.Fatal("terminal leaked")
	}
	if _, e := tools.Shell("one", "write", "printf 'ok-%d\\n' 42\n"); e != nil {
		t.Fatal(e)
	}
	for range 100 {
		b, e := tools.Shell("one", "read", "")
		if e != nil {
			t.Fatal(e)
		}
		if strings.Contains(b, "ok-42") {
			tools.Close("one")
			if _, e := tools.Shell("one", "read", ""); e == nil {
				t.Fatal("still active")
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no shell output")
}
