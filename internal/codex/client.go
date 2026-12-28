// Package codex connects to a consenting local App Server. The desktop IPC
// socket is a different protocol and must never be treated as an App Server.
package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"threadline/internal/buildinfo"
	"time"

	"github.com/gorilla/websocket"
)

type M map[string]any
type Message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int
		Message string
	} `json:"error"`
}
type Client struct {
	writerDir      string
	ws             rpcStream
	version        string
	compatMu       sync.Mutex
	compat         Compatibility
	checked        time.Time
	write          sync.Mutex
	seq            atomic.Uint64
	accountVersion atomic.Uint64
	pending        sync.Map
	events         chan Message
	done           chan struct{}
}

func (c *Client) Events() <-chan Message { return c.events }
func (c *Client) Done() <-chan struct{}  { return c.done }
func (c *Client) Close()                 { c.ws.Close() }
func Dial(ctx context.Context, path string) (*Client, error) {
	if runtime.GOOS == "windows" {
		if official, e := SharedSocket(); e == nil && path == official {
			return dialProxy(ctx, path)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return nil, fmt.Errorf("expected a local Unix socket, got %s", info.Mode())
	}
	d := websocket.Dialer{HandshakeTimeout: 4 * time.Second, NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}
	ws, _, err := d.DialContext(ctx, "ws://localhost/", nil)
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(64 << 20)
	return initialize(ctx, ws, path)
}
func initialize(ctx context.Context, ws rpcStream, path string) (*Client, error) {
	c := &Client{ws: ws, events: make(chan Message, 1024), done: make(chan struct{})}
	c.writerDir = localWriterDirectory(path)
	go c.read()
	raw, err := c.Call(ctx, "initialize", M{"clientInfo": M{"name": "threadline", "version": buildinfo.Version}, "capabilities": M{"experimentalApi": true, "requiredHumanApproval": true}})
	if err == nil {
		c.version = serverVersion(raw)
		err = c.send(M{"method": "initialized"})
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}
func (c *Client) read() {
	defer close(c.done)
	defer close(c.events)
	defer c.ws.Close()
	for {
		var msg Message
		if c.ws.ReadJSON(&msg) != nil {
			return
		}
		if msg.Method != "" {
			if msg.Method == "account/updated" {
				c.accountVersion.Add(1)
			}
			// Never drop an approval or claim an incomplete event stream is current.
			select {
			case c.events <- msg:
			default:
				return
			}
		} else if ch, ok := c.pending.Load(string(msg.ID)); ok {
			ch.(chan Message) <- msg
		}
	}
}
func (c *Client) send(m M) error {
	c.write.Lock()
	defer c.write.Unlock()
	c.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return c.ws.WriteJSON(m)
}
func (c *Client) Call(ctx context.Context, method string, params M) (json.RawMessage, error) {
	id := c.seq.Add(1)
	key := fmt.Sprint(id)
	ch := make(chan Message, 1)
	c.pending.Store(key, ch)
	defer c.pending.Delete(key)
	if err := c.send(M{"id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	select {
	case msg := <-ch:
		if msg.Error != nil {
			switch method {
			case "thread/start", "turn/start", "turn/steer":
				return nil, requestRejection(cleanIssue(msg.Error.Message))
			}
			return nil, fmt.Errorf("%s (%d): %s", method, msg.Error.Code, msg.Error.Message)
		}
		return msg.Result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, errors.New("codex disconnected")
	}
}
func (c *Client) Decide(id json.RawMessage, decision string) error {
	if decision != "accept" && decision != "acceptForSession" && decision != "decline" && decision != "cancel" {
		return errors.New("invalid decision")
	}
	return c.send(M{"id": id, "result": M{"decision": decision}})
}
func Text(s string) []M { return []M{{"type": "text", "text": s, "text_elements": []M{}}} }
