package workspace

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUploadIsolationAndLifecycle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	u := Uploads{}
	s := TransferScope{"alice", "thread", &Tools{Root: t.TempDir()}}
	for _, name := range []string{"", ".env", "../name", "x/y", "a\\b", "/abs", "one\nname", "ab\u202etxt"} {
		if _, err := u.Begin(s, name, 0); err == nil {
			t.Fatal("unsafe name")
		}
	}
	if _, err := u.Begin(s, "abc", MaxUpload+1); err == nil {
		t.Fatal("oversize")
	}
	id, err := u.Begin(s, "示例 1.png", 8)
	if err != nil {
		t.Fatal(err)
	}
	png := []byte("\x89PNG\r\n\x1a\n")
	for _, bad := range []TransferScope{{"bob", s.Thread, s.Project}, {s.Device, "other", s.Project}, {s.Device, s.Thread, &Tools{Root: s.Project.Root}}} {
		if _, err := u.Append(bad, id, 0, png); err == nil {
			t.Fatal("different scope")
		}
		u.Cancel(bad, id)
	}
	if _, err := u.Append(s, id, 1, png); err == nil {
		t.Fatal("gap")
	}
	if _, err := u.Take(s, []string{id}); err == nil {
		t.Fatal("incomplete")
	}
	if _, err := u.Append(s, id, 0, png); err != nil {
		t.Fatal(err)
	}
	if n, err := u.Status(s, id, "示例 1.png", 8); err != nil || n != 8 {
		t.Fatal("lost acknowledgement", n, err)
	}
	if _, err := u.Status(TransferScope{"bob", s.Thread, s.Project}, id, "示例 1.png", 8); err == nil {
		t.Fatal("foreign status")
	}
	if _, err := u.Status(s, id, "other.png", 8); err == nil {
		t.Fatal("wrong file")
	}
	if _, err := u.Append(s, id, 0, png); err == nil {
		t.Fatal("replay")
	}
	if _, err := u.Take(s, []string{id, id}); err == nil {
		t.Fatal("duplicate")
	}
	second, err := u.Begin(s, "示例 1.png", 0)
	if err != nil {
		t.Fatal(err)
	}
	files, err := u.Take(s, []string{id, second})
	if err != nil || len(files) != 2 || !files[0].Image || files[1].Image || files[0].Path == files[1].Path {
		t.Fatal(files, err)
	}
	if _, err := u.Take(s, []string{id}); err == nil {
		t.Fatal("reused")
	}
	if _, err := u.Status(s, id, "示例 1.png", 8); err == nil {
		t.Fatal("consumed upload")
	}
	got, err := os.ReadFile(files[0].Path)
	if err != nil || !bytes.Equal(got, png) {
		t.Fatal(err)
	}
	info, err := os.Stat(files[0].Path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("file not private")
	}
	temp, err := u.Begin(s, "delete.zip", 128)
	if err != nil {
		t.Fatal(err)
	}
	dir := u.pending[temp].dir
	u.Revoke(s.Device)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("staged file not revoked")
	}
	if u.reserved != 8 || u.count != 2 {
		t.Fatal("quota")
	}
}

func TestProgressOnlyRenewsCompletedFilesInSameBatchScope(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(key, home)
	}
	u := Uploads{}
	s := TransferScope{"alice", "thread", &Tools{Root: home}}
	other := s
	other.Device = "bob"
	defer u.Revoke(s.Device)
	defer u.Revoke(other.Device)
	begin := func(scope TransferScope, size int64) string {
		id, err := u.Begin(scope, "item.txt", size)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first, second := begin(s, 0), begin(s, 2)
	foreign, incomplete, unrelated := begin(other, 0), begin(s, 1), begin(s, 0)
	old := time.Now().Add(-14 * time.Minute)
	for _, id := range []string{first, foreign, unrelated} {
		u.pending[id].touched = old
	}
	for _, bad := range [][]string{{foreign}, {incomplete}, {first, "unknown"}, {second}, make([]string, MaxFiles)} {
		if _, err := u.Append(s, second, 0, []byte("a"), bad...); err == nil {
			t.Fatal("invalid batch")
		}
	}
	if !u.pending[first].touched.Equal(old) {
		t.Fatal("failed write renewed lease")
	}
	if _, err := u.Append(s, second, 0, []byte("a"), first); err != nil {
		t.Fatal(err)
	}
	if !u.pending[first].touched.After(old) || !u.pending[foreign].touched.Equal(old) || !u.pending[unrelated].touched.Equal(old) {
		t.Fatal("incorrect renewal scope")
	}
}

func TestDownloadVersionScope(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	tools := Tools{Root: root}
	blob := bytes.Repeat([]byte{0, 1, 0xff}, ChunkSize)
	path := filepath.Join(root, "交付.zip")
	if err := os.WriteFile(path, blob, 0600); err != nil {
		t.Fatal(err)
	}
	part, err := tools.Download(path, 0, "", 0)
	if err != nil || part.Size != int64(len(blob)) || !bytes.Equal(part.Data, blob[:ChunkSize]) {
		t.Fatal("first block", err)
	}
	next, err := tools.Download("交付.zip", ChunkSize, part.Stamp, 0)
	if err != nil || !bytes.Equal(next.Data, blob[ChunkSize:ChunkSize*2]) {
		t.Fatal("second block", err)
	}
	if err := os.Rename(path, path+".prev"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, blob, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := tools.Download(path, ChunkSize, part.Stamp, 0); err == nil {
		t.Fatal("new version spliced")
	}
	if err := os.Symlink(path, filepath.Join(root, "linked.zip")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".local/packages"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".env", "secret.key", ".local/packages/out.zip"} {
		if err := os.WriteFile(filepath.Join(root, p), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{".env", "secret.key", "nested/../交付.zip", "linked.zip", "../交付.zip", "/etc/hosts", ".local/packages/out.zip", "."} {
		if _, err := tools.Download(p, 0, "", 0); err == nil {
			t.Fatal("read protected file", p)
		}
	}
	if _, err := tools.Download(".local/packages/out.zip", 0, "", 1); err == nil {
		t.Fatal("modified after publication")
	}
	if _, err := tools.Download(".local/packages/out.zip", 0, "", time.Now().UnixMilli()+1000); err != nil {
		t.Fatal(err)
	}
}

func TestUploadRestartAndExpiry(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(key, home)
	}
	scope := TransferScope{"alice", "thread", &Tools{Root: home}}
	first := new(Uploads)
	id, err := first.Begin(scope, "review.txt", 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = first.Append(scope, id, 0, []byte("probe")); err != nil {
		t.Fatal(err)
	}
	files, err := first.Take(scope, []string{id})
	if err != nil {
		t.Fatal(err)
	}
	next := new(Uploads)
	pending, err := next.Begin(scope, "next.txt", 1)
	if err != nil || next.count != 2 || next.reserved != 6 {
		t.Fatal(err, next.count, next.reserved)
	}
	defer next.Cancel(scope, pending)
	if err = next.reconcile(time.Now().Add(25 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(files[0].Path); !os.IsNotExist(err) || next.reserved != 1 || next.count != 1 {
		t.Fatal("failed cleanup")
	}
	if _, err = next.Status(scope, pending, "next.txt", 1); err != nil {
		t.Fatal("removed live upload")
	}
}
