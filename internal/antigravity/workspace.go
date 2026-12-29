package antigravity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"threadline/internal/platform"
)

// AgentAPI creates in the calling Sidecar's dedicated project. Give each
// explicitly configured folder its own named endpoint, never a union mount.
func workspaceID(root string) string {
	h := sha256.Sum256([]byte(root))
	return hex.EncodeToString(h[:16])
}
func workspaceURI(root string) string {
	path := filepath.ToSlash(root)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func (l Local) workerFile(key string) string {
	return filepath.Join(l.Home, ".gemini/config/sidecars", "threadkite-"+key, "sidecar.json")
}
func workerConfig(exe, root string) map[string]any {
	return map[string]any{
		"display_name": "ThreadKite · " + filepath.Base(root),
		"description":  "Create conversations in " + root,
		"command":      exe, "args": []string{"-antigravity-worker=" + workspaceID(root)},
		"restart_policy":    "on-failure",
		"agent_permissions": map[string]any{"workspace_uris": []string{workspaceURI(root)}},
	}
}
func (l Local) SetupWorkspace(exe, root string) (string, error) {
	if !l.ready() || !l.ValidateProject(root) || !filepath.IsAbs(exe) {
		return "", unavailable
	}
	ok := false
	for _, a := range l.Accesses() {
		if a.Root == root && a.CanStart() && a.Discover() {
			ok = true
			break
		}
	}
	if !ok {
		return "", unavailable
	}
	key := workspaceID(root)
	path := l.workerFile(key)
	dir := filepath.Dir(path)
	if platform.MakePrivateDir(dir) != nil || !private(dir, true) {
		return "", unavailable
	}
	if real, e := filepath.EvalSymlinks(dir); e != nil || real != dir {
		return "", unavailable
	}
	if e := create(path, workerConfig(exe, root)); e != nil && !os.IsExist(e) {
		return "", e
	}
	if l.workerRoot(key, exe) != root {
		return "", unavailable
	}
	return "threadkite-" + key, nil
}
func (l Local) workerRoot(key, exe string) string {
	if !deviceID.MatchString(key) {
		return ""
	}
	path := l.workerFile(key)
	if !private(path, false) {
		return ""
	}
	raw, e := os.ReadFile(path)
	var cfg struct {
		Perm struct {
			URIs []string `json:"workspace_uris"`
		} `json:"agent_permissions"`
	}
	if e != nil || len(raw) > 65536 || json.Unmarshal(raw, &cfg) != nil || len(cfg.Perm.URIs) != 1 {
		return ""
	}
	root := folderURI(cfg.Perm.URIs[0])
	if !l.ValidateProject(root) || workspaceID(root) != key {
		return ""
	}
	var got map[string]any
	if json.Unmarshal(raw, &got) != nil {
		return ""
	}
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(workerConfig(exe, root))
	if !bytes.Equal(a, b) {
		return ""
	}
	return root
}
func (l Local) WorkspaceOnline(root string) bool {
	key := workspaceID(root)
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	c, e := l.dialAt(ctx, key)
	if e != nil {
		return false
	}
	c.Close()
	return true
}
