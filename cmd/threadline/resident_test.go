package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"threadline/internal/codex"
)

func TestResidentImport(t *testing.T) {
	root := codex.Root(t.TempDir())
	name := filepath.Join(root, "site")
	good := "DESK_HOST=desk.example.org\nTHREADLINE_RELAY_KEY=" + strings.Repeat("b", 64) + "\nTHREADLINE_PREVIEW_DOMAIN=view.example.org\n"
	for _, suffix := range []string{"", "DESK_HOST=other.example.org", "THREADLINE_PREVIEW_DOMAIN=example.org", "THREADLINE_RELAY_KEY=bad"} {
		p := profile{Project: root, Socket: "stdio", Ports: "5173,8080"}
		if err := os.WriteFile(name, []byte(good+suffix), 0600); err != nil {
			t.Fatal(err)
		}
		if (p.importSite(name) == nil) != (suffix == "") {
			t.Fatal("site import")
		}
	}
	bad := profile{Project: root, Socket: "stdio", Ports: "22"}
	if bad.valid() {
		t.Fatal("privileged port")
	}
	bad.Ports = ""
	bad.Socket = "ws://outside"
	if bad.valid() {
		t.Fatal("unsupported transport")
	}
}
