package bridge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"threadline/internal/codex"
	"threadline/internal/link"
	"threadline/internal/workspace"
)

func TestDownloadMovedWorkspace(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "root")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "output.txt"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	a := App{Space: &codex.Workspace{Root: root}, Tools: &workspace.Tools{Root: root}}
	run := func() error {
		_, err := a.Process(context.Background(), link.Device{ID: "owner", Role: "owner"}, "file.download", []byte(`{"path":"output.txt"}`))
		return err
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(root, root+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root+".old", root); err != nil {
		t.Fatal(err)
	}
	if run() != link.Denied {
		t.Fatal("download followed a replaced project root")
	}
}

func TestTransferAccess(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	root := t.TempDir()
	a := App{Space: &codex.Workspace{Root: root, Control: true}, Tools: &workspace.Tools{Root: root}}
	run := func(role, op string, body any) (any, error) {
		b, _ := json.Marshal(body)
		return a.Process(context.Background(), link.Device{ID: "phone", Role: role}, op, b)
	}
	input := map[string]any{"name": "example.csv", "size": 3}
	for _, role := range []string{"reader", "operator"} {
		for _, op := range []string{"file.download", "tool.output", "upload.begin", "upload.chunk", "upload.cancel", "start", "action"} {
			if _, err := run(role, op, map[string]any{"files": []string{"opaque"}}); err != link.Denied {
				t.Fatal(role, op, err)
			}
		}
	}
	a.Space.Control = false
	if _, err := run("owner", "upload.begin", input); err != link.Denied {
		t.Fatal("read-only")
	}
	a.Space.Control = true
	id, err := run("owner", "upload.begin", input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = run("owner", "upload.chunk", map[string]any{"id": id, "data": []byte("hey")}); err != nil {
		t.Fatal(err)
	}
	if _, err = run("owner", "action", map[string]any{"files": []any{id}, "action": map[string]string{"kind": "queue"}}); err != link.Denied {
		t.Fatal("queued upload")
	}
	if _, err = run("owner", "upload.cancel", map[string]any{"id": id}); err != nil {
		t.Fatal(err)
	}
	var action codex.Action
	if json.Unmarshal([]byte(`{"localImages":["/private/arbitrary"]}`), &action) != nil || len(action.LocalImages) > 0 {
		t.Fatal("forged path")
	}
}
