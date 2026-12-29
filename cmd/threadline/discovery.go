package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"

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

// Only the local account's Codex indexes can supply candidates. Never
// accept a database path from a browser or follow a replaced sidecar.
func indexDatabase(file string) (*sql.DB, error) {
	if !localVolume(file) {
		return nil, errIndex
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		path := file + suffix
		st, e := os.Lstat(path)
		if suffix != "" && os.IsNotExist(e) {
			continue
		}
		if e != nil || !st.Mode().IsRegular() || !platform.Owned(path, st) || (runtime.GOOS != "windows" && st.Mode().Perm()&0022 != 0) {
			return nil, errIndex
		}
	}
	path := filepath.ToSlash(file)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=trusted_schema(0)&_pragma=busy_timeout(150)"}
	return sql.Open("sqlite", u.String())
}
func indexFile(name string) string { return filepath.Join(filepath.Dir(indexPath()), name) }

var projectlessID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

// A missing or malformed index withdraws access. Only read the one global
// setting. Never infer membership from a directory name or a session file.
func projectlessIDs() []string {
	db, e := indexDatabase(indexFile(".codex-global-state.sqlite"))
	if e != nil {
		return nil
	}
	defer db.Close()
	var raw string
	var ids []string
	if db.QueryRow("SELECT value FROM settings WHERE scope='global' AND key='projectless-thread-ids' AND typeof(value)='text' AND length(CAST(value AS BLOB)) <= 524288").Scan(&raw) != nil || json.Unmarshal([]byte(raw), &ids) != nil || len(ids) > 8192 {
		return nil
	}
	for _, id := range ids {
		if !projectlessID.MatchString(id) {
			return nil
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// Pin the format at opt-in. Switching from the legacy file to a populated
// database must not silently share projects missing from the old baseline.
func projectSource() (string, error) {
	file := indexFile("state_5.sqlite")
	if _, err := os.Lstat(file); os.IsNotExist(err) {
		return indexPath(), nil
	}
	db, err := indexDatabase(file)
	if err != nil {
		return "", errIndex
	}
	defer db.Close()
	var n int
	if db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('projects','project_roots')").Scan(&n) != nil {
		return "", errIndex
	}
	if n == 0 {
		return indexPath(), nil
	}
	if n != 2 {
		return "", errIndex
	}
	return file, nil
}

func projectPaths(file string) ([]string, error) {
	if file == indexFile("state_5.sqlite") {
		db, err := indexDatabase(file)
		if err != nil {
			return nil, errIndex
		}
		defer db.Close()
		rows, err := db.Query("SELECT r.path, typeof(r.path) FROM projects p JOIN project_roots r ON r.project_id=p.id ORDER BY p.position,p.id,r.position LIMIT 1025")
		if err != nil {
			return nil, errIndex
		}
		defer rows.Close()
		var paths []string
		for rows.Next() {
			var path, kind string
			if rows.Scan(&path, &kind) != nil || kind != "text" || strings.IndexByte(path, 0) >= 0 || len(paths) >= 1024 {
				return nil, errIndex
			}
			paths = append(paths, path)
		}
		if rows.Err() != nil {
			return nil, errIndex
		}
		return paths, nil
	}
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
	source, err := projectSource()
	if err != nil {
		return err
	}
	var keys []string
	if before.Sync && before.Index == indexPath() && source != before.Index {
		// A schema upgrade requires a fresh exclusion baseline.
		before.Sync = false
	}
	if before.Sync {
		if before.Index != source || before.Excluded == nil {
			return errIndex
		}
		keys = slices.Clone(before.Excluded)
	} else {
		p.Index = source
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
	p.Sync, p.Index, p.Excluded = true, source, slices.Compact(keys)
	return nil
}

func (p profile) suggestions() ([]string, error) {
	file, err := projectSource()
	if err != nil {
		return nil, errIndex
	}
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
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			// The WAL or schema can change while the main file stays untouched.
			if p.syncFolders(app, &ready) && publish(ready) != nil {
				return
			}
		}
	}
}
