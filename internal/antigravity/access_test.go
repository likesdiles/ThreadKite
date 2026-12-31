//go:build !windows

package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const discoveredID = "cccccccc-1111-2222-3333-444444444444"
const independentID = "dddddddd-1111-2222-3333-444444444444"
const testExe = "/opt/Thread Kite/threadline"

func TestProjectAccessLifecycle(t *testing.T) {
	l, q, _ := fixture(t)
	if _, err := l.Configure(testExe, q.Root, q.Device, "read"); err != nil {
		t.Fatal(err)
	}
	hook := func(root, id, parent string) {
		b, _ := json.Marshal(map[string]any{"conversationId": id, "rootConversationId": parent, "workspacePaths": []string{root}, "hookEventName": "SessionStart", "lastUserInput": "not for storage"})
		l.Hook(bytes.NewReader(b))
	}
	hook(q.Root, discoveredID, q.Thread)
	hook(l.Home, discoveredID, "")
	hook(q.Root, "../other", "")
	if len(l.Grants()) != 1 {
		t.Fatal("foreign grant")
	}
	hook(q.Root, discoveredID, "")
	query := Request{Device: q.Device, Root: q.Root, Thread: discoveredID}
	if g, ok := l.grant(query); !ok || g.Send || g.Independent() || strings.Contains(g.Name, "storage") {
		t.Fatal("wrong discovered access")
	}
	if _, err := l.Configure(testExe, q.Root, q.Device, "read"); err != nil || len(l.Grants()) != 2 {
		t.Fatal("repeat setup", err)
	}
	if !l.CanReadFiles(q.Device, q.Root, discoveredID) || l.CanReadFiles(strings.Repeat("a", 32), q.Root, discoveredID) || l.CanReadFiles(q.Device, l.Home, discoveredID) {
		t.Fatal("file preview escaped the device or project grant")
	}
	if l.CanAttach(q.Device, q.Root, discoveredID) {
		t.Fatal("read-only upload")
	}
	if _, err := l.Configure(testExe, q.Root, q.Device, "send"); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.grant(query); ok {
		t.Fatal("old index reused across permission change")
	}
	hook(q.Root, discoveredID, "")
	if !l.CanAttach(q.Device, q.Root, discoveredID) || l.CanAttach(strings.Repeat("a", 32), q.Root, discoveredID) {
		t.Fatal("bad device scope")
	}
	// Explicit per-conversation read-only selection takes precedence.
	write(t, filepath.Join(l.dir(), "grants.json"), []byte(`[{"device":"`+q.Device+`","root":"`+q.Root+`","thread":"`+discoveredID+`","name":"only","send":false}]`))
	if l.CanAttach(q.Device, q.Root, discoveredID) {
		t.Fatal("overrode read-only grant")
	}
	write(t, filepath.Join(l.dir(), "grants.json"), []byte("[]"))
	if _, err := l.Configure(testExe, q.Root, q.Device, "off"); err != nil {
		t.Fatal(err)
	}
	hook(q.Root, discoveredID, "")
	if len(l.Grants()) != 0 || l.CanReadFiles(q.Device, q.Root, discoveredID) {
		t.Fatal("revoked permission survived")
	}
	if _, err := l.Configure(testExe, q.Root, q.Device, "send"); err != nil || len(l.Grants()) != 0 {
		t.Fatal("old sessions resurrected")
	}
}

func TestPreserveExistingHooks(t *testing.T) {
	l, q, _ := fixture(t)
	dir := filepath.Join(q.Root, ".agents")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "hooks.json")
	prior := []byte(`{"keep":"unchanged"}`)
	write(t, path, prior)
	if _, err := l.Configure(testExe, q.Root, q.Device, "all"); err == nil || len(l.Accesses()) != 0 {
		t.Fatal("granted despite conflict")
	}
	if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, prior) {
		t.Fatal("overwrote user hook")
	}
	merged := hookConfig(testExe)
	merged["keep"] = "unchanged"
	data, _ := json.Marshal(merged)
	write(t, path, data)
	if _, err := l.Configure(testExe, q.Root, q.Device, "all"); err != nil {
		t.Fatal(err)
	}
	if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, data) {
		t.Fatal("changed merged hook")
	}
}

