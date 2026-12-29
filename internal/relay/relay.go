// Package relay bridges an outbound agent to an operator-owned HTTPS proxy.
// Each control hostname accepts one active agent. The browser's control payload
// remains encrypted across the bridge; HTTP preview content does not.
package relay

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/hashicorp/yamux"
)

// Keep at most eight idle proxy buffers. Clear before reuse because
// previews from different workspaces can share this forwarding process.
type proxyBuffers chan []byte

var responseBuffers = make(proxyBuffers, 8)

const copyBlock = 32 << 10

func (p proxyBuffers) Get() []byte {
	select {
	case buf := <-p:
		return buf
	default:
		return make([]byte, copyBlock)
	}
}
func (p proxyBuffers) Put(buf []byte) {
	if cap(buf) != copyBlock {
		return
	}
	buf = buf[:copyBlock]
	clear(buf)
	select {
	case p <- buf:
	default:
	}
}

type stream struct {
	*websocket.Conn
	reader io.Reader
}

func (s *stream) Read(b []byte) (int, error) {
	for {
		if s.reader == nil {
			k, r, err := s.NextReader()
			if err != nil {
				return 0, err
			}
			if k != websocket.BinaryMessage {
				return 0, errors.New("invalid channel")
			}
			s.reader = r
		}
		n, err := s.reader.Read(b)
		if err == io.EOF {
			s.reader = nil
			if n > 0 {
				return n, nil
			}
			continue
		}
		return n, err
	}
}
func (s *stream) Write(b []byte) (int, error) {
	if err := s.WriteMessage(websocket.BinaryMessage, b); err != nil {
		return 0, err
	}
	return len(b), nil
}
func config() *yamux.Config {
	cfg := yamux.DefaultConfig()
	cfg.LogOutput = io.Discard
	cfg.StreamOpenTimeout = 8 * time.Second
	cfg.KeepAliveInterval = 10 * time.Second
	cfg.ConnectionWriteTimeout = 12 * time.Second
	return cfg
}

const path = "/_threadline/connect"

type Hub struct {
	Key    string
	digest []byte
	mu     sync.RWMutex
	active *yamux.Session
	// Managed sites have independent quotas and never replace an active agent.
	slots   chan struct{}
	retired bool
}

// Remove the old session synchronously, then do network I/O outside the registry lock.
func (h *Hub) retire() func() error {
	h.mu.Lock()
	h.retired = true
	old := h.active
	h.active = nil
	h.mu.Unlock()
	if old != nil {
		return old.Close
	}
	return nil
}

