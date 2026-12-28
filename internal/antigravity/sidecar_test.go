//go:build !windows

package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testThread = "aaaaaaaa-1234-4321-9876-abcdef123456"
const testDevice = "0123456789abcdef0123456789abcdef"
const transcript = `{"step_index":0,"type":"USER_INPUT","source":"USER_EXPLICIT","status":"DONE","content":"<USER_REQUEST>hello</USER_REQUEST>private"}
{"step_index":1,"type":"SYSTEM_MESSAGE","source":"SYSTEM","status":"DONE","content":"private"}
{"step_index":2,"type":"GENERIC","source":"MODEL","status":"DONE","content":"private"}
{"step_index":3,"type":"PLANNER_RESPONSE","source":"MODEL","status":"DONE","content":"world","model":"gemini"}
`

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if e := os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
}

func fixture(t *testing.T) (Local, Request, string) {
	t.Helper()
	return fixtureIn(t, t.TempDir())
}

func fixtureIn(t *testing.T, dir string) (Local, Request, string) {
	t.Helper()
	home, e := filepath.EvalSymlinks(dir)
	if e != nil {
		t.Fatal(e)
	}
	l := Local{home}
	if err := l.Setup("/opt/Thread Kite/threadline"); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, "project 1")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	q := Request{Root: root, Device: testDevice, Thread: testThread}
	b, _ := json.Marshal([]Grant{{Device: q.Device, Root: q.Root, Thread: q.Thread, Name: "test", Send: true}})
	write(t, filepath.Join(l.dir(), "grants.json"), b)
	path := filepath.Join(home, ".gemini/antigravity/brain", q.Thread, ".system_generated/logs/transcript.jsonl")
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		t.Fatal(e)
	}
	write(t, path, []byte(transcript))
	return l, q, path
}

func currentStamp(t *testing.T, l Local, q Request) string {
	t.Helper()
	snap, err := l.snapshot(q.Thread)
	if err != nil || len(snap.Stamp) != 32 {
		t.Fatalf("invalid stamp: %v", err)
	}
	return snap.Stamp
}

func metadata(q Request) []byte {
	uri := (&url.URL{Scheme: "file", Path: q.Root}).String()
	return []byte(`{"response":{"conversationMetadata":{"metadata":{"rootConversationId":"` + q.Thread + `","workspaces":[{"workspaceFolderAbsoluteUri":"` + uri + `"}]}}}}`)
}

func TestConsentAndBoundaries(t *testing.T) {
	l, q, _ := fixture(t)
	if l.Setup("/other") == nil {
		t.Fatal("replaced sidecar")
	}
	calls := 0
	s := server{local: l, run: func(_ context.Context, args ...string) ([]byte, error) {
		calls++
		return metadata(q), nil
	}}
	q.Stamp = currentStamp(t, l, q)
	for _, field := range []string{"other", "path", "id", "flag", "model", "zero"} {
		bad := q
		switch field {
		case "other":
			bad.Device = strings.Repeat("a", 32)
		case "path":
			bad.Root = l.Home
		case "id":
			bad.Thread = "../bad"
		case "flag":
			bad.Send = true
			bad.Revision = 4
			bad.Text = "--model=pro"
		case "model":
			bad.Send = true
			bad.Revision = 4
			bad.Text = "test"
			bad.Model = "--title=foo"
		case "zero":
			bad.Send = true
			bad.Text = "test"
		}
		if s.handle(t.Context(), bad) != (response{}) || calls != 0 {
			t.Fatal(field)
		}
	}
	out := s.handle(t.Context(), q).Snapshot
	if out == nil || out.Writable || out.State != "reply" || out.Revision != 4 || len(out.Items) != 3 {
		t.Fatalf("%+v", out)
	}
	data, _ := json.Marshal(out)
	if bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte(l.Home)) {
		t.Fatal("leaked metadata")
	}
	s.run = func(context.Context, ...string) ([]byte, error) {
		bad := q
		bad.Root = l.Home
		return metadata(bad), nil
	}
	if s.handle(t.Context(), q).Snapshot != nil {
		t.Fatal("wrong workspace")
	}
	path := filepath.Join(l.dir(), "grants.json")
	if e := os.Chmod(path, 0644); e != nil {
		t.Fatal(e)
	}
	if len(l.Grants()) != 0 {
		t.Fatal("public grants file")
	}
}