func TestNewConversationOwnership(t *testing.T) {
	l, q, path := fixture(t)
	newPath := strings.Replace(path, q.Thread, independentID, 1)
	if err := os.MkdirAll(filepath.Dir(newPath), 0700); err != nil {
		t.Fatal(err)
	}
	write(t, newPath, []byte(transcript))
	start := Request{Device: q.Device, Root: q.Root, Start: true, Send: true, Model: "pro", Text: "test"}
	called := 0
	meta := `{"response":{"conversationMetadata":{"metadata":{"rootConversationId":"` + independentID + `","workspaces":[],"workspaceUris":[]}}}}`
	srv := server{local: l, canStart: true, writable: true, run: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "get-conversation-metadata" {
			return []byte(meta), nil
		}
		called++
		if !slices.Equal(args, []string{"new-conversation", "--model=pro", "test"}) {
			t.Fatalf("bad start %v", args)
		}
		return []byte(`{"response":{"newConversation":{"conversationId":"` + independentID + `","prompt":"test"}}}`), nil
	}}
	if srv.handle(t.Context(), start).Created != "" || called != 0 {
		t.Fatal("existing grant allowed creation")
	}
	if _, err := l.Configure(testExe, q.Root, q.Device, "create"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(q.Root, ".agents")); !os.IsNotExist(err) {
		t.Fatal("independent setup modified workspace")
	}
	invalid := start
	invalid.Thread = testThread
	if srv.handle(t.Context(), invalid).Created != "" || called != 0 {
		t.Fatal("accepted supplied id")
	}
	if srv.handle(t.Context(), start).Created != independentID || called != 1 {
		t.Fatal("start failed")
	}
	read := Request{Device: q.Device, Root: q.Root, Thread: independentID}
	if v := srv.handle(t.Context(), read).Snapshot; v == nil || !v.Writable {
		t.Fatal("lost new conversation")
	}
	if l.CanAttach(q.Device, q.Root, independentID) || l.CanReadFiles(q.Device, q.Root, independentID) {
		t.Fatal("project files enabled for independent conversation")
	}
	other := read
	other.Device = strings.Repeat("a", 32)
	if srv.handle(t.Context(), other).Snapshot != nil {
		t.Fatal("exposed to another owner")
	}
	meta = string(metadata(read))
	if srv.handle(t.Context(), read).Snapshot != nil {
		t.Fatal("unexpected workspace allowed")
	}
	if _, err := l.Configure(testExe, q.Root, q.Device, "off"); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.grant(read); ok {
		t.Fatal("retained independent thread after revocation")
	}
}

func TestStartRefusalEndsAtDispatch(t *testing.T) {
	l, q, _ := fixture(t)
	if _, err := l.Configure(testExe, q.Root, q.Device, "create"); err != nil {
		t.Fatal(err)
	}
	start := Request{Device: q.Device, Root: q.Root, Start: true, Send: true, Text: "test"}
	called := 0
	s := server{local: l, writable: true, run: func(context.Context, ...string) ([]byte, error) {
		called++
		return nil, context.DeadlineExceeded
	}}
	refused := func() {
		t.Helper()
		if !s.handle(t.Context(), start).Refused || called != 0 {
			t.Fatal("expected refusal before dispatch")
		}
	}
	refused() // AgentAPI lacks new-conversation.
	s.canStart = true
	grants := filepath.Join(l.dir(), "grants.json")
	write(t, grants, []byte("{"))
	refused()
	write(t, grants, []byte("[]"))
	a, ok := l.access(start)
	if !ok {
		t.Fatal("no rule")
	}
	dir := l.records(a)
	if err := os.Rename(dir, dir+"-original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir+"-original", dir); err != nil {
		t.Fatal(err)
	}
	refused()
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir+"-original", dir); err != nil {
		t.Fatal(err)
	}
	if r := s.handle(t.Context(), start); r != (response{}) || called != 1 {
		t.Fatal("timeout after dispatch must stay unconfirmed")
	}
}

