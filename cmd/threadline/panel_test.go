package main

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"threadline/internal/antigravity"
	"threadline/internal/bridge"
	"threadline/internal/codex"
	"threadline/internal/link"
	"threadline/internal/workspace"
)

func TestDesktopProfile(t *testing.T) {
	root := codex.Root(t.TempDir())
	extra := codex.Root(t.TempDir())
	base := filepath.Join(root, "Resident")
	legacy := profile{Project: root, Socket: "stdio", Ports: "5173", Host: "desk.example.org", Preview: "view.example.org", Key: strings.Repeat("a", 64)}
	if err := storeProfile(base, legacy); err != nil {
		t.Fatal(err)
	}
	after, err := loadProfile(base)
	if err != nil || !reflect.DeepEqual(legacy, after) {
		t.Fatal("legacy load", err)
	}
	ui := after.settings()
	raw, _ := json.Marshal(ui)
	if strings.Contains(string(raw), legacy.Key) {
		t.Fatal("leaked relay key")
	}
	ui.Folders = append(ui.Folders, extra)
	current, err := ui.prepare(after)
	if err != nil || current.Key != after.Key || current.Host != after.Host || !current.Managed || current.Project != root {
		t.Fatal("migration failed", err)
	}
	t.Setenv("THREADLINE_RELAY_KEY", "")
	before, _ := legacy.launchArgs(base, "start")
	now, _ := current.launchArgs(base, "managed")
	if !reflect.DeepEqual(before, now) {
		t.Fatal("changed pairing scope")
	}
	current.Paused = true
	if _, err = current.launchArgs(base, "managed"); err == nil {
		t.Fatal("started while paused")
	}
	if err = storeProfile(base, current); err != nil {
		t.Fatal(err)
	}
	next, err := loadProfile(base)
	if err != nil || !reflect.DeepEqual(current, next) {
		t.Fatal("roundtrip", err)
	}
	ui.Network = "lan"
	local, e := ui.prepare(current)
	if e != nil || local.Host != "" || local.Key != "" || local.Preview != "" {
		t.Fatal("kept relay key in LAN mode")
	}
	ui.Folders = []string{root, root}
	if _, e := ui.prepare(current); e == nil {
		t.Fatal("duplicate folder")
	}
	ui.Folders = []string{root}
	ui.Ports = "80"
	if _, e := ui.prepare(current); e == nil {
		t.Fatal("privileged port")
	}
	if e = os.WriteFile(filepath.Join(base, "profile.json"), []byte("invalid"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := loadProfile(base); e == nil {
		t.Fatal("malformed profile")
	}
}
func TestDesktopPermissionBoundary(t *testing.T) {
	root := codex.Root(t.TempDir())
	extra := codex.Root(t.TempDir())
	owner := link.Device{Role: "owner", ID: "owner"}
	operator := link.Device{Role: "operator", ID: "other"}
	list := []link.Device{owner, operator}
	p := profile{Project: root, Extra: []string{extra}}
	if opts := ownerChoices(list); len(opts) != 1 || opts[0].ID != "owner" {
		t.Fatal("wrong device picker")
	}
	if !canGrant(p, list, "owner", antigravity.AllProjects, "all", nil) || canGrant(p, list, "other", antigravity.AllProjects, "all", nil) {
		t.Fatal("automatic scope requires owner")
	}
	if !canGrant(p, list, "owner", extra, "review", nil) || canGrant(p, list, "other", extra, "review", nil) || canGrant(p, list, "owner", root+"2", "send", nil) || canGrant(p, list, "owner", root, "bad", nil) {
		t.Fatal("scope")
	}
	if !canGrant(profile{}, nil, "owner", extra, "off", []antigravity.Access{{Device: "owner", Root: extra}}) {
		t.Fatal("lost stale-rule revocation")
	}
	a := &bridge.App{Space: &codex.Workspace{Root: root}, Tools: &workspace.Tools{Root: root}, Push: &link.Notifier{}}
	addResidentFolders(a, p.Extra)
	defer a.SetOwnerFolders(nil)
	catalog, err := a.Process(t.Context(), owner, "catalog", json.RawMessage("{}"))
	if err != nil {
		t.Fatal(err)
	}
	rows := catalog.([]bridge.Project)
	if len(rows) != 2 || !rows[1].OwnerOnly || rows[1].Space.Root != extra {
		t.Fatal("missing owner project")
	}
	if _, e := a.Process(t.Context(), operator, "files", json.RawMessage("{\"projectId\":\""+rows[1].ID+"\"}")); e == nil {
		t.Fatal("operator entered owner project")
	}
}

func TestDesktopSharedAndTerminal(t *testing.T) {
	p := profile{Project: codex.Root(t.TempDir()), Socket: "stdio", Managed: true}
	first := p.settings()
	if first.Terminal || first.Shared {
		t.Fatal("unexpected opt in")
	}
	for _, shared := range []bool{false, true} {
		for _, term := range []bool{false, true} {
			settings := first
			settings.Shared, settings.Terminal = shared, term
			next, err := settings.prepare(p)
			if err != nil || next.Terminal != term || (next.Socket == "auto") != shared {
				t.Fatal(next, err)
			}
			if !reflect.DeepEqual(next.settings(), settings) {
				t.Fatal("settings mismatch")
			}
			args, err := next.launchArgs(t.TempDir(), "managed")
			if err != nil || strings.Contains(strings.Join(args, " "), "-terminal") != term || strings.Contains(strings.Join(args, " "), "-socket auto") != shared {
				t.Fatal("launch permission mismatch", err)
			}
		}
	}
	p.Managed = false
	p.Terminal = true
	if p.valid() {
		t.Fatal("legacy terminal elevation")
	}
}

func TestDesktopPrivilegeChangesRotateScope(t *testing.T) {
	p := profile{Project: codex.Root(t.TempDir()), Socket: "stdio", Managed: true}
	seen := map[string]bool{"": true}
	for _, change := range []string{"terminal", "terminal", "shared", "terminal", "shared", "terminal"} {
		s := p.settings()
		if change == "terminal" {
			s.Terminal = !s.Terminal
		} else {
			s.Shared = !s.Shared
		}
		next, e := s.prepare(p)
		if e != nil || !keyRE.MatchString(next.PairingEpoch) || seen[next.PairingEpoch] {
			t.Fatal("reused old permissions", e)
		}
		seen[next.PairingEpoch] = true
		s.Energy = "ac"
		p, e = s.prepare(next)
		if e != nil || p.PairingEpoch != next.PairingEpoch {
			t.Fatal("unrelated save changed permissions", e)
		}
		raw, _ := json.Marshal(p.settings())
		if strings.Contains(string(raw), p.PairingEpoch) {
			t.Fatal("scope exposed")
		}
	}
}

func TestRevokePairedDeviceScope(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.sqlite")
	a, err := link.Open(path, "a")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := link.Open(path, "b")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	invite := func(db *link.Store, paired bool) string {
		t.Helper()
		token, err := db.Invite("Owner", "owner")
		if err != nil {
			t.Fatal(err)
		}
		id, _, _ := strings.Cut(token, ".")
		if paired {
			if _, err = raw.Exec("UPDATE devices SET invite=0, name='Phone' WHERE id=?", id); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	target, other, foreign, unused := invite(a, true), invite(a, true), invite(b, true), invite(a, false)
	local := antigravity.Local{Home: t.TempDir()}
	for _, id := range []string{foreign, unused, ""} {
		if err := revokePairedDevice(a, local, "", id); err != link.Denied {
			t.Fatal("unexpected revoke", err)
		}
	}
	if err := revokePairedDevice(a, local, "", target); err != nil {
		t.Fatal(err)
	}
	rows, err := a.Devices()
	if err != nil || len(rows) != 1 || rows[0].ID != other || !b.Active(foreign) || a.Active(target) {
		t.Fatal("wrong scope", err)
	}
	if err := resetPairedDevices(a, local, ""); err != nil {
		t.Fatal(err)
	}
	if a.Active(other) || !b.Active(foreign) || a.Revoke(unused) != link.Denied {
		t.Fatal("reset must clear scoped devices and invitations only")
	}
}

func TestDesktopSiteSelectionAndContact(t *testing.T) {
	root := codex.Root(t.TempDir())
	p := profile{Project: root, Socket: "stdio", Managed: true}
	settings := p.settings()
	settings.Network = "file"
	settings.SiteHost = "friend.example.org"
	settings.Contact = " owner@example.org "
	selected := profile{Host: settings.SiteHost, Key: strings.Repeat("b", 64)}
	if _, e := settings.prepare(p); e == nil {
		t.Fatal("missing native site accepted")
	}
	next, e := settings.prepareWithSite(p, selected)
	if e != nil || next.Host != selected.Host || next.Key != selected.Key || next.Contact != "owner@example.org" {
		t.Fatal("site import", e)
	}
	saved := next.settings()
	raw, _ := json.Marshal(saved)
	if saved.Network != "saved" || saved.SiteHost != "" || strings.Contains(string(raw), selected.Key) {
		t.Fatal("leaked credentials")
	}
	settings.SiteHost = "changed.example.org"
	if _, e := settings.prepareWithSite(p, selected); e == nil {
		t.Fatal("wrong site confirmed")
	}
	saved.Contact = "invalid"
	if _, e := saved.prepare(next); e == nil {
		t.Fatal("invalid contact accepted")
	}
	saved.Contact = ""
	cleared, e := saved.prepare(next)
	if e != nil || cleared.Contact != "" || cleared.Key != next.Key || cleared.PairingEpoch != next.PairingEpoch {
		t.Fatal("contact change affected pairing")
	}
}
