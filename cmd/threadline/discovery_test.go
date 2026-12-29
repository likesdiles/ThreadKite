package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"threadline/internal/bridge"
	"threadline/internal/codex"
	"threadline/internal/link"
	"threadline/internal/preview"
	"threadline/internal/workspace"
)

func TestDesktopDiscovery(t *testing.T) {
	home := codex.Root(t.TempDir())
	t.Setenv("CODEX_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	folder := func(name string) string {
		p := filepath.Join(home, name)
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
		return p
	}
	primary, extra, old, newer := folder("fixed"), folder("manual"), folder("already present"), folder("新增项目")
	index := func(paths ...string) {
		data, err := json.Marshal(map[string]any{
			"local-projects":                 map[string]any{"first": map[string]any{"rootPaths": []string{primary, extra}}, "last": map[string]any{"rootPaths": []string{old, home, filepath.VolumeName(home) + string(filepath.Separator), "relative"}}},
			"project-order":                  []string{"last", "first", "last"},
			"other":                          "private text",
			"electron-saved-workspace-roots": paths,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(indexPath(), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	main := profile{Project: primary, Extra: []string{extra}, Socket: "stdio", Managed: true}
	s := main.settings()
	if s.Energy != "off" || s.Sync {
		t.Fatal("opt-in expected")
	}
	s.Energy = "bad"
	if _, err := s.prepare(main); err == nil {
		t.Fatal("accepted unknown policy")
	}
	s.Energy = "ac"
	s.Sync = true
	if _, err := s.prepare(main); err == nil {
		t.Fatal("missing index must not start automatic sharing")
	}
	index(old, primary, filepath.Join(home, "absent"))
	all, err := (profile{}).suggestions()
	if err != nil || !slices.Equal(all, []string{old, primary, extra}) {
		t.Fatal(all, err)
	}
	p, err := s.prepare(main)
	if err != nil || p.Energy != "ac" || !p.Sync {
		t.Fatal(p, err)
	}
	if raw, _ := json.Marshal(p); strings.Contains(string(raw), "already present") || strings.Contains(string(raw), "private text") {
		t.Fatal("stored unselected project metadata")
	}
	if filepath.Separator == '\\' {
		// Explicit chooser accepts both Windows forms, ignores UNC and drive
		// roots and never silently adds these alternate paths to auto-sync.
		index(`\\?\`+newer, newer+`\`, `\\?\UNC\server\share`, `\\?\C:\`, `\\?\`+newer+".")
		if got, err := (profile{}).suggestions(); err != nil || !slices.Equal(got, []string{old, primary, extra, newer}) {
			t.Fatal("Windows project chooser", got, err)
		}
		if got, err := p.suggestions(); err != nil || len(got) != 0 {
			t.Fatal("expanded automatic access", got, err)
		}
		index(old, primary, filepath.Join(home, "absent"))
	}
	base := folder("config")
	// Windows needs the same private ACL as the real installer.
	base = filepath.Join(base, "Resident")
	if err := storeProfile(base, p); err != nil {
		t.Fatal(err)
	}
	p, err = loadProfile(base)
	if err != nil {
		t.Fatal(err)
	}
	a := &bridge.App{Space: &codex.Workspace{Root: primary}, Tools: &workspace.Tools{Root: primary}, Preview: &preview.Hub{}, Push: &link.Notifier{}}
	addResidentFolders(a, p.Extra)
	defer a.SetOwnerFolders(nil)
	r := Ready{}
	check := func(n int, issue bool) {
		t.Helper()
		p.syncFolders(a, &r)
		if r.SyncIssue != issue || len(r.Synced) != n {
			t.Fatal("unexpected discovery", r)
		}
		for role, count := range map[string]int{"owner": n + 2, "operator": 0, "reader": 0} {
			got, err := a.Process(t.Context(), link.Device{Role: role, ID: role}, "catalog", json.RawMessage("{}"))
			if count == 0 {
				if err == nil {
					t.Fatal("non-owner accessed live catalog", role)
				}
				continue
			}
			if err != nil || len(got.([]bridge.Project)) != count {
				t.Fatal(role, got, err)
			}
		}
	}
	check(0, false)
	absent := folder("absent")
	index(absent, newer, newer, old)
	check(1, false)
	if r.Synced[0] != newer || p.hasRoot(newer) {
		t.Fatal("unexpected automatic Antigravity eligibility")
	}
	if p.syncFolders(a, &r) {
		t.Fatal("unchanged index published twice")
	}
	if err := os.WriteFile(indexPath(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	check(0, true)
	index(newer)
	check(1, false)
	index(old)
	check(0, false)
	s.Folders = []string{primary}
	p, err = s.prepare(p)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := p.suggestions()
	if err != nil || len(paths) != 0 {
		t.Fatal("removed manual folder returned", paths, err)
	}
	s.Sync = false
	if off, err := s.prepare(p); err != nil || off.Sync || off.Excluded != nil || off.Index != "" {
		t.Fatal("sync did not clear", err)
	}
	t.Setenv("CODEX_HOME", extra)
	if _, err := p.suggestions(); err == nil {
		t.Fatal("changed Codex home")
	}
}

func TestDesktopChooserDoesNotTruncateAtShareLimit(t *testing.T) {
	home := codex.Root(t.TempDir())
	t.Setenv("CODEX_HOME", home)
	paths := make([]string, 257)
	for i := range paths {
		paths[i] = filepath.Join(home, fmt.Sprintf("project-%03d", i))
		if err := os.Mkdir(paths[i], 0700); err != nil {
			t.Fatal(err)
		}
	}
	data, err := json.Marshal(projectIndex{Legacy: paths})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(indexPath(), data, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := (profile{}).suggestions(); err != nil || !slices.Equal(got, paths) {
		t.Fatal("manual choices", len(got), err)
	}
	sync := profile{Project: paths[0], Sync: true, Index: indexPath(), Excluded: []string{}}
	if got, err := sync.suggestions(); err != nil || !slices.Equal(got, paths[1:256]) {
		t.Fatal("auto shares", len(got), err)
	}
}

func TestDesktopCodexSQLiteIndexes(t *testing.T) {
	home := codex.Root(t.TempDir())
	t.Setenv("CODEX_HOME", home)
	open := func(name string) *sql.DB {
		db, err := sql.Open("sqlite", indexFile(name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	exec := func(db *sql.DB, stmt string, args ...any) {
		if _, e := db.Exec(stmt, args...); e != nil {
			t.Fatal(e)
		}
	}
	if ids := projectlessIDs(); len(ids) != 0 {
		t.Fatal(ids)
	}
	const id = "01234567-89ab-cdef-0123-456789abcdef"
	state := open(".codex-global-state.sqlite")
	exec(state, "CREATE TABLE settings (scope TEXT,key TEXT,value TEXT,PRIMARY KEY(scope,key))")
	exec(state, "INSERT INTO settings VALUES ('other','projectless-thread-ids','[]'),('global','projectless-thread-ids',?)", fmt.Sprintf(`["%s","%s"]`, id, id))
	if ids := projectlessIDs(); !slices.Equal(ids, []string{id}) {
		t.Fatal(ids)
	}
	exec(state, `UPDATE settings SET value='["../outside"]'`)
	if ids := projectlessIDs(); len(ids) != 0 {
		t.Fatal("invalid ID accepted")
	}
	exec(state, `DELETE FROM settings`)
	if ids := projectlessIDs(); len(ids) != 0 {
		t.Fatal("deleted scope retained")
	}
	db := open("state_5.sqlite")
	exec(db, `CREATE TABLE projects(id TEXT PRIMARY KEY,position INTEGER); CREATE TABLE project_roots(project_id TEXT,position INTEGER,path TEXT);INSERT INTO projects VALUES('p',0)`)
	paths := []string{codex.Root(t.TempDir()), codex.Root(t.TempDir())}
	exec(db, "INSERT INTO project_roots VALUES('p',0,?)", paths[0])
	if got, e := (profile{}).suggestions(); e != nil || !slices.Equal(got, paths[:1]) {
		t.Fatal("sqlite discovery", got, e)
	}
	p := profile{Project: home, Managed: true}
	if e := p.enableSync(profile{}); e != nil {
		t.Fatal(e)
	}
	exec(db, "INSERT INTO project_roots VALUES('p',1,?)", paths[1])
	if got, e := p.suggestions(); e != nil || !slices.Equal(got, paths[1:]) {
		t.Fatal("sync baseline", got, e)
	}
	exec(db, "DROP TABLE project_roots")
	if got, e := p.suggestions(); e == nil || len(got) > 0 {
		t.Fatal("accepted incomplete schema")
	}
}

func TestDesktopGlobalSQLiteMigration(t *testing.T) {
	home := codex.Root(t.TempDir())
	t.Setenv("CODEX_HOME", home)
	roots := make([]string, 8)
	for i := range roots {
		roots[i] = filepath.Join(home, fmt.Sprintf("project-%d", i))
		if err := os.Mkdir(roots[i], 0700); err != nil {
			t.Fatal(err)
		}
	}
	encode := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if err := os.WriteFile(indexPath(), []byte(encode(projectIndex{Legacy: roots[:2]})), 0600); err != nil {
		t.Fatal(err)
	}
	p := profile{Managed: true, Socket: "stdio", Project: roots[0], Extra: []string{roots[3]}}
	if err := p.enableSync(profile{}); err != nil {
		t.Fatal(err)
	}
	if got, err := (profile{}).suggestions(); err != nil || !slices.Equal(got, roots[:2]) {
		t.Fatal(got, err)
	}
	p.SyncSince = 0 // v0.10 profile without an opt-in timestamp
	p.Excluded = append(p.Excluded, pathKey(roots[4]))
	base := filepath.Join(home, "private")
	if err := storeProfile(base, p); err != nil {
		t.Fatal(err)
	}
	p, err := loadProfile(base)
	if err != nil || p.SyncSince <= 0 {
		t.Fatal("legacy timestamp", err)
	}
	file := indexFile(".codex-global-state.sqlite")
	db, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(query string, args ...any) {
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("PRAGMA journal_mode=WAL")
	exec("CREATE TABLE settings(scope TEXT,key TEXT,value TEXT,PRIMARY KEY(scope,key)) WITHOUT ROWID")
	exec("INSERT INTO settings VALUES ('other','local-projects','invalid'),('global','unrelated','invalid')")
	local := map[string]any{}
	for i, root := range roots[:7] {
		created := p.SyncSince + 1
		if i == 2 {
			created = p.SyncSince - 1
		}
		local[fmt.Sprint(i)] = map[string]any{"rootPaths": []string{root}, "createdAt": created}
	}
	exec("INSERT INTO settings VALUES ('global','local-projects',?),('global','project-order',?)", encode(local), encode([]string{"6", "5", "5", "unknown"}))
	if got, err := (profile{}).suggestions(); err != nil || len(got) != 7 || !slices.Equal(got[:2], []string{roots[6], roots[5]}) {
		t.Fatal("7 choices", got, err)
	}
	if got, e := p.discoverFolders(); e != nil || !slices.Equal(got, []string{roots[6], roots[5]}) || p.Index != file || !slices.Contains(p.Excluded, pathKey(roots[4])) || !slices.Equal(p.Extra, []string{roots[3]}) {
		t.Fatal("migration", got, e)
	}
	local["7"] = map[string]any{"rootPaths": []string{roots[7]}}
	delete(local, "6")
	exec("UPDATE settings SET value=? WHERE scope='global' AND key='local-projects'", encode(local))
	if got, e := p.discoverFolders(); e != nil || !slices.Equal(got, []string{roots[5], roots[7]}) {
		t.Fatal("live update", got, e)
	}
	exec("UPDATE settings SET value='{}' WHERE scope='global' AND key='local-projects'")
	if got, e := p.discoverFolders(); e != nil || len(got) != 0 {
		t.Fatal("empty index", got, e)
	}
	exec("UPDATE settings SET value='invalid' WHERE scope='global' AND key='local-projects'")
	if _, e := p.discoverFolders(); e == nil {
		t.Fatal("malformed index used old JSON")
	}
	exec("DELETE FROM settings")
	if _, e := p.discoverFolders(); e == nil {
		t.Fatal("automatic downgrade")
	}
}