func TestAutomaticProjectLifecycle(t *testing.T) {
	l, q, _ := fixture(t)
	other := filepath.Join(l.Home, "added later")
	conflict := filepath.Join(l.Home, "custom")
	for _, path := range []string{other, filepath.Join(conflict, ".agents")} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	hooks := filepath.Join(conflict, ".agents", "hooks.json")
	write(t, hooks, []byte(`{"mine":true}`))
	configure := func(root, mode string) {
		t.Helper()
		if _, err := l.Configure(testExe, root, q.Device, mode); err != nil {
			t.Fatal(err)
		}
	}
	sync := func(roots ...string) Access {
		t.Helper()
		all, ok := l.policy(q.Device, AllProjects)
		if !ok {
			t.Fatal("missing policy")
		}
		if err := l.SyncProjects(testExe, all, roots); err != nil {
			t.Fatal(err)
		}
		return all
	}
	configure(AllProjects, "all")
	if _, ok := l.access(q); ok || len(l.Accesses()) != 0 {
		t.Fatal("policy alone authorized a path")
	}
	sync(q.Root)
	first, ok := l.access(q)
	if !ok || !first.CanStart() || first.reviews() {
		t.Fatal(first)
	}
	q.Thread = discoveredID
	b, _ := json.Marshal(map[string]any{"conversationId": q.Thread, "workspacePaths": []string{q.Root}, "hookEventName": "SessionStart"})
	l.Hook(bytes.NewReader(b))
	if !l.CanAttach(q.Device, q.Root, q.Thread) {
		t.Fatal("hook did not register")
	}
	configure(AllProjects, "all")
	sync(q.Root, other, conflict)
	if !l.CanAttach(q.Device, q.Root, q.Thread) {
		t.Fatal("unrelated project change reset existing sessions")
	}
	if _, ok := l.access(Request{Root: other, Device: q.Device}); !ok {
		t.Fatal("new root ignored")
	}
	if _, ok := l.access(Request{Root: other, Device: strings.Repeat("1", 32)}); ok {
		t.Fatal("leaked to second owner")
	}
	if s := l.Status(); len(s.Rules) != 1 || s.Rules[0].Projects != 2 || !slices.Equal(s.Rules[0].Skipped, []string{conflict}) || s.Rules[0].Sessions != 1 {
		t.Fatal(s)
	}
	if data, _ := os.ReadFile(hooks); string(data) != `{"mine":true}` {
		t.Fatal("custom hook modified")
	}
	sync(other)
	if _, ok := l.grant(q); ok {
		t.Fatal("removed root still readable")
	}
	sync(other, q.Root)
	if current, ok := l.access(q); !ok || current.Key == first.Key || l.CanAttach(q.Device, q.Root, q.Thread) {
		t.Fatal("stale key restored")
	}
	configure(q.Root, "read")
	l.Hook(bytes.NewReader(b))
	if g, ok := l.grant(q); !ok || g.Send {
		t.Fatal("automatic mode overrode read only")
	}
	configure(q.Root, "off")
	if _, ok := l.access(q); ok {
		t.Fatal("revocation inherited a broader rule")
	}
	sync(other, q.Root)
	if _, ok := l.access(q); ok {
		t.Fatal("revoked project reopened")
	}
	configure(q.Root, "follow")
	old := sync(q.Root, other)
	if _, ok := l.access(q); !ok {
		t.Fatal("follow did not re-enable project")
	}
	configure(AllProjects, "off")
	if len(l.Accesses()) != 0 || l.SyncProjects(testExe, old, []string{q.Root}) == nil {
		t.Fatal("stale sync restored revoked authority")
	}
	configure(AllProjects, "read")
	if _, ok := l.access(q); ok {
		t.Fatal("reused old generation")
	}
	sync(q.Root)
	if a, ok := l.access(q); !ok || a.Mode != "read" {
		t.Fatal("bad mode")
	}
}

