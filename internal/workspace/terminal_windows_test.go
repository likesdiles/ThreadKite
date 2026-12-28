package workspace

import (
	"strings"
	"testing"
	"time"
)

func TestDesktopConPTY(t *testing.T) {
	tools := &Tools{Root: t.TempDir()}
	if _, e := tools.Shell("owner", "start", ""); e == nil {
		t.Fatal("terminal not opt-in")
	}
	tools.Terminal = true
	defer tools.Close("")
	if _, e := tools.Shell("owner", "start", ""); e != nil {
		t.Fatal(e)
	}
	if _, e := tools.Shell("second", "read", ""); e == nil {
		t.Fatal("device isolation")
	}
	send := func(s string) {
		t.Helper()
		if _, e := tools.Shell("owner", "write", s); e != nil {
			t.Fatal(e)
		}
	}
	await := func(s string) {
		t.Helper()
		var last string
		for range 220 {
			out, e := tools.Shell("owner", "read", "")
			if e != nil {
				t.Fatalf("read while waiting for %q: %v, last screen %.800q", s, e, last)
			}
			last = out
			if strings.Contains(out, s) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		// Keep the VT stream on failure to distinguish cursor updates from
		// missing bytes. This session only runs the fixed commands below.
		tools.mu.Lock()
		sh := tools.shells["owner"]
		tools.mu.Unlock()
		sh.mu.Lock()
		raw := sh.buf
		sh.mu.Unlock()
		t.Fatalf("missing terminal output %q, raw screen %.2048q", s, raw)
	}
	// PowerShell configures the console and its input encoding at startup.
	// Wait for its first prompt before typing, just like a terminal user.
	await("PS ")
	send("Write-Output ('ready-' + (1+1))\n")
	await("ready-2")
	send("$tk=40; Write-Output ('中文-' + ($tk+2))\n")
	await("中文-42")
	send("Write-Output ('running-' + $tk); Start-Sleep -Seconds 45\n")
	await("running-40")
	send("\x03")
	time.Sleep(350 * time.Millisecond)
	send("Write-Output ('result-' + ($tk+3))\n")
	await("result-43")
	tools.Close("owner")
	if _, e := tools.Shell("owner", "read", ""); e == nil {
		t.Fatal("terminal survived close")
	}
}
