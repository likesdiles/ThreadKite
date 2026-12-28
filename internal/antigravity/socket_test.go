//go:build !windows

package antigravity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSidecarSocketLifecycle(t *testing.T) {
	// Darwin's usual long temp path can exceed the Unix socket path limit.
	tmp, err := os.MkdirTemp("/tmp", "tk-ag-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	l, q, path := fixtureIn(t, tmp)
	agent := `#!/bin/sh
case "$1" in
--help) echo 'get-conversation-metadata send-message --as-user' ;;
get-conversation-metadata) echo '` + string(metadata(q)) + `' ;;
send-message)
  [ "$2" = "--as-user" ] && [ "$3" = "` + q.Thread + `" ] && [ "$4" = "hello" ] || exit 2
  echo '{"response":{"sendMessage":{"recipientId":"` + q.Thread + `","content":"hello"}}}' ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(l.Home, "agentapi"), []byte(agent), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", l.Home)
	ctx, cancel := context.WithCancel(t.Context())
	exit := make(chan error, 1)
	go func() { exit <- l.Sidecar(ctx) }()
	defer cancel()
	wait, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	for {
		if st, err := os.Lstat(l.socket()); err == nil && st.Mode()&os.ModeSocket != 0 && st.Mode().Perm() == 0600 {
			break
		}
		select {
		case err := <-exit:
			t.Fatalf("sidecar exited at start: %v", err)
		case <-wait.Done():
			t.Fatal("missing private socket")
		case <-time.After(10 * time.Millisecond):
		}
	}
	initial, err := l.Do(wait, q)
	if err != nil || !initial.Writable {
		t.Fatalf("initial read: %v", err)
	}
	write(t, path, []byte(strings.Replace(transcript, "world", "revised", 1)))
	send := q
	send.Text, send.Send, send.Revision, send.Stamp = "hello", true, initial.Revision, initial.Stamp
	_, err = l.Do(wait, send)
	var rejected interface{ RejectionReason() string }
	if !errors.As(err, &rejected) || rejected.RejectionReason() == "" {
		t.Fatal("stale refusal not propagated")
	}
	send.Stamp = currentStamp(t, l, q)
	if _, err = l.Do(wait, send); err != nil {
		t.Fatal(err)
	}
	if snap, err := l.Do(wait, q); err != nil || snap.State != "check" {
		t.Fatalf("missing pending state: %s %v", snap.State, err)
	}
	write(t, filepath.Join(l.dir(), "grants.json"), []byte("[]"))
	if _, err = l.Do(wait, q); err == nil {
		t.Fatal("read after grant revocation")
	}
	cancel()
	select {
	case err := <-exit:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("sidecar did not stop")
	}
	if _, err := os.Lstat(l.socket()); !os.IsNotExist(err) {
		t.Fatal("leftover socket")
	}
	write(t, filepath.Join(l.dir(), "grants.json"), []byte("[]"))
	if _, err := l.Configure(testExe, q.Root, q.Device, "create"); err != nil {
		t.Fatal(err)
	}
	start := Request{Device: q.Device, Root: q.Root, Start: true, Send: true, Text: "hello"}
	if _, err := l.Do(t.Context(), start); !errors.As(err, &rejected) {
		t.Fatal("an offline sidecar cannot have submitted a new request")
	}
}
