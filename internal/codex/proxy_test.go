package codex

import (
	"context"
	"encoding/json"
	"github.com/gorilla/websocket"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Use a real App Server, its official proxy and a local scripted provider.
// One client creates the turn and another approves and interrupts it.
func TestLiveProxyHandoff(t *testing.T) {
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires local Codex CLI")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 32*time.Second)
	defer cancel()
	lab, e := StartLab(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer lab.Close()
	t.Setenv("CODEX_HOME", lab.Dir)
	t.Setenv("HOME", lab.Dir)
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	if path, e := SharedSocket(); e != nil || path != lab.Socket {
		t.Fatal("socket", e)
	}
	if e = EnsureShared(ctx); e != nil {
		t.Fatal("reuse", e)
	}
	// Exercise the exact raw forwarder used by the Windows desktop before
	// connecting the other client directly through the official proxy.
	desk, server := net.Pipe()
	upstream, e := ProxyConn()
	if e != nil {
		t.Fatal(e)
	}
	events := make(chan bool, 2)
	go ForwardDesktop(ctx, server, upstream, func(up bool) { events <- up })
	dialer := websocket.Dialer{NetDialContext: func(context.Context, string, string) (net.Conn, error) { return desk, nil }}
	ws, _, e := dialer.DialContext(ctx, "ws://localhost/rpc", nil)
	if e != nil {
		t.Fatal("desktop upgrade", e)
	}
	peer, e := initialize(ctx, ws, lab.Socket)
	if e != nil {
		t.Fatal("desktop initialize", e)
	}
	defer peer.Close()
	if !<-events {
		t.Fatal("missing connection event")
	}
	phone, e := dialProxy(ctx, lab.Socket)
	if e != nil {
		t.Fatal(e)
	}
	defer phone.Close()
	w := &Workspace{Root: Root(lab.Dir), Control: true, Shared: true, Client: phone}
	w.StartGroup(nil)
	s, e := w.Open(ctx, lab.ID)
	if e != nil {
		t.Fatal(e)
	}
	wait := func(pred func(State) bool) State {
		t.Helper()
		for ctx.Err() == nil {
			state, e := s.Snapshot(ctx)
			if e == nil && state.Writable && len(state.Turns) > 0 && pred(state) {
				return state
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatal("missing expected thread state")
		return State{}
	}
	wait(func(v State) bool { return len(v.Approvals) == 1 })
	phone.Close()
	phone, e = dialProxy(ctx, lab.Socket)
	if e != nil {
		t.Fatal(e)
	}
	defer phone.Close()
	w = &Workspace{Root: Root(lab.Dir), Control: true, Shared: true, Client: phone}
	w.StartGroup(nil)
	s, e = w.Open(ctx, lab.ID)
	if e != nil {
		t.Fatal(e)
	}
	state := wait(func(v State) bool { return len(v.Approvals) == 1 })
	if e = s.Act(ctx, Action{Kind: "accept", Key: state.Approvals[0].Key, Nonce: RandomKey()}); e != nil {
		t.Fatal(e)
	}
	state = wait(func(v State) bool { return v.Turns[0].Status == "completed" })
	if b, e := os.ReadFile(filepath.Join(lab.Dir, "proof.txt")); e != nil || string(b) != "threadline-once" {
		t.Fatal("approval did not run exactly once")
	}
	if _, e = peer.Call(ctx, "thread/resume", M{"threadId": lab.ID, "excludeTurns": true}); e != nil {
		t.Fatal(e)
	}
	if _, e = peer.Call(ctx, "turn/start", M{"threadId": lab.ID, "input": Text("等待中断")}); e != nil {
		t.Fatal(e)
	}
	state = wait(func(v State) bool { return len(v.Turns) == 2 && v.Turns[1].Status == "inProgress" })
	id := state.Turns[1].ID
	if e = s.Act(ctx, Action{Kind: "interrupt", Turn: id, Nonce: RandomKey()}); e != nil {
		t.Fatal(e)
	}
	wait(func(v State) bool { return len(v.Turns) == 2 && v.Turns[1].Status == "interrupted" })
	if e = s.Act(ctx, Action{Kind: "send", Turn: id, Nonce: RandomKey(), Text: "从手机接续"}); e != nil {
		t.Fatal(e)
	}
	wait(func(v State) bool { return len(v.Turns) == 3 && v.Turns[2].Status == "completed" })
	phone.Close()
	b, e := peer.Call(ctx, "thread/read", M{"threadId": lab.ID, "includeTurns": true})
	var res struct{ Thread struct{ Turns []Turn } }
	if e != nil || json.Unmarshal(b, &res) != nil || len(res.Thread.Turns) != 3 || res.Thread.Turns[1].Status != "interrupted" {
		t.Fatal("original client lost the thread", e)
	}
	peer.Close()
	select {
	case up := <-events:
		if up {
			t.Fatal("missing disconnect")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("desktop route stuck")
	}
	if _, e = lab.Client.loadedIDs(ctx); e != nil {
		t.Fatal("original server disconnected", e)
	}
	t.Log("verified pending approval after reconnect, one command, targeted interrupt, reverse continuation, daemon survives")
}

func TestDesktopRejectsFailedUpgrade(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	client, local := net.Pipe()
	proxy, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	done := make(chan bool, 1)
	go func() {
		defer close(done)
		ForwardDesktop(ctx, local, proxy, func(bool) { done <- true })
	}()
	server.Write([]byte("HTTP/1.1 403 Forbidden\r\n\r\n"))
	select {
	case _, ok := <-done:
		if ok {
			t.Fatal("reported failed handshake as active")
		}
	case <-ctx.Done():
		t.Fatal("forwarder stuck")
	}
}