func TestFolderWorkerScope(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "tk-w-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	l, q, _ := fixtureIn(t, tmp)
	if _, e := l.SetupWorkspace(testExe, q.Root); e == nil {
		t.Fatal("manual share allowed worker")
	}
	if _, e := l.Configure(testExe, q.Root, q.Device, "all"); e != nil {
		t.Fatal(e)
	}
	id, e := l.SetupWorkspace(testExe, q.Root)
	if e != nil || id != "threadkite-"+workspaceID(q.Root) {
		t.Fatal(id, e)
	}
	worker := workspaceID(q.Root)
	if l.workerRoot(worker, testExe) != q.Root || l.workerRoot(worker, "/other") != "" {
		t.Fatal("incorrect workspace config")
	}
	if l.WorkspaceOnline(q.Root) || l.CanAttach(q.Device, q.Root, WorkspaceUpload) {
		t.Fatal("worker not running")
	}
	ln, e := l.listenAt(worker)
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	if !l.WorkspaceOnline(q.Root) || l.WorkspaceOnline(l.Home) {
		t.Fatal("worker cross-talk")
	}
	if !l.CanAttach(q.Device, q.Root, WorkspaceUpload) || l.CanAttach(q.Device, l.Home, WorkspaceUpload) || l.CanAttach("", q.Root, WorkspaceUpload) {
		t.Fatal("workspace upload scope")
	}
	var calls int
	s := server{local: l, workspace: q.Root, writable: true, canStart: true, run: func(_ context.Context, args ...string) ([]byte, error) {
		calls++
		if args[0] == "get-conversation-metadata" {
			return metadata(Request{Thread: independentID, Root: q.Root}), nil
		}
		return []byte(`{"response":{"newConversation":{"conversationId":"` + independentID + `","prompt":"hello"}}}`), nil
	}}
	start := Request{Device: q.Device, Root: q.Root, Start: true, Send: true, Text: "hello"}
	if s.handle(t.Context(), start).Created != "" || calls != 0 {
		t.Fatal("independent request accepted")
	}
	start.Workspace = true
	if s.handle(t.Context(), start).Created != independentID || calls != 2 {
		t.Fatal("workspace request failed")
	}
	if !l.CanAttach(q.Device, q.Root, independentID) {
		t.Fatal("no attached folder")
	}
	start.Root = l.Home
	if s.handle(t.Context(), start).Created != "" || calls != 2 {
		t.Fatal("wrong workspace accepted")
	}
	write(t, l.workerFile(worker), []byte(`{"agent_permissions":{"workspace_uris":["file:///tmp"]}}`))
	if l.workerRoot(worker, testExe) != "" {
		t.Fatal("workspace substitution")
	}
}

func TestStandardControlIsolation(t *testing.T) {
	l, q, _ := fixture(t)
	write(t, filepath.Join(l.dir(), "grants.json"), []byte("[]"))
	if _, e := l.Configure(testExe, q.Root, q.Device, "all"); e != nil {
		t.Fatal(e)
	}
	a, _ := l.access(q)
	if l.remember(a, q.Thread, false) != nil {
		t.Fatal("registration")
	}
	g, ok := l.Controller(q)
	if !ok || g.reviewKey != "" {
		t.Fatal("unexpected reviewer")
	}
	var b reviewQueue
	n := 0
	f := hookFrame{Event: "PreInvocation", Thread: q.Thread, Root: q.Root, Invocation: &n, Owners: map[string]string{q.Device: a.Key}}
	b.hook(t.Context(), l, f)
	ticket := b.snapshot(g).Turn
	if !b.steer(g, ticket, "补充要求") || b.steer(g, ticket, "重复") || b.steer(g, randomTicket(), "wrong") {
		t.Fatal("invalid turn")
	}
	n++
	r := b.hook(t.Context(), l, f)
	if r.Decision != "steer" || r.Text != "补充要求" {
		t.Fatal("missing supplement")
	}
	n++
	if b.hook(t.Context(), l, f).Decision != "" {
		t.Fatal("duplicated")
	}
	f.Event = "Stop"
	f.Completed = true
	b.hook(t.Context(), l, f)
	if b.completion(g) != ticket || b.steer(g, ticket, "late") {
		t.Fatal("bad completion")
	}
	n = 0
	f.Event = "PreInvocation"
	b.hook(t.Context(), l, f)
	if b.completion(g) != "" || b.decide(g, "stop", ticket) {
		t.Fatal("stale turn")
	}
	if !b.decide(g, "stop", b.snapshot(g).Turn) {
		t.Fatal("stop refused")
	}
	f.Event = "PostInvocation"
	if b.hook(t.Context(), l, f).Decision != "terminate" {
		t.Fatal("missed stop")
	}
}

