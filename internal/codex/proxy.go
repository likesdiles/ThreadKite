package codex

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/gorilla/websocket"

	"threadline/internal/platform"
)

// The CLI process must start before the WebSocket handshake can begin.
// Allow the same cold-start window for phone and desktop connections.
const proxyHandshakeTimeout = 12 * time.Second

// ProxyConn relays raw WebSocket bytes through the official CLI. There is
// no web listener, machine-wide setting, bearer token or user-supplied URL.
func ProxyConn() (net.Conn, error) {
	path, err := SharedSocket()
	if err != nil {
		return nil, err
	}
	cmd, err := CLI("app-server", "proxy", "--sock", path)
	if err != nil {
		return nil, err
	}
	cmd.Dir = filepath.Dir(path)
	platform.HideConsole(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, err
	}
	client, server := net.Pipe()
	// One reader in each direction. Losing either side cancels only our
	// disposable proxy, never the daemon that owns the user's work.
	go func() {
		_, _ = io.Copy(in, server)
		in.Close()
		cmd.Process.Kill()
	}()
	go func() {
		_, _ = io.Copy(server, out)
		server.Close()
		cmd.Wait()
	}()
	return client, nil
}

func dialProxy(ctx context.Context, path string) (*Client, error) {
	d := websocket.Dialer{HandshakeTimeout: proxyHandshakeTimeout, NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		actual, e := SharedSocket()
		if e != nil || actual != path {
			return nil, ErrStale
		}
		return ProxyConn()
	}}
	ws, _, err := d.DialContext(ctx, "ws://localhost/rpc", nil)
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(64 << 20)
	return initialize(ctx, ws, path)
}

// EnsureShared is a local, opt-in action. Reuse a healthy service, or ask
// Codex to start its own daemon. Never restart/stop one or replace a socket.
func EnsureShared(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	probe := func() error {
		path, e := SharedSocket()
		if e != nil {
			return e
		}
		check, stop := context.WithTimeout(ctx, proxyHandshakeTimeout)
		defer stop()
		client, e := Dial(check, path)
		if e != nil {
			return e
		}
		defer client.Close()
		_, e = client.loadedIDs(check)
		return e
	}
	if probe() == nil {
		return nil
	}
	home, e := homeDirectory()
	if e != nil {
		return e
	}
	dir := filepath.Join(home, "app-server-control")
	if info, err := os.Lstat(dir); !os.IsNotExist(err) && (err != nil || !info.IsDir() || !platform.Private(dir, info)) {
		return errors.New("Codex 共享目录的所有者或权限不符合要求，未修改原配置")
	}
	if _, e := SharedSocket(); e == nil {
		return errors.New("共享端点存在但握手失败，请检查 Codex CLI 版本和服务状态，未重启现有服务")
	} else if !os.IsNotExist(e) {
		return e
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd, e := CLI("app-server", "daemon", "start")
	if e != nil {
		return e
	}
	platform.HideConsole(cmd)
	user, e := os.UserHomeDir()
	if e != nil {
		return e
	}
	cmd.Dir = user
	if e = cmd.Start(); e != nil {
		return e
	}
	stop := context.AfterFunc(ctx, func() { cmd.Process.Kill() })
	e = cmd.Wait()
	stop()
	if e != nil {
		return errors.New("无法启动官方共享服务，请检查 codex app-server daemon start 是否可用")
	}
	for i := 0; i < 24 && ctx.Err() == nil; i++ {
		if probe() == nil {
			return nil
		}
		time.Sleep(120 * time.Millisecond)
	}
	return errors.New("官方共享服务握手失败，请检查 Codex CLI 版本和当前用户权限")
}

// ForwardDesktop relays the desktop's own WebSocket handshake and frames.
// Inspect only the HTTP upgrade response. Never parse or record user traffic.
func ForwardDesktop(ctx context.Context, client, upstream net.Conn, connected func(bool)) {
	defer upstream.Close()
	defer client.Close()
	stop := context.AfterFunc(ctx, func() { client.Close(); upstream.Close() })
	defer stop()
	deadline := time.Now().Add(proxyHandshakeTimeout)
	upstream.SetDeadline(deadline)
	client.SetDeadline(deadline)
	go func() {
		io.Copy(upstream, client)
		upstream.Close()
	}()
	r := bufio.NewReaderSize(upstream, 16384)
	for limit := 16384; limit > 0; {
		line, err := r.ReadSlice('\n')
		if err != nil || len(line) > limit {
			return
		}
		if limit == 16384 && !bytes.HasPrefix(line, []byte("HTTP/1.1 101 ")) {
			return
		}
		if _, err = client.Write(line); err != nil {
			return
		}
		limit -= len(line)
		if bytes.Equal(line, []byte("\r\n")) {
			upstream.SetDeadline(time.Time{})
			client.SetDeadline(time.Time{})
			connected(true)
			defer connected(false)
			io.Copy(client, r)
			return
		}
	}
}
