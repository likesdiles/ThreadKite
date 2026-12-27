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

func TestSearchFilesConfinementAndRanking(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	mustWrite := func(rel string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Allowed files
	mustWrite("app.vue")
	mustWrite("web/src/App.vue")
	mustWrite("web/src/AppHelper.vue")
	mustWrite("docs/my-app-guide.md")
	mustWrite("internal/workspace/tools.go")
	mustWrite("README.md")
	// Excluded files & folders
	mustWrite(".env")
	mustWrite(".git/config")
	mustWrite("cert.pem")
	mustWrite("private.key")
	mustWrite("node_modules/pkg/app.js")
	mustWrite("dist/app.bundle.js")
	// Symlinks (file and directory)
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "linked-app.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked-dir")); err != nil {
		t.Fatal(err)
	}

	tools := &Tools{Root: root}
	all, err := tools.SearchFiles(context.Background(), "", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		if strings.Contains(p, ".env") || strings.Contains(p, ".git") || strings.HasSuffix(p, ".key") ||
			strings.HasSuffix(p, ".pem") || strings.Contains(p, "node_modules") || strings.Contains(p, "dist") ||
			strings.Contains(p, "linked-") || strings.Contains(p, "secret.txt") {
			t.Fatalf("unsafe or symlinked path leaked: %s", p)
		}
	}
	if len(all) != 6 {
		t.Fatalf("expected 6 allowed files, got %d: %v", len(all), all)
	}

	// Exact match and basename prefix ranking
	ranked, err := tools.SearchFiles(context.Background(), "app.vue", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(ranked) < 2 || ranked[0] != "app.vue" || ranked[1] != "web/src/App.vue" {
		t.Fatalf("unexpected exact ranking: %v", ranked)
	}

	prefixRanked, err := tools.SearchFiles(context.Background(), "app", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(prefixRanked) < 4 {
		t.Fatalf("expected at least 4 matches for 'app', got %v", prefixRanked)
	}
	if prefixRanked[0] != "app.vue" || prefixRanked[1] != "web/src/App.vue" || prefixRanked[2] != "web/src/AppHelper.vue" {
		t.Fatalf("expected prefix matches first, got %v", prefixRanked)
	}
	if prefixRanked[3] != "docs/my-app-guide.md" {
		t.Fatalf("expected substring match after prefix matches, got %v", prefixRanked)
	}

	// Cache TTL: newly added file shouldn't appear until TTL expires
	mustWrite("late-added.txt")
	cached, err := tools.SearchFiles(context.Background(), "late-added", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(cached) != 0 {
		t.Fatalf("expected cached index without late-added.txt, got %v", cached)
	}
	tools.mu.Lock()
	tools.fileCacheAt = time.Now().Add(-fileCacheTTL - time.Second)
	tools.mu.Unlock()
	refreshed, err := tools.SearchFiles(context.Background(), "late-added", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(refreshed) != 1 || refreshed[0] != "late-added.txt" {
		t.Fatalf("expected refreshed index to include late-added.txt, got %v", refreshed)
	}
}

func TestSearchFilesCapAndLimit(t *testing.T) {
	root := t.TempDir()
	// Create 30 files in one dir and verify limit clamping (<= 20)
	for i := 0; i < 30; i++ {
		name := filepath.Join(root, "file-"+string(rune('a'+i/26))+string(rune('a'+i%26))+".txt")
		if err := os.WriteFile(name, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	tools := &Tools{Root: root}
	res, err := tools.SearchFiles(context.Background(), "file-", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != maxSearchLimit {
		t.Fatalf("expected limit clamped to %d, got %d", maxSearchLimit, len(res))
	}
	// Verify empty root is rejected
	if _, err := (&Tools{}).SearchFiles(context.Background(), "a", 10); err == nil {
		t.Fatal("expected error for empty root")
	}
}

func TestSearchFilesEntryCap(t *testing.T) {
	root := t.TempDir()
	// Create 5010 files across 10 directories to verify the 5,000 indexed entry cap
	for d := 0; d < 10; d++ {
		dir := filepath.Join(root, "d"+string(rune('0'+d)))
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 501; i++ {
			name := filepath.Join(dir, "f"+string(rune('a'+i/26))+string(rune('a'+i%26))+".txt")
			if err := os.WriteFile(name, nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	tools := &Tools{Root: root}
	files, err := tools.indexFiles(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != maxIndexedFiles {
		t.Fatalf("expected indexed file count capped at %d, got %d", maxIndexedFiles, len(files))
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