func TestUserHookOnlySharedApp(t *testing.T) {
	l, q, path := fixture(t)
	write(t, filepath.Join(l.dir(), "grants.json"), []byte("[]"))
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = l.Configure(testExe, AllProjects, q.Device, "all"); e != nil {
		t.Fatal(e)
	}
	policy, _ := l.policy(q.Device, AllProjects)
	if e = l.SyncProjects(testExe, policy, []string{q.Root}); e != nil {
		t.Fatal(e)
	}
	if e = l.InstallUserHook(exe); e != nil {
		t.Fatal(e)
	}
	if l.InstallUserHook(exe) == nil {
		t.Fatal("overwrote existing user hook")
	}
	if l.userHookFor(l.Home) || !l.userHookFor(q.Root) {
		t.Fatal("wrong scope")
	}
	event := func(root, file, kind string) *bytes.Reader {
		raw, _ := json.Marshal(map[string]any{"hookEventName": kind, "conversationId": q.Thread, "rootConversationId": q.Thread, "workspacePaths": []string{root}, "transcriptPath": file, "invocationNum": 0})
		return bytes.NewReader(raw)
	}
	l.UserHook(event(l.Home, path, "PreInvocation"))
	l.UserHook(event(q.Root, strings.Replace(path, "antigravity/", "antigravity-ide/", 1), "PreInvocation"))
	l.Hook(event(q.Root, path, "PreInvocation"))
	if len(l.Grants()) != 0 || l.latest(q.Thread).State != "" {
		t.Fatal("wrong surface, duplicate or unrelated project")
	}
	l.UserHook(event(q.Root, path, "PreInvocation"))
	if len(l.Grants()) != 1 || l.latest(q.Thread).State != "running" {
		t.Fatal("missed shared event")
	}
	if l.UserHook(event(q.Root, path, "PreToolUse")) != (hookOutput{}) {
		t.Fatal("tool intercepted")
	}
	if e = l.SyncProjects(testExe, policy, nil); e != nil || l.userHookFor(q.Root) {
		t.Fatal("revocation")
	}
}

func TestAppTranscriptHookPaths(t *testing.T) {
	l, q, path := fixture(t)
	full := filepath.Join(filepath.Dir(path), "transcript_full.jsonl")
	for _, name := range []string{path, full, "~" + strings.TrimPrefix(full, l.Home)} {
		if !l.appTranscript(hookInput{ConversationID: q.Thread, TranscriptPath: name}) {
			t.Fatal("missed App hook", name)
		}
	}
	for _, name := range []string{full + ".old", strings.Replace(full, q.Thread, independentID, 1), strings.Replace(full, "antigravity/", "antigravity-cli/", 1), strings.Replace(full, "antigravity/", "antigravity-ide/", 1), "/tmp/transcript_full.jsonl"} {
		if l.appTranscript(hookInput{ConversationID: q.Thread, TranscriptPath: name}) {
			t.Fatal("accepted unrelated path", name)
		}
	}
}

func TestBackgroundQueueContinuity(t *testing.T) {
	for _, mode := range []string{"resume", "new input", "not task", "permission changed", "no user step", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			l, g, f := reviewers(t)
			var b reviewQueue
			b.hook(t.Context(), l, f)
			old := b.snapshot(g).Turn
			stop := f
			stop.Event = "Stop"
			stop.Background = mode != "canceled"
			stop.UserStep = "6:first"
			if mode == "no user step" {
				stop.UserStep = ""
			}
			b.hook(t.Context(), l, stop)
			if b.completion(g) != "" {
				t.Fatal("premature completion")
			}
			if mode == "canceled" || mode == "no user step" {
				if b.snapshot(g) != nil {
					t.Fatal("kept invalid background turn")
				}
			} else {
				pending := b.snapshot(g)
				if !pending.Background || pending.QueueID() != old || b.steer(g, pending.Turn, "late") || b.decide(g, "stop", pending.Turn) {
					t.Fatal("unsafe background control")
				}
			}
			f.UserStep = "6:first"
			f.TaskResume = mode != "not task"
			if mode == "new input" {
				f.UserStep = "7:first"
			}
			if mode == "permission changed" {
				f.Owners = map[string]string{g.Device: g.reviewKey, "other": "added"}
			}
			b.hook(t.Context(), l, f)
			next := b.snapshot(g)
			if next.Turn == old || next.Background || b.decide(g, "stop", old) || b.steer(g, old, "late") {
				t.Fatal("reused control ticket")
			}
			if (next.QueueID() == old) != (mode == "resume") {
				t.Fatal("queue scope lost")
			}
			f.Event = "Stop"
			f.Completed = true
			b.hook(t.Context(), l, f)
			if (b.completion(g) == old) != (mode == "resume") {
				t.Fatal("wrong completion")
			}
		})
	}
}
