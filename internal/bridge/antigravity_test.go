//go:build !windows

package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"threadline/internal/antigravity"
	"threadline/internal/codex"
	"threadline/internal/link"
)

func TestDesktopAuthorizationIsAdditionalToProjectScope(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	local := antigravity.Local{Home: home}
	if err := local.Setup("/tmp/test"); err != nil {
		t.Fatal(err)
	}
	owner := link.Device{ID: strings.Repeat("1", 32), Role: "owner"}
	grant := antigravity.Grant{Device: owner.ID, Thread: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", Root: home, Name: "sample"}
	b, _ := json.Marshal([]antigravity.Grant{grant})
	if err := os.WriteFile(filepath.Join(home, ".threadkite-ag/grants.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	space := &codex.Workspace{Root: home}
	a := App{Space: space, Gravity: local, Projects: []Project{{ID: "a", Space: space}}}
	if !a.allowsDesktop(owner, grant.Reference()) {
		t.Fatal("missing owner session")
	}
	for _, d := range []link.Device{{ID: owner.ID, Role: "reader"}, {ID: owner.ID, Role: "operator"}, {ID: strings.Repeat("2", 32), Role: "owner"}} {
		if a.allowsDesktop(d, grant.Reference()) {
			t.Fatal("leaked session")
		}
	}
	for _, w := range []*codex.Workspace{{Root: home, Lab: true}, {Root: home, Only: "single"}, {Root: t.TempDir()}} {
		if len(a.desktopThreads(owner, []Project{{Space: w}})) != 0 {
			t.Fatal("leaked across scopes")
		}
	}
	space.Only = "single"
	if a.allowsDesktop(owner, grant.Reference()) {
		t.Fatal("single-thread scope")
	}
}

func TestAutomaticDesktopFollowsOwnerCatalog(t *testing.T) {
	home := codex.Root(t.TempDir())
	exe := filepath.Join(home, "threadline")
	other := filepath.Join(home, "extra")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	local := antigravity.Local{Home: home}
	owner := link.Device{Role: "owner", ID: strings.Repeat("1", 32)}
	otherOwner := link.Device{Role: "owner", ID: strings.Repeat("2", 32)}
	if _, err := local.Configure(exe, antigravity.AllProjects, owner.ID, "all"); err != nil {
		t.Fatal(err)
	}
	w := &codex.Workspace{Root: home, Control: true}
	a := &App{Gravity: local, Space: w, SyncProjects: true, Projects: []Project{{ID: "home", Space: w}}}
	var state desktopSync
	check := func(d link.Device, count int) {
		t.Helper()
		state.sync(local, exe, local.Policies(), []link.Device{d, otherOwner}, a.desktopRoots())
		if got := len(local.Accesses()); got != count {
			t.Fatalf("expected %d grants, got %d", count, got)
		}
		if got := len(a.desktopThreads(owner, a.catalog(true))); got != count || len(a.desktopThreads(otherOwner, a.catalog(true))) != 0 {
			t.Fatalf("unexpected device visibility %d", got)
		}
	}
	check(link.Device{Role: "operator", ID: owner.ID}, 0)
	check(owner, 1)
	a.withOwners = append(slices.Clone(a.Projects), Project{ID: "extra", OwnerOnly: true, Space: &codex.Workspace{Root: other, Control: true}})
	check(owner, 2)
	a.withOwners = nil
	if len(a.desktopThreads(owner, a.catalog(true))) != 1 {
		t.Fatal("removed folder visible before sync")
	}
	check(owner, 1)
	check(link.Device{Role: "reader", ID: owner.ID}, 0)
	w.Only = "single"
	check(owner, 0)
	w.Only = ""
	w.Lab = true
	check(owner, 0)
}

func TestDesktopQueueTurnBinding(t *testing.T) {
	l := desktopQueue{turn: "one", items: []desktopPrompt{{Text: "new"}}, deadline: time.Now().Add(time.Minute)}
	s := antigravity.Snapshot{Writable: true, State: "reply", Control: &antigravity.Control{Turn: "one"}}
	if l.ready(s) || l.paused {
		t.Fatal("intermediate reply")
	}
	s.Control = nil
	s.State = "done"
	s.CompletedTurn = "one"
	if !l.ready(s) {
		t.Fatal("did not release")
	}
	l.last = "first"
	l.revision = 3
	if l.ready(s) {
		t.Fatal("reused completion")
	}
	s.Revision = 6
	s.CompletedTurn = "two"
	s.Items = []antigravity.Item{{Role: "user", Text: "first", Step: 3}}
	if !l.ready(s) || l.turn != "two" {
		t.Fatal("lost next turn")
	}
	l.last = "other"
	s.CompletedTurn = "three"
	if l.ready(s) || !l.paused {
		t.Fatal("sent on unrelated turn")
	}
	for _, state := range []string{"failed", "stopped", "canceled"} {
		l.paused = false
		s.State = state
		if l.ready(s) || !l.paused {
			t.Fatal("continued on", state)
		}
	}
}
