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
	awaitAfter := func(marker, s string) {
		t.Helper()
		var last string
		for range 220 {
			out, e := tools.Shell("owner", "read", "")
			if e != nil {
				t.Fatalf("read while waiting for %q: %v, last screen %.800q", s, e, last)
			}
			last = out
			if _, tail, found := strings.Cut(out, marker); found && strings.Contains(tail, s) {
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
		t.Fatalf("missing terminal output %q after %q, raw screen %.2048q", s, marker, raw)
	}
	// PowerShell configures the console and its input encoding at startup.
	// Wait for its first prompt before typing, just like a terminal user.
	awaitAfter("", "PS ")
	send("Write-Output ('ready-' + (1+1))\n")
	awaitAfter("ready-2", "PS ")
	send("$tk=40; Write-Output ('中文-' + ($tk+2))\n")
	awaitAfter("中文-42", "PS ")
	send("Write-Output ('running-' + $tk); Start-Sleep -Seconds 45\n")
	awaitAfter("", "running-40")
	send("\x03")
	// PowerShell can discard input while handling Ctrl+C. Only a prompt
	// after the running marker confirms this interrupt has completed.
	awaitAfter("running-40", "PS ")
	send("Write-Output ('result-' + ($tk+3))\n")
	awaitAfter("", "result-43")
	tools.Close("owner")
	if _, e := tools.Shell("owner", "read", ""); e == nil {
		t.Fatal("terminal survived close")
	}
}
