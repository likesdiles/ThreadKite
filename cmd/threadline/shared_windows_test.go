package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"threadline/internal/codex"
	"threadline/internal/platform"
	"threadline/internal/wintest"
)

// Exercise the installed CLI proxy against a temporary UDS fixture. A real
// Node URL parser and HTTP client verify the Electron socketPath on Windows.
// No developer account, installed desktop app, or running daemon required.
func TestDesktopWindowsProxy(t *testing.T) {
	if os.Getenv("THREADLINE_WINDOWS_PROXY") != "1" {
		t.Skip("requires Node and Codex CLI")
	}
	root, err := os.MkdirTemp("", "tk-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	t.Setenv("CODEX_HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("HOME", root)
	dir := filepath.Join(root, "app-server-control")
	if err = platform.MakePrivateDir(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "app-server-control.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	server := http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rpc" {
			http.NotFound(w, r)
			return
		}
		var upgrade websocket.Upgrader
		ws, e := upgrade.Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer ws.Close()
		for {
			var req codex.Message
			if ws.ReadJSON(&req) != nil {
				return
			}
			if len(req.ID) > 0 {
				ws.WriteJSON(codex.M{"id": req.ID, "result": codex.M{"data": []string{}}})
			}
		}
	})}
	go server.Serve(ln)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	if actual, e := codex.SharedSocket(); e != nil || path != actual {
		t.Fatal("untrusted Windows socket", e)
	}
	phone, err := codex.Dial(ctx, path)
	if err != nil {
		t.Fatal("official proxy", err)
	}
	defer phone.Close()
	changed := make(chan struct{}, 2)
	r, err := newDesktopRoute(ctx, func() { changed <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	const js = `const u = new URL(process.env.CODEX_APP_SERVER_WS_URL)
const [socketPath,path]=u.pathname.split(':')
if(path!=='/rpc') process.exit(1)
const req=require('node:http').request({socketPath,path,headers:{
  Connection:'Upgrade',Upgrade:'websocket','Sec-WebSocket-Version':'13',
  'Sec-WebSocket-Key':'dGhlIHNhbXBsZSBub25jZQ=='
}})
req.on('upgrade',(res,s)=>{if(res.statusCode!==101)process.exit(2);s.destroy()})
req.on('response',()=>process.exit(3))
req.end()`
	node := exec.CommandContext(ctx, "node", "-e", js)
	node.Env = append(os.Environ(), "CODEX_APP_SERVER_WS_URL="+r.addr)
	if out, e := node.CombinedOutput(); e != nil {
		t.Fatalf("Windows desktop pipe %v %s", e, out)
	}
	for range 2 {
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatal("missing upgrade/disconnect")
		}
	}
	if r.count.Load() != 0 {
		t.Fatal("stale desktop status")
	}
	if _, e := phone.Call(ctx, "thread/loaded/list", codex.M{}); e != nil {
		t.Fatal("lost phone connection", e)
	}
}

func TestMain(m *testing.M) { os.Exit(wintest.Run(m)) }