func (h *Hub) authorized(value string) bool {
	token, ok := strings.CutPrefix(value, "Bearer ")
	if !ok || len(token) < 32 {
		return false
	}
	if len(h.digest) > 0 {
		sum := sha256.Sum256([]byte(token))
		return subtle.ConstantTimeCompare(sum[:], h.digest) == 1
	}
	return len(h.Key) >= 32 && subtle.ConstantTimeCompare([]byte(token), []byte(h.Key)) == 1
}
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == path {
		if len(r.Header.Values("Origin")) != 0 || len(r.Header.Values("Authorization")) != 1 || !h.authorized(r.Header.Get("Authorization")) {
			http.Error(w, "forbidden", 403)
			return
		}
		if h.slots != nil {
			h.mu.RLock()
			busy := h.retired || h.active != nil
			h.mu.RUnlock()
			if busy {
				http.Error(w, "site busy", http.StatusConflict)
				return
			}
		}
		up := websocket.Upgrader{HandshakeTimeout: 5 * time.Second}
		ws, e := up.Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer ws.Close()
		ws.SetReadLimit(1 << 20)
		session, e := yamux.Client(&stream{Conn: ws}, config())
		if e != nil {
			return
		}
		h.mu.Lock()
		if h.retired || h.slots != nil && h.active != nil {
			h.mu.Unlock()
			session.Close()
			return
		}
		old := h.active
		h.active = session
		h.mu.Unlock()
		if old != nil {
			old.Close()
		}
		<-session.CloseChan()
		h.mu.Lock()
		if h.active == session {
			h.active = nil
		}
		h.mu.Unlock()
		return
	}
	if len(h.digest) == 0 {
		r.Header.Del(InventoryHeader)
	}
	h.mu.RLock()
	session := h.active
	h.mu.RUnlock()
	if session == nil {
		http.Error(w, "工作电脑离线", 503)
		return
	}
	tr := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) { return session.Open() }, DisableKeepAlives: true, ResponseHeaderTimeout: 30 * time.Second}
	proxy := httputil.ReverseProxy{Transport: tr, BufferPool: responseBuffers, Rewrite: func(p *httputil.ProxyRequest) {
		p.Out.URL.Scheme = "http"
		p.Out.URL.Host = "local-agent"
		p.Out.Host = p.In.Host
	}, ErrorLog: log.New(io.Discard, "", 0)}
	if h.slots != nil {
		proxy.ModifyResponse = func(res *http.Response) error {
			for _, name := range []string{"Set-Cookie", "Clear-Site-Data", "Alt-Svc", "Access-Control-Allow-Origin", "Access-Control-Allow-Credentials"} {
				res.Header.Del(name)
			}
			res.Header.Set("Referrer-Policy", "no-referrer")
			return nil
		}
	}
	proxy.ServeHTTP(w, r)
}
func Connect(ctx context.Context, origin, key string, handler http.Handler) error {
	d := websocket.Dialer{HandshakeTimeout: 10 * time.Second, Proxy: http.ProxyFromEnvironment}
	return connect(ctx, origin, key, handler, d, nil)
}
func connect(ctx context.Context, origin, key string, handler http.Handler, d websocket.Dialer, connected func(bool)) error {
	u, err := url.Parse(origin)
	if err != nil || len(key) < 32 {
		return errors.New("check relay credentials")
	}
	switch {
	case u.Scheme == "https":
		u.Scheme = "wss"
	case u.Scheme == "http" && u.Hostname() == "127.0.0.1":
		u.Scheme = "ws"
	default:
		return errors.New("use HTTPS for relay")
	}
	u.Path = path
	ws, _, err := d.DialContext(ctx, u.String(), http.Header{"Authorization": []string{"Bearer " + key}})
	if err != nil {
		return err
	}
	defer ws.Close()
	ws.SetReadLimit(1 << 20)
	sess, err := yamux.Server(&stream{Conn: ws}, config())
	if err != nil {
		return err
	}
	defer sess.Close()
	if connected != nil {
		connected(true)
		defer connected(false)
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 8 * time.Second, IdleTimeout: 45 * time.Second}
	stop := context.AfterFunc(ctx, func() { srv.Close(); sess.Close() })
	defer stop()
	return srv.Serve(sess)
}
func RootCAs(file string) (*x509.CertPool, error) {
	if file == "" {
		return nil, nil
	}
	data, e := os.ReadFile(file)
	if e != nil {
		return nil, e
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(data) {
		return nil, errors.New("invalid relay CA")
	}
	return roots, nil
}
func Loop(ctx context.Context, origin, key string, h http.Handler, roots *x509.CertPool, ip string, connected func(bool)) {
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second, Proxy: http.ProxyFromEnvironment, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	if ip != "" {
		dialer.Proxy = nil
		dialer.NetDialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, port, e := net.SplitHostPort(addr)
			if e != nil {
				return nil, e
			}
			return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip, port))
		}
	}
	failures := 0
	for ctx.Err() == nil {
		started := time.Now()
		connect(ctx, origin, key, h, dialer, connected)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) >= 30*time.Second {
			failures = 0
		}
		delay := retryDelay(failures)
		failures = min(failures+1, 4)
		log.Printf("中继连接已关闭，%s 后重连", delay)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
func retryDelay(failures int) time.Duration {
	return min(15*time.Second, time.Second<<min(failures, 4))
}
func HostAllowed(host, desk, domain string) bool {
	return host == desk || (domain != "" && strings.HasSuffix(host, "."+domain) && strings.Count(host, ".") == strings.Count(domain, ".")+1)
}
