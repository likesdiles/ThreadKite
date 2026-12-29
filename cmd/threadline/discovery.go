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
		Roots   []string `json:"rootPaths"`
		Created int64    `json:"createdAt,omitempty"`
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

// A source is authoritative even if its project list is empty. Fall back
// only for an absent schema, never after a read failure or partial migration.
type indexedRoot struct {
	path    string
	created int64
}

func desktopProjects() (string, []indexedRoot, error) {
	for _, name := range []string{"state_5.sqlite", ".codex-global-state.sqlite"} {
		file := indexFile(name)
		if _, err := os.Lstat(file); os.IsNotExist(err) {
			continue
		}
		db, err := indexDatabase(file)
		if err != nil {
			return "", nil, errIndex
		}
		var roots []indexedRoot
		var present bool
		if name == "state_5.sqlite" {
			roots, present, err = serverProjects(db)
		} else {
			roots, present, err = globalProjects(db)
		}
		db.Close()
		if err != nil {
			return "", nil, errIndex
		}
		if present {
			return file, roots, nil
		}
	}
	file := indexPath()
	roots, err := legacyProjects(file)
	return file, roots, err
}

func serverProjects(db *sql.DB) ([]indexedRoot, bool, error) {
	var n int
	if db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('projects','project_roots')").Scan(&n) != nil {
		return nil, false, errIndex
	}
	if n == 0 {
		return nil, false, nil
	}
	if n != 2 {
		return nil, false, errIndex
	}
	var dated bool
	if db.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('projects') WHERE name='created_at_ms')").Scan(&dated) != nil {
		return nil, false, errIndex
	}
	created := "0"
	if dated {
		created = "p.created_at_ms"
	}
	rows, err := db.Query("SELECT r.path, typeof(r.path), " + created + " FROM projects p JOIN project_roots r ON r.project_id=p.id ORDER BY p.position,p.id,r.position LIMIT 1025")
	if err != nil {
		return nil, false, errIndex
	}
	defer rows.Close()
	var paths []indexedRoot
	for rows.Next() {
		var entry indexedRoot
		var kind string
		if rows.Scan(&entry.path, &kind, &entry.created) != nil || kind != "text" || strings.IndexByte(entry.path, 0) >= 0 || len(paths) >= 1024 {
			return nil, false, errIndex
		}
		paths = append(paths, entry)
	}
	return paths, true, rows.Err()
}

// Settings also contains unrelated prompts and account data. Read just
// the project catalog and its display order, in one SQLite snapshot.
func globalProjects(db *sql.DB) ([]indexedRoot, bool, error) {
	var exists bool
	if db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='settings')").Scan(&exists) != nil {
		return nil, false, errIndex
	}
	if !exists {
		return nil, false, nil
	}
	rows, err := db.Query(`SELECT key, CASE WHEN typeof(value)='text' AND length(CAST(value AS BLOB))<=33554432 THEN value END FROM settings WHERE scope='global' AND key IN ('local-projects','project-order','electron-saved-workspace-roots')`)
	if err != nil {
		return nil, false, errIndex
	}
	defer rows.Close()
	var index projectIndex
	for rows.Next() {
		var key string
		var data []byte
		if rows.Scan(&key, &data) != nil {
			return nil, false, errIndex
		}
		switch key {
		case "local-projects":
			if json.Unmarshal(data, &index.Local) != nil || index.Local == nil {
				return nil, false, errIndex
			}
		case "project-order":
			if json.Unmarshal(data, &index.Order) != nil {
				return nil, false, errIndex
			}
		case "electron-saved-workspace-roots":
			if json.Unmarshal(data, &index.Legacy) != nil || index.Legacy == nil {
				return nil, false, errIndex
			}
		}
	}
	if rows.Err() != nil {
		return nil, false, errIndex
	}
	if index.Local == nil && index.Legacy == nil {
		return nil, false, nil
	}
	if index.Local != nil {
		index.Legacy = nil
	}
	paths, e := index.entries()
	return paths, true, e
}

func legacyProjects(file string) ([]indexedRoot, error) {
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
	return index.entries()
}

func (index projectIndex) entries() ([]indexedRoot, error) {
	ids := make([]string, 0, len(index.Local))
	for id := range index.Local {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var paths []indexedRoot
	seen := map[string]bool{}
	for _, id := range append(index.Order, ids...) {
		if !seen[id] {
			entry := index.Local[id]
			for _, path := range entry.Roots {
				paths = append(paths, indexedRoot{path, entry.Created})
			}
			seen[id] = true
		}
	}
	for _, path := range index.Legacy {
		paths = append(paths, indexedRoot{path, 0})
	}
	if len(paths) > 1024 {
		return nil, errIndex
	}
	return paths, nil
}

func pathKey(path string) string { return projectID(strings.ToLower(filepath.Clean(path))) }

// Keep the entire original index, including temporarily unavailable folders,
// out of future shares. Persist only path fingerprints in the private profile.
func (p *profile) enableSync(before profile) error {
	source, paths, err := desktopProjects()
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(paths))
	if before.Sync {
		if err := before.upgradeIndex(source, paths); err != nil {
			return err
		}
		keys = slices.Clone(before.Excluded)
		p.SyncSince = before.SyncSince
	} else {
		p.SyncSince = time.Now().UnixMilli()
		for _, entry := range paths {
			keys = append(keys, pathKey(entry.path))
		}
	}
	for _, path := range before.settings().Folders {
		keys = append(keys, pathKey(path))
	}
	slices.Sort(keys)
	p.Sync, p.Index, p.Excluded = true, source, slices.Compact(keys)
	return nil
}

// An old JSON baseline may not include every pre-existing SQLite folder.
// Keep its fingerprints (including removed manual folders). On an upgrade,
// admit only provably newer roots or roots already eligible in that baseline.
// A different CODEX_HOME or a downgrade cannot inherit the authorization.
func (p *profile) upgradeIndex(file string, paths []indexedRoot) error {
	if p.Excluded == nil {
		return errIndex
	}
	if p.Index == file {
		return nil
	}
	global, server := indexFile(".codex-global-state.sqlite"), indexFile("state_5.sqlite")
	if !(p.Index == indexPath() && (file == global || file == server) || p.Index == global && file == server) {
		return errIndex
	}
	existing := map[string]bool{}
	if p.Index == indexPath() {
		if old, err := legacyProjects(p.Index); err == nil {
			for _, item := range old {
				existing[pathKey(item.path)] = true
			}
		}
	}
	keys := slices.Clone(p.Excluded)
	for _, entry := range paths {
		key := pathKey(entry.path)
		if !existing[key] && (p.SyncSince <= 0 || entry.created <= p.SyncSince) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	p.Index, p.Excluded = file, slices.Compact(keys)
	return nil
}

func (p profile) suggestions() ([]string, error) {
	return p.discoverFolders()
}

// Remember an upgraded source in the running host. If it later disappears,
// a stale JSON backup cannot silently re-authorize folders.
func (p *profile) discoverFolders() ([]string, error) {
	file, paths, err := desktopProjects()
	if err != nil {
		return nil, errIndex
	}
	if p.Sync && p.upgradeIndex(file, paths) != nil {
		return nil, errIndex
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
	for _, entry := range paths {
		// The manual picker must show the whole bounded index even when the
		// user only wants a folder after the first 256 entries.
		if p.Sync && len(out)+len(p.Extra)+1 >= 256 {
			break
		}
		path := filepath.FromSlash(entry.path)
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
func (p *profile) syncFolders(app *bridge.App, r *Ready) bool {
	paths, err := p.discoverFolders()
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
