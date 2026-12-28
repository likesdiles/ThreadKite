//go:build !windows

package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
