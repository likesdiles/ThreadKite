package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"threadline/internal/bridge"
	"threadline/internal/codex"
	"threadline/internal/platform"
)

// Only read Codex's project index following a local opt-in. Never forward
// unrelated desktop state (history, prompts or account data) to the panel.
type projectIndex struct {
	Local map[string]struct {
		Roots []string `json:"rootPaths"`
	} `json:"local-projects"`
	Order  []string `json:"project-order"`
	Legacy []string `json:"electron-saved-workspace-roots"`
}

var errIndex = errors.New("无法安全读取本机 Codex 项目列表，请检查桌面版配置或手动添加文件夹")
var localVolume = func(path string) bool { return filepath.IsAbs(path) && !strings.HasPrefix(path, `\\`) }

func indexPath() string {
	dir := os.Getenv("CODEX_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".codex")
	}
	return filepath.Join(dir, ".codex-global-state.json")
}

func projectPaths(file string) ([]string, error) {
	if !localVolume(file) {
		return nil, errIndex
	}
	st, err := os.Lstat(file)
	const maxSize = 32 << 20
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxSize || !platform.Owned(file, st) {
		return nil, errIndex
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, errIndex
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(st, info) {
		return nil, errIndex
	}
	var index projectIndex
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil || len(data) > maxSize || json.Unmarshal(data, &index) != nil || (index.Local == nil && index.Legacy == nil) {
		return nil, errIndex
	}
	ids := make([]string, 0, len(index.Local))
	for id := range index.Local {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var paths []string
	seen := map[string]bool{}
	for _, id := range append(index.Order, ids...) {
		if !seen[id] {
			paths = append(paths, index.Local[id].Roots...)
			seen[id] = true
		}
	}
	paths = append(paths, index.Legacy...)
	if len(paths) > 1024 {
		return nil, errIndex
	}
	return paths, nil
}

func pathKey(path string) string { return projectID(strings.ToLower(filepath.Clean(path))) }

// Keep the entire original index, including temporarily unavailable folders,
// out of future shares. Persist only path fingerprints in the private profile.
func (p *profile) enableSync(before profile) error {
	var keys []string
	if before.Sync {
		if before.Index != indexPath() || before.Excluded == nil {
			return errIndex
		}
		keys = slices.Clone(before.Excluded)
	} else {
		p.Index = indexPath()
		paths, err := projectPaths(p.Index)
		if err != nil {
			return err
		}
		keys = make([]string, 0, len(paths))
		for _, path := range paths {
			keys = append(keys, pathKey(path))
		}
	}
	for _, path := range before.settings().Folders {
		keys = append(keys, pathKey(path))
	}
	slices.Sort(keys)
	p.Sync, p.Index, p.Excluded = true, indexPath(), slices.Compact(keys)
	return nil
}

func (p profile) suggestions() ([]string, error) {
	file := indexPath()
	if p.Sync && (file != p.Index || p.Excluded == nil) {
		return nil, errIndex
	}
	paths, err := projectPaths(file)
	if err != nil {
		return nil, err
	}
	ignored := map[string]bool{}
	for _, k := range p.Excluded {
		ignored[k] = true
	}
	for _, path := range p.settings().Folders {
		ignored[pathKey(path)] = true
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return nil, errIndex
	}
	out := []string{}
	for _, path := range paths {
		// The manual picker must show the whole bounded index even when the
		// user only wants a folder after the first 256 entries.
		if p.Sync && len(out)+len(p.Extra)+1 >= 256 {
			break
		}
		path = filepath.FromSlash(path)
		// The Windows chooser can offer an extended drive path under its
		// ordinary name for explicit review. Do not broaden automatic grants
		// or reinterpret the fingerprints in an existing sync profile.
		if filepath.Separator == '\\' && !p.Sync {
			if strings.HasPrefix(path, `\\?\`) {
				path = strings.TrimPrefix(path, `\\?\`)
				if strings.ContainsAny(path, `/<>|"?*`) || strings.Contains(path, `.\`) || strings.Contains(path, ` \`) || strings.HasSuffix(path, ".") || strings.HasSuffix(path, " ") {
					continue
				}
			}
			path = strings.TrimRight(path, `\`)
		}
		key := pathKey(path)
		if ignored[key] || !localVolume(path) || filepath.Dir(path) == path || strings.EqualFold(path, home) || filepath.Clean(path) != path {
			continue
		}
		root := codex.Root(path)
		if root == "" || !strings.EqualFold(root, path) || !localVolume(root) {
			continue
		}
		st, err := os.Stat(root)
		if err != nil || !st.IsDir() {
			continue
		}
		ignored[key] = true
		out = append(out, root)
	}
	return out, nil
}

// Revoke dynamic access on a missing, unreadable or replaced index. Manual
// folders stay available. A change never affects the primary pairing scope.
func (p profile) syncFolders(app *bridge.App, r *Ready) bool {
	paths, err := p.suggestions()
	if slices.Equal(paths, r.Synced) && r.SyncIssue == (err != nil) {
		return false
	}
	r.Synced, r.SyncIssue = paths, err != nil
	setAdditionalFolders(app, append(slices.Clone(p.Extra), paths...))
	return true
}

func (p profile) watchFolders(ctx context.Context, app *bridge.App, ready Ready, publish func(Ready) error) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	var prev os.FileInfo
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			st, err := os.Lstat(p.Index)
			if err == nil && prev != nil && os.SameFile(prev, st) && prev.ModTime() == st.ModTime() && prev.Size() == st.Size() && !ready.SyncIssue {
				continue
			}
			prev = st
			if p.syncFolders(app, &ready) && publish(ready) != nil {
				return
			}
		}
	}
}
