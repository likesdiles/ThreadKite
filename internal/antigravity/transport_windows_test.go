package antigravity

import (
	"os"
	"testing"
	"threadline/internal/wintest"
)

func TestDesktopWindowsPaths(t *testing.T) {
	for _, s := range []string{"C:/项目/工作", "/c:/项目/工作", "C:\\项目\\工作"} {
		if workspacePath(s) != "C:\\项目\\工作" {
			t.Fatal("drive", s)
		}
	}
	for _, s := range []string{"//server/share", "relative", "//?/C:/temp", "C:/x:y"} {
		if workspacePath(s) != "" {
			t.Fatal("foreign path", s)
		}
	}
	if hookCommand("C:\\Program Files\\ThreadKite.exe") != "@\"C:\\Program Files\\ThreadKite.exe\" -antigravity-hook" {
		t.Fatal("quoted hook")
	}
	if hookCommand("C:\\%USERPROFILE%\\app.exe") != "" || hookCommand("C:\\!name!\\app.exe") != "" {
		t.Fatal("shell expansion")
	}
}

func TestMain(m *testing.M) { os.Exit(wintest.Run(m)) }
