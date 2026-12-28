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

func TestGitSummaryAndFile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	repo := filepath.Join(root, "app")
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	git(repo, "init", "-q")
	write := func(rel string, data []byte) {
		t.Helper()
		p := filepath.Join(repo, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("keep.txt", []byte("unchanged\n"))
	write("mod.txt", []byte("line1\nline2\n"))
	write("del.txt", []byte("gone1\ngone2\n"))
	write("old.txt", []byte("alpha\nbeta\ngamma\n"))
	git(repo, "add", ".")
	git(repo, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "init")

	// Modified file
	write("mod.txt", []byte("line1\nline2-edited\nline3\n"))
	// Deleted file
	if err := os.Remove(filepath.Join(repo, "del.txt")); err != nil {
		t.Fatal(err)
	}
	// Staged added file
	write("added.txt", []byte("one\ntwo\n"))
	git(repo, "add", "added.txt")
	// Staged renamed file
	git(repo, "mv", "old.txt", "renamed.txt")
	// Untracked text file
	write("sub/new.txt", []byte("hello\nworld\n"))
	// Untracked binary file
	write("blob.bin", []byte{0x00, 0x01, 0x02, 0xff})
	// Unsafe dotfile secret and key (must be excluded from summary and rejected by GitFile)
	write(".env", []byte("SECRET=1\n"))
	write("private.key", []byte("KEY\n"))
	// Symlink escape (must be excluded and rejected)
	outside := filepath.Join(t.TempDir(), "escape.txt")
	if err := os.WriteFile(outside, []byte("outside\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, "link.txt")); err != nil {
		t.Fatal(err)
	}

	tools := &Tools{Root: root}
	summary, err := tools.GitSummary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if summary.RepoPrefix != "app" {
		t.Fatalf("repoPrefix = %q, want app", summary.RepoPrefix)
	}
	got := map[string]GitFileSummary{}
	for _, f := range summary.Files {
		got[f.Path] = f
	}
	for _, forbidden := range []string{".env", "private.key", "link.txt", "keep.txt"} {
		if _, ok := got[forbidden]; ok {
			t.Fatalf("unexpected entry %q in summary: %+v", forbidden, got[forbidden])
		}
	}
	if e := got["mod.txt"]; e.Status != "M" || e.Additions != 2 || e.Deletions != 1 || e.Binary {
		t.Fatalf("mod.txt = %+v", e)
	}
	if e := got["added.txt"]; e.Status != "A" || e.Additions != 2 || e.Deletions != 0 {
		t.Fatalf("added.txt = %+v", e)
	}
	if e := got["del.txt"]; e.Status != "D" || e.Additions != 0 || e.Deletions != 2 {
		t.Fatalf("del.txt = %+v", e)
	}
	if e := got["renamed.txt"]; e.Status != "R" || e.OldPath != "old.txt" {
		t.Fatalf("renamed.txt = %+v", e)
	}
	if e := got["sub/new.txt"]; e.Status != "U" || e.Additions != 2 || e.Deletions != 0 || e.Binary {
		t.Fatalf("sub/new.txt = %+v", e)
	}
	if e := got["blob.bin"]; e.Status != "U" || !e.Binary {
		t.Fatalf("blob.bin = %+v", e)
	}

	if _, err := tools.GitFile(t.Context(), "sub"); err == nil {
		t.Fatal("directory accepted as a single file")
	}
	if file, err := tools.GitFile(t.Context(), "*.txt"); err == nil && file.Diff != "" {
		t.Fatal("literal filename expanded into a wildcard")
	}
	// Single-file diffs
	modDiff, err := tools.GitFile(context.Background(), "mod.txt")
	if err != nil || modDiff.Truncated || !strings.Contains(modDiff.Diff, "+line2-edited") || !strings.Contains(modDiff.Diff, "@@") {
		t.Fatalf("modDiff = %+v, err = %v", modDiff, err)
	}
	untrackedDiff, err := tools.GitFile(context.Background(), "sub/new.txt")
	if err != nil || untrackedDiff.Binary || !strings.Contains(untrackedDiff.Diff, "@@ -0,0 +1,2 @@\n+hello\n+world\n") {
		t.Fatalf("untrackedDiff = %+v, err = %v", untrackedDiff, err)
	}
	binDiff, err := tools.GitFile(context.Background(), "blob.bin")
	if err != nil || !binDiff.Binary {
		t.Fatalf("binDiff = %+v, err = %v", binDiff, err)
	}
	delDiff, err := tools.GitFile(context.Background(), "del.txt")
	if err != nil || !strings.Contains(delDiff.Diff, "-gone1") {
		t.Fatalf("delDiff = %+v, err = %v", delDiff, err)
	}
	cleanDiff, err := tools.GitFile(context.Background(), "keep.txt")
	if err != nil || cleanDiff.Diff != "" {
		t.Fatalf("cleanDiff = %+v, err = %v", cleanDiff, err)
	}

	// Truncation at 256 KiB per file
	big := strings.Repeat("0123456789abcdef\n", 20000)
	write("big.txt", []byte(big))
	bigDiff, err := tools.GitFile(context.Background(), "big.txt")
	if err != nil || !bigDiff.Truncated || len(bigDiff.Diff) > maxGitDiffBytes {
		t.Fatalf("bigDiff truncated=%v len=%d err=%v", bigDiff.Truncated, len(bigDiff.Diff), err)
	}

	// Path traversal, dotfile, symlink, and flag injection rejection
	for _, bad := range []string{"", ".", "../escape.txt", "/etc/passwd", ".env", "private.key", "link.txt", "sub/../../etc/passwd", "a\\b"} {
		if _, err := tools.GitFile(context.Background(), bad); err == nil {
			t.Fatalf("GitFile allowed unsafe path %q", bad)
		}
	}
	// Leading dash filename is safe because -- separates options from paths
	if diff, err := tools.GitFile(context.Background(), "--stat"); err != nil || diff.Diff != "" {
		t.Fatalf("--stat diff=%+v err=%v", diff, err)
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
