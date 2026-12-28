package main

import (
	"encoding/json"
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
