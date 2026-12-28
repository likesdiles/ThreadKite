//go:build !windows

package antigravity

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSlowDispatchDoesNotBlockIndependentThread(t *testing.T) {
	l, q, path := fixture(t)
	other := q
	other.Thread = "bbbbbbbb-1234-4321-9876-abcdef123456"
	grants := append(l.Grants(), Grant{Device: other.Device, Root: other.Root, Thread: other.Thread, Name: "other", Send: true})
	b, _ := json.Marshal(grants)
	write(t, filepath.Join(l.dir(), "grants.json"), b)
	path = strings.Replace(path, q.Thread, other.Thread, 1)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	write(t, path, []byte(transcript))
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	s := server{local: l, writable: true, run: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "get-conversation-metadata" {
			if args[1] == other.Thread {
				return metadata(other), nil
			}
			return metadata(q), nil
		}
		close(started)
		<-release
		return nil, context.DeadlineExceeded
	}}
	q.Send = true
	q.Text = "test"
	q.Revision = 4
	q.Stamp = currentStamp(t, l, q)
	go func() { defer close(finished); s.handle(t.Context(), q) }()
	defer func() { close(release); <-finished }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("dispatch not reached")
	}
	result := make(chan response, 1)
	go func() { result <- s.handle(t.Context(), other) }()
	select {
	case r := <-result:
		if r.Snapshot == nil || r.Snapshot.State != "reply" {
			t.Fatal("independent conversation unavailable")
		}
	case <-time.After(750 * time.Millisecond):
		t.Fatal("a different conversation is blocked by send-message")
	}
}

func TestHookAfterTerminalStep(t *testing.T) {
	for _, status := range []string{"CANCELED", "FAILED", "ERROR"} {
		t.Run(status, func(t *testing.T) {
			l, q, path := fixture(t)
			write(t, path, []byte(transcript+`{"step_index":4,"type":"GENERIC","source":"MODEL","status":"`+status+`"}`))
			b, _ := json.Marshal(map[string]any{"hookEventName": "PreInvocation", "conversationId": q.Thread, "workspacePaths": []string{q.Root}})
			old := time.Now().Add(-time.Minute)
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
			l.Hook(strings.NewReader(string(b)))
			snap, e := l.snapshot(q.Thread)
			if e != nil || snap.State != "running" {
				t.Fatalf("new invocation still looks idle: %s %v", snap.State, e)
			}
			s := server{local: l, writable: true, run: func(_ context.Context, args ...string) ([]byte, error) {
				if args[0] != "get-conversation-metadata" {
					t.Fatal("sent during new invocation")
				}
				return metadata(q), nil
			}}
			q.Send, q.Text, q.Revision, q.Stamp = true, "test", snap.Revision, snap.Stamp
			if s.handle(t.Context(), q).Accepted {
				t.Fatal("busy thread accepted input")
			}
		})
	}
}

func TestEditAtSameStepRejectsStaleSend(t *testing.T) {
	l, q, path := fixture(t)
	dispatched := false
	s := server{local: l, writable: true, run: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "get-conversation-metadata" {
			return metadata(q), nil
		}
		dispatched = true
		return nil, context.DeadlineExceeded
	}}
	initial := s.handle(t.Context(), q).Snapshot
	if initial == nil {
		t.Fatal("read unavailable")
	}
	write(t, path, []byte(strings.Replace(transcript, "world", "revised", 1)))
	q.Send, q.Text, q.Revision = true, "reply", initial.Revision
	q.Stamp = initial.Stamp
	if !s.handle(t.Context(), q).Changed || dispatched {
		t.Fatal("sent against a revised reply")
	}
	q.Stamp = currentStamp(t, l, q)
	if s.handle(t.Context(), q).Changed || !dispatched {
		t.Fatal("fresh reply was blocked")
	}
}