func TestConcurrentSendAndLostAck(t *testing.T) {
	l, q, _ := fixture(t)
	q.Send = true
	q.Text = "quoted & text"
	q.Model = "flash"
	q.Revision = 4
	q.Stamp = currentStamp(t, l, q)
	var count atomic.Int32
	s := server{local: l, writable: true, run: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "get-conversation-metadata" {
			return metadata(q), nil
		}
		if !slices.Equal(args, []string{"send-message", "--as-user", "--model=flash", testThread, q.Text}) {
			t.Error("wrong arguments")
		}
		count.Add(1)
		return nil, context.DeadlineExceeded
	}}
	stale := q
	stale.Revision--
	if s.handle(t.Context(), stale).Accepted || count.Load() != 0 {
		t.Fatal("stale revision")
	}
	grants := l.Grants()
	second := grants[0]
	second.Device = strings.Repeat("b", 32)
	l.save(filepath.Join(l.dir(), "grants.json"), append(grants, second))
	var wg sync.WaitGroup
	for i := range 6 {
		req := q
		if i%2 == 1 {
			req.Device = second.Device
		}
		wg.Go(func() {
			if s.handle(t.Context(), req).Accepted {
				t.Error("missing ack")
			}
		})
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal(count.Load())
	}
	read := Request{Thread: q.Thread, Root: q.Root, Device: second.Device}
	if snap := s.handle(t.Context(), read).Snapshot; snap == nil || snap.State != "check" {
		t.Fatal("another device could not see the unconfirmed send")
	}
}

func TestRevokeWhileFetchingMetadata(t *testing.T) {
	l, q, _ := fixture(t)
	s := server{local: l, run: func(context.Context, ...string) ([]byte, error) {
		write(t, filepath.Join(l.dir(), "grants.json"), []byte("[]"))
		return metadata(q), nil
	}}
	if s.handle(t.Context(), q).Snapshot != nil {
		t.Fatal("revoked mid-request")
	}
}

func TestHooksAndCanceledTool(t *testing.T) {
	l, q, path := fixture(t)
	hook := func(event, root string) {
		data, _ := json.Marshal(map[string]any{"hookEventName": event, "conversationId": q.Thread, "workspacePaths": []string{root}, "stepIdx": 4, "lastUserInput": "private"})
		l.Hook(bytes.NewReader(data))
	}
	hook("PreToolUse", l.Home)
	if _, err := os.Stat(l.eventPath(q.Thread)); !os.IsNotExist(err) {
		t.Fatal("wrong workspace")
	}
	hook("PreToolUse", q.Root)
	b, _ := os.ReadFile(l.eventPath(q.Thread))
	if bytes.Contains(b, []byte("private")) {
		t.Fatal("leaked prompt")
	}
	if snap, e := l.snapshot(q.Thread); e != nil || snap.State != "tool" {
		t.Fatalf("missing tool: %+v %v", snap, e)
	}
	write(t, path, []byte(transcript+`{"step_index":4,"type":"GENERIC","source":"MODEL","status":"CANCELED","content":"private"}`))
	newer := l.latest(q.Thread).At.Add(time.Second)
	if err := os.Chtimes(path, newer, newer); err != nil {
		t.Fatal(err)
	}
	if snap, e := l.snapshot(q.Thread); e != nil || snap.State != "canceled" {
		t.Fatal("missed cancellation")
	}
	write(t, path, []byte(transcript+"{"))
	if _, e := l.snapshot(q.Thread); e == nil {
		t.Fatal("partially written JSON")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(l.dir(), "grants.json"), path); err != nil {
		t.Fatal(err)
	}
	if _, e := l.snapshot(q.Thread); e == nil {
		t.Fatal("opened symlink")
	}
}

func TestIdentificationDoesNotGrantAccess(t *testing.T) {
	l, q, _ := fixture(t)
	path := filepath.Join(l.dir(), "grants.json")
	write(t, path, []byte("[]"))
	identifyWith := func(input string) {
		b, _ := json.Marshal(map[string]any{"conversationId": q.Thread, "workspacePaths": []string{q.Root}, "hookEventName": "PreInvocation", "lastUserInput": input})
		l.Hook(bytes.NewReader(b))
	}
	identifyWith("not " + identify)
	selected := filepath.Join(l.dir(), "selected.json")
	if _, err := os.Stat(selected); !os.IsNotExist(err) {
		t.Fatal("unrequested discovery")
	}
	identifyWith(identify)
	b, err := os.ReadFile(selected)
	if err != nil || !bytes.Contains(b, []byte(q.Thread)) || len(l.Grants()) > 0 {
		t.Fatal("unexpected grants or missing identifier")
	}
}
