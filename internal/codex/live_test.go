package codex

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLiveSignedOutAccount(t *testing.T) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires codex CLI")
	}
	root, err := os.MkdirTemp("/tmp", "tl-auth-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	root = Root(root)
	if root == "" {
		t.Fatal("missing temp directory")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "codex", "app-server", "--listen", "unix://")
	cmd.Dir = root
	cmd.Env = []string{"HOME=" + root, "CODEX_HOME=" + root, "PATH=" + os.Getenv("PATH"), "TMPDIR=" + root,
		"HTTP_PROXY=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1", "NO_PROXY=127.0.0.1,localhost"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	socket := filepath.Join(root, "app-server-control", "app-server-control.sock")
	for i := 0; i < 150; i++ {
		if _, err := os.Stat(socket); err == nil {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	c, err := Dial(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if mode := c.AccountMode(ctx); mode != AccountRequired {
		t.Fatalf("empty HOME got %q", mode)
	}
	if ids, err := c.loadedIDs(ctx); err != nil || len(ids) != 0 {
		t.Fatal("diagnostic changed loaded threads", err)
	}
}

// Real local Codex binary, disposable home, deterministic loopback Responses API.
func TestLiveGroupRoutesPendingApproval(t *testing.T) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires codex CLI")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 24*time.Second)
	defer cancel()
	lab, err := StartLab(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lab.Close()
	client, err := Dial(ctx, lab.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	primary := &Workspace{Client: client, Root: Root(t.TempDir()), Control: true}
	second := &Workspace{Client: client, Root: Root(lab.Dir), Control: true}
	approved := make(chan bool, 1)
	primary.Notify = func(kind, id string) {
		if kind == "approval" && id == lab.ID {
			approved <- true
		}
	}
	primary.StartGroup([]*Workspace{second})
	if got, e := primary.ProjectForThread(ctx, lab.ID); e != nil || got != second {
		t.Fatal("wrong notification destination", e)
	}
	if _, e := primary.Open(ctx, lab.ID); e != ErrStale {
		t.Fatal("cross-project access")
	}
	go primary.Watch(ctx)
	select {
	case <-ctx.Done():
		t.Fatal("missed approval in secondary project")
	case <-approved:
	}
	s, err := second.Open(ctx, lab.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := s.Snapshot(ctx)
	if err != nil || len(state.Approvals) != 1 || !state.Writable {
		t.Fatal("approval not routed", err)
	}
	if err = s.Act(ctx, Action{Kind: "accept", Key: state.Approvals[0].Key, Nonce: RandomKey()}); err != nil {
		t.Fatal(err)
	}
	for {
		if data, err := os.ReadFile(filepath.Join(lab.Dir, "proof.txt")); err == nil && string(data) == "threadline-once" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("missing marker")
		case <-time.After(30 * time.Millisecond):
		}
	}
}

// Real local Codex binary, disposable home, deterministic loopback Responses API.
// No provider credentials, user threads, MCP config, or model calls are needed.
func TestLiveRejoin(t *testing.T) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("set THREADLINE_LIVE=1 to run with a local codex executable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	lab, err := StartLab(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lab.Close()
	sock, root, a, id := lab.Socket, lab.Dir, lab.Client, lab.ID
	dial := func() *Client {
		t.Helper()
		c, e := Dial(ctx, sock)
		if e != nil {
			t.Fatal(e)
		}
		return c
	}
	call := func(c *Client, m string, p M) json.RawMessage {
		t.Helper()
		res, e := c.Call(ctx, m, p)
		if e != nil {
			t.Fatal(e)
		}
		return res
	}
	await := func(c *Client, m string) Message {
		t.Helper()
		for {
			select {
			case ev, ok := <-c.Events():
				if !ok {
					t.Fatal("closed")
				}
				t.Log(ev.Method)
				if ev.Method == m {
					return ev
				}
				if ev.Method == "error" || ev.Method == "turn/completed" {
					t.Fatalf("unexpected end %s %.900s", ev.Method, ev.Params)
				}
			case <-ctx.Done():
				t.Fatalf("timeout %s", m)
			}
		}
	}
	await(a, "item/commandExecution/requestApproval")
	b := dial()
	hist := call(b, "thread/read", M{"threadId": id, "includeTurns": true})
	if !strings.Contains(string(hist), "请帮我验证手机接续") {
		t.Fatal("missing context")
	}
	call(b, "thread/resume", M{"threadId": id})
	await(b, "item/commandExecution/requestApproval")
	b.Close()
	b = dial()
	defer b.Close()
	call(b, "thread/resume", M{"threadId": id})
	question := await(b, "item/commandExecution/requestApproval")

	if err := b.Decide(question.ID, "accept"); err != nil {
		t.Fatal(err)
	}
	await(a, "turn/completed")
	await(b, "turn/completed")
	f, err := os.ReadFile(filepath.Join(root, "proof.txt"))
	if err != nil || string(f) != "threadline-once" {
		t.Fatalf("marker %q err %v", f, err)
	}
	call(b, "turn/start", M{"threadId": id, "input": Text("second-phone-turn")})
	await(b, "turn/completed")
	await(a, "turn/completed")
	hist = call(a, "thread/read", M{"threadId": id, "includeTurns": true})
	if !strings.Contains(string(hist), "second-phone-turn") || !strings.Contains(string(hist), "验证通过。标记只写入了一次") {
		t.Fatal("second turn unavailable")
	}
	t.Log("same thread, replayed approval, one marker, reverse continuation verified")
}

func TestLiveOfficialSocketAndWatch(t *testing.T) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires codex CLI")
	}
	ctx, stop := context.WithTimeout(context.Background(), 22*time.Second)
	defer stop()
	lab, err := StartLab(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lab.Close()
	t.Setenv("CODEX_HOME", lab.Dir)
	socket, e := SharedSocket()
	if e != nil || socket != lab.Socket {
		t.Fatal("endpoint discovery failed", e)
	}
	if e = Doctor(ctx); e != nil {
		t.Fatal(e)
	}
	phone, e := Dial(ctx, socket)
	if e != nil {
		t.Fatal(e)
	}
	defer phone.Close()
	events := make(chan string, 8)
	native := make(chan string, 8)
	w := &Workspace{Client: phone, Root: Root(lab.Dir), Control: true, Native: func(k, id string) {
		if id == lab.ID {
			native <- k
		}
	}, Notify: func(k, id string) {
		if id == lab.ID {
			events <- k
		}
	}}
	w.Start()
	if mode := phone.AccountMode(ctx); mode != AccountProvider {
		t.Fatal("custom provider should work without account login", mode)
	}
	if models, err := w.Models(ctx, lab.ID); err != nil || len(models) == 0 {
		t.Fatal("thread-scoped model discovery", err)
	}
	// Simulate the phone having read a history item before the desktop loaded it.
	activity := make(chan int, 16)
	w.Activity = func(n int) {
		select {
		case activity <- n:
		case <-ctx.Done():
		}
	}
	waitActivity := func(want int) {
		t.Helper()
		for {
			select {
			case got := <-activity:
				if got == want {
					return
				}
			case <-ctx.Done():
				t.Fatalf("missing activity count %d", want)
			}
		}
	}
	old := w.register(lab.ID)
	old.mu.Lock()
	old.awaitLoad, old.joining = true, false
	old.mu.Unlock()
	go w.Watch(ctx)
	select {
	case ev := <-events:
		if ev != "approval" {
			t.Fatal(ev)
		}
	case <-ctx.Done():
		t.Fatal("background approval not received")
	}
	waitActivity(1)
	list, e := w.List(ctx)
	if e != nil || len(list) != 1 || list[0].Pending != 1 || !list[0].Joined {
		t.Fatal("missing indicator", e)
	}
	for _, operator := range []bool{true, false} {
		result, err := w.Overview(ctx, map[*Workspace]string{w: "demo"}, []string{lab.ID}, operator, "")
		if err != nil {
			t.Fatal(err)
		}
		items := result["items"].([]Summary)
		if len(items) != 1 || (items[0].Pending == 1) != operator || items[0].Joined != operator {
			t.Fatal("incorrect overview approval access")
		}
	}
	s, e := w.Open(ctx, lab.ID)
	if e != nil {
		t.Fatal(e)
	}
	st, e := s.Snapshot(ctx)
	if e != nil || len(st.Approvals) != 1 {
		t.Fatal("missing approval")
	}
	if err = s.Act(ctx, Action{Kind: "accept", Key: st.Approvals[0].Key, Nonce: RandomKey()}); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		if ev != "done" {
			t.Fatal(ev)
		}
	case <-ctx.Done():
		t.Fatal("completion not received")
	}
	waitActivity(0)
	if len(native) < 2 || <-native != "approval" {
		t.Fatal("missing native approval")
	}
	kind := <-native
	if kind == "clear" && len(native) > 0 {
		kind = <-native
	}
	if kind != "done" {
		t.Fatal("missing native completion")
	}
	if f, e := os.ReadFile(filepath.Join(lab.Dir, "proof.txt")); e != nil || string(f) != "threadline-once" {
		t.Fatal("wrong marker")
	}
}

// Reproduce a desktop opening its project before a user submits the first input.
func TestLiveWatchBeforeFirstTurn(t *testing.T) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires codex CLI")
	}
	ctx, stop := context.WithTimeout(context.Background(), 18*time.Second)
	defer stop()
	lab, err := startLab(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	defer lab.Close()
	c, err := Dial(ctx, lab.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	events := make(chan string, 16)
	w := &Workspace{Client: c, Root: Root(lab.Dir), Control: true, Notify: func(kind, id string) {
		if id == lab.ID {
			events <- kind
		}
	}}
	w.Start()
	early, err := w.open(ctx, lab.ID, accessLoaded)
	if err != nil {
		t.Fatal(err)
	}
	early.mu.Lock()
	waiting := !early.writable && early.awaitLoad
	early.mu.Unlock()
	if !waiting {
		t.Fatal("empty thread did not wait for first input")
	}
	watch, closeWatch := context.WithCancel(ctx)
	defer closeWatch()
	go w.Watch(watch)
	time.Sleep(300 * time.Millisecond)
	if _, err = lab.Client.Call(ctx, "turn/start", M{"threadId": lab.ID, "input": Text("first desktop input")}); err != nil {
		t.Fatal(err)
	}
	select {
	case kind := <-events:
		if kind != "approval" {
			t.Fatal("unexpected event", kind)
		}
	case <-time.After(9 * time.Second):
		t.Fatal("first approval not delivered after opening empty thread")
	}
	current, err := w.Open(ctx, lab.ID)
	if err != nil {
		t.Fatal(err)
	}
	st, err := current.Snapshot(ctx)
	if err != nil || !st.Writable || len(st.Approvals) != 1 || st.ID != lab.ID {
		t.Fatal("missing original approval", err)
	}
	if _, err = os.Stat(filepath.Join(lab.Dir, "proof.txt")); !os.IsNotExist(err) {
		t.Fatal("command ran without approval")
	}
	a := Action{Kind: "accept", Key: st.Approvals[0].Key, Nonce: RandomKey()}
	if err = current.Act(ctx, a); err != nil {
		t.Fatal(err)
	}
	a.Nonce = RandomKey()
	if err = current.Act(ctx, a); err != ErrStale {
		t.Fatal("stale approval reused", err)
	}
	select {
	case kind := <-events:
		if kind != "done" {
			t.Fatal("unexpected event", kind)
		}
	case <-ctx.Done():
		t.Fatal("missing completion")
	}
	if b, e := os.ReadFile(filepath.Join(lab.Dir, "proof.txt")); e != nil || string(b) != "threadline-once" {
		t.Fatal("single execution not confirmed")
	}
}

// A desktop can publish a loaded thread before writing its projectless ID.
// Watch must revisit this exact ID without a phone opening the conversation.
func TestLiveProjectlessLateIndex(t *testing.T) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires codex CLI")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 16*time.Second)
	defer cancel()
	lab, err := StartLab(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lab.Close()
	client, err := Dial(ctx, lab.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var shared atomic.Bool
	scans := make(chan struct{}, 8)
	alerts := make(chan string, 8)
	primary := &Workspace{Client: client, Root: Root(t.TempDir()), Control: true,
		Activity: func(int) { scans <- struct{}{} },
		Notify:   func(kind, id string) { alerts <- "public:" + kind },
	}
	loose := &Workspace{Client: client, Control: true, Projectless: func() []string {
		if shared.Load() {
			return []string{lab.ID}
		}
		return nil
	}, Notify: func(kind, id string) { alerts <- kind }}
	primary.StartGroup([]*Workspace{loose})
	go primary.Watch(ctx)
	select {
	case <-scans:
	case <-ctx.Done():
		t.Fatal("first scan timed out")
	}
	if loose.NoticeReady(lab.ID) {
		t.Fatal("joined before the local grant")
	}
	shared.Store(true)
	select {
	case primary.rescan <- struct{}{}:
	default:
	}
	select {
	case kind := <-alerts:
		if kind != "approval" {
			t.Fatal("unexpected routing", kind)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missed projectless approval after local grant")
	}
	// The server may replay the request before thread/resume returns.
	for !loose.NoticeReady(lab.ID) {
		select {
		case <-scans:
		case <-ctx.Done():
			t.Fatal("projectless watch did not finish joining")
		}
	}
	if _, pending := loose.NoticeCounts(); pending != 1 {
		t.Fatal("missing owner count", pending)
	}
	shared.Store(false)
	if _, pending := loose.NoticeCounts(); pending != 0 {
		t.Fatal("revoked approval counted", pending)
	}
}
