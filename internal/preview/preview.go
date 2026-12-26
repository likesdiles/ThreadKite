// Package preview publishes explicitly selected HTTP services. Each grant
// has an isolated origin, a launch secret, a deadline and its own connection set.
package preview

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"threadline/internal/link"
	"time"
)

//go:embed pick.js
var picker string

type Routes struct {
	Root   int  `json:"root"`
	API    int  `json:"api"`
	WS     int  `json:"ws"`
	Public bool `json:"public"`
}
type View struct {
	Routes
	ID     string `json:"id"`
	URL    string `json:"url"`
	Until  int64  `json:"until"`
	Origin string `json:"origin"`
}
type Hub struct {
	Domain, Origin, Root string
	LANIP, Cert, Key     string
	Ports                []int
	mu                   sync.Mutex
	grants               map[string]*grant
	fixedIDs             []string
	reserveHost          func(string) (bool, error)
}

// UseCertificateNames limits a relay to the names covered by a multi-name
// certificate. Projects reserve each origin persistently. Only isolated labs
// use a per-process list. Neither mode uses DNS names as credentials.
func (h *Hub) UseCertificateNames(labels string, reserve func(string) (bool, error)) error {
	if h.Domain == "" {
		return errors.New("a preview domain is required")
	}
	ids := strings.Split(labels, ",")
	if len(ids) > 96 {
		return errors.New("too many preview hosts")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		b, err := hex.DecodeString(id)
		if err != nil || len(b) != 16 || strings.ToLower(id) != id || seen[id] {
			return errors.New("invalid preview host label")
		}
		seen[id] = true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fixedIDs != nil || h.grants != nil {
		return errors.New("preview host names already configured")
	}
	h.fixedIDs = ids
	h.reserveHost = reserve
	return nil
}

type grant struct {
	View
	owner, secret, host, parent string
	launch                      string
	sources                     map[int]string
	once                        sync.Once
	cancel                      context.CancelFunc
	ctx                         context.Context
	listener                    net.Listener
	local                       *http.Server
	transport                   *http.Transport
	mu                          sync.Mutex
	conns                       map[*tracked]bool
	timer                       *time.Timer
}
type tracked struct {
	net.Conn
	g *grant
}

func (c *tracked) Close() error {
	c.g.mu.Lock()
	delete(c.g.conns, c)
	c.g.mu.Unlock()
	return c.Conn.Close()
}
func (h *Hub) Candidates(ctx context.Context) map[int]string {
	return h.candidates(ctx, h.Root)
}
func (h *Hub) candidates(ctx context.Context, root string) map[int]string {
	ports := Discover(ctx, root)
	for _, p := range h.Ports {
		ports[p] = "manual"
	}
	return ports
}
func (h *Hub) List(ctx context.Context, owner string) ([]int, []View) {
	return h.ListFor(ctx, owner, h.Root)
}
func (h *Hub) ListFor(ctx context.Context, owner, root string) ([]int, []View) {
	ports := []int{}
	for p := range h.candidates(ctx, root) {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	h.mu.Lock()
	defer h.mu.Unlock()
	list := []View{}
	for _, g := range h.grants {
		if owner == g.owner {
			v := g.View
			if !v.Public {
				v.URL = ""
			}
			list = append(list, v)
		}
	}
	return ports, list
}
func addr(port int) string { return "127.0.0.1:" + strconv.Itoa(port) }
func probe(ctx context.Context, p int) error {
	req, e := http.NewRequestWithContext(ctx, "HEAD", "http://"+addr(p)+"/", nil)
	if e != nil {
		return e
	}
	c := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := c.Do(req)
	if e != nil {
		return e
	}
	resp.Body.Close()
	return nil
}
func (h *Hub) Open(ctx context.Context, owner string, r Routes) (View, error) {
	return h.OpenFor(ctx, owner, h.Root, r)
}
func (h *Hub) OpenFor(ctx context.Context, owner, root string, r Routes) (View, error) {
	if r.Root < 1024 || h.Domain == "" && r.Public {
		return View{}, errors.New("preview unavailable")
	}
	candidates := h.candidates(ctx, root)
	for _, p := range []int{r.Root, r.API, r.WS} {
		if p == 0 {
			continue
		}
		if p < 1024 || p > 65535 || candidates[p] == "" {
			return View{}, errors.New("not a project port")
		}
		if e := probe(ctx, p); e != nil {
			return View{}, e
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.grants == nil {
		h.grants = map[string]*grant{}
	}
	if len(h.grants) >= 24 {
		return View{}, errors.New("close unused previews")
	}
	duration := 5 * time.Hour
	g := &grant{owner: owner, parent: h.Origin, secret: link.Random(24), conns: map[*tracked]bool{}}
	g.View = View{Routes: r, ID: link.Random(16), Until: time.Now().Add(duration).Unix()}
	if h.fixedIDs != nil {
		for {
			if len(h.fixedIDs) == 0 {
				return View{}, errors.New("all certified preview hosts have been used")
			}
			g.ID, h.fixedIDs = h.fixedIDs[0], h.fixedIDs[1:]
			if h.reserveHost == nil {
				break
			}
			ok, err := h.reserveHost(g.ID + "." + h.Domain)
			if err != nil {
				return View{}, err
			}
			if ok {
				break
			}
		}
	}
	if h.Domain == "" {
		bind, scheme := "127.0.0.1", "http"
		var pair tls.Certificate
		if h.LANIP != "" {
			var e error
			bind, scheme = h.LANIP, "https"
			pair, e = tls.LoadX509KeyPair(h.Cert, h.Key)
			if e != nil {
				return View{}, e
			}
		} else if !strings.HasPrefix(h.Origin, "http://127.0.0.1:") {
			return View{}, errors.New("preview domain required")
		}
		l, e := net.Listen("tcp4", net.JoinHostPort(bind, "0"))
		if e != nil {
			return View{}, e
		}
		if scheme == "https" {
			l = tls.NewListener(l, &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12})
		}
		g.listener = l
		g.host = l.Addr().String()
		g.Origin = scheme + "://" + g.host
	} else {
		g.host = g.ID + "." + h.Domain
		if u, e := url.Parse(h.Origin); e == nil && u.Port() != "" {
			g.host = net.JoinHostPort(g.host, u.Port())
		}
		g.Origin = "https://" + g.host
	}
	g.launch = link.Random(24)
	g.sources = candidates
	g.URL = g.Origin + "/.threadline/launch/" + g.launch
	g.ctx, g.cancel = context.WithCancel(context.Background())
	g.transport = &http.Transport{DisableCompression: true, ResponseHeaderTimeout: 25 * time.Second, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		number, _ := strconv.Atoi(port)
		if source := g.sources[number]; source == "" || source != "manual" && Discover(ctx, root)[number] != source {
			return nil, errors.New("project service changed")
		}
		con, e := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp4", address)
		if e != nil {
			return nil, e
		}
		t := &tracked{con, g}
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.ctx.Err() != nil {
			con.Close()
			return nil, context.Canceled
		}
		g.conns[t] = true
		return t, nil
	}}
	h.grants[g.ID] = g
	g.timer = time.AfterFunc(time.Until(time.Unix(g.Until, 0)), func() { h.Revoke(owner, g.ID) })
	if g.listener != nil {
		g.local = &http.Server{Handler: g, ReadHeaderTimeout: 6 * time.Second, IdleTimeout: 30 * time.Second}
		go g.local.Serve(g.listener)
	}
	return g.View, nil
}
func (g *grant) stop() {
	g.once.Do(func() {
		g.timer.Stop()
		g.cancel()
		if g.local != nil {
			g.local.Close()
			g.listener.Close()
		}
		g.transport.CloseIdleConnections()
		g.mu.Lock()
		defer g.mu.Unlock()
		for c := range g.conns {
			c.Conn.Close()
		}
	})
}
func (h *Hub) Relaunch(owner, id string) (View, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	g := h.grants[id]
	if g == nil || g.owner != owner || g.Public || time.Now().Unix() >= g.Until {
		return View{}, errors.New("unavailable")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.launch = link.Random(24)
	g.URL = g.Origin + "/.threadline/launch/" + g.launch
	return g.View, nil
}
func (h *Hub) Revoke(owner, id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	g := h.grants[id]
	if g == nil || g.owner != owner {
		return false
	}
	delete(h.grants, id)
	g.stop()
	return true
}
func (h *Hub) CloseOwner(owner string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, g := range h.grants {
		if owner == "" || g.owner == owner {
			delete(h.grants, id)
			g.stop()
		}
	}
}
func (h *Hub) Allowed(host string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	g := h.grants[strings.Split(host, ".")[0]]
	// A TLS server name never includes the external HTTPS port. Keep the
	// complete host:port check for actual HTTP requests in grant.ServeHTTP.
	return g != nil && h.Domain != "" && host == g.ID+"."+h.Domain && time.Now().Unix() < g.Until
}
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	g := h.grants[strings.Split(r.Host, ".")[0]]
	h.mu.Unlock()
	if g == nil {
		http.NotFound(w, r)
		return
	}
	g.ServeHTTP(w, r)
}
func (g *grant) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Host != g.host || g.ctx.Err() != nil || time.Now().Unix() >= g.Until {
		http.Error(w, "preview expired", 410)
		return
	}
	secure := strings.HasPrefix(g.Origin, "https://")
	isolated := g.listener == nil
	name := "tl_" + g.ID
	if secure {
		name = "__Host-" + name
	}
	if r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/.threadline/launch/") {
		g.mu.Lock()
		valid := g.launch != "" && r.URL.Path == "/.threadline/launch/"+g.launch
		if valid && !g.Public {
			g.launch = ""
		}
		g.mu.Unlock()
		if !valid {
			http.Error(w, "invalid launch", 403)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: name, Value: g.secret, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, Expires: time.Unix(g.Until, 0)})
		if !g.Public && r.URL.Query().Get("fast") == "1" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			hash := sha256.Sum256([]byte(bootstrap))
			w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'sha256-"+base64.StdEncoding.EncodeToString(hash[:])+"'; worker-src 'self'; frame-ancestors "+g.parent)
			io.WriteString(w, `<!doctype html><meta charset="utf-8"><script>`+bootstrap+`</script>`)
			return
		}
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	cookie, e := r.Cookie(name)
	if e != nil || cookie.Value != g.secret {
		http.Error(w, "preview authorization required", 403)
		return
	}
	if g.fast(w, r) {
		return
	}
	origin := r.Header.Get("Origin")
	if origin != "" && origin != g.Origin || r.Header.Get("Service-Worker") != "" || r.Method == "CONNECT" || r.Method == "TRACE" {
		http.Error(w, "not available", 403)
		return
	}
	if !g.Public {
		w.Header().Set("Content-Security-Policy", "frame-ancestors "+g.parent)
	}
	if r.URL.Path == "/.threadline/pick.js" && !g.Public {
		w.Header().Set("Content-Type", "text/javascript")
		parent, _ := json.Marshal(g.parent)
		fmt.Fprintf(w, "(%s)(%s)", picker, parent)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/.threadline/") {
		http.NotFound(w, r)
		return
	}
	p := g.Root
	if g.API != 0 && (r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/")) {
		p = g.API
	}
	if g.WS != 0 && (r.URL.Path == "/ws" || strings.HasPrefix(r.URL.Path, "/ws/")) {
		p = g.WS
	}
	target := &url.URL{Scheme: "http", Host: addr(p)}
	proxy := httputil.ReverseProxy{Transport: g.transport, FlushInterval: -1, Rewrite: func(q *httputil.ProxyRequest) {
		q.SetURL(target)
		q.Out.Header.Del("Cookie")
		q.Out.Header.Del("Accept-Encoding")
		for _, c := range q.In.Cookies() {
			if isolated && !strings.HasPrefix(c.Name, "tl_") && !strings.HasPrefix(c.Name, "__Host-tl_") {
				q.Out.AddCookie(c)
			}
		}
		if q.In.Header.Get("Origin") == g.Origin {
			q.Out.Header.Set("Origin", "http://"+target.Host)
		}
	}, ModifyResponse: func(res *http.Response) error {
		res.Header.Set("Cache-Control", "no-store")
		cookies := res.Cookies()
		res.Header.Del("Set-Cookie")
		for _, c := range cookies {
			if isolated && c.Domain == "" && !strings.HasPrefix(c.Name, "__Host-tl_") && !strings.HasPrefix(c.Name, "tl_") {
				res.Header.Add("Set-Cookie", c.String())
			}
		}
		if !g.Public && r.Method == "GET" && strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/html") && res.Header.Get("Content-Encoding") == "" && res.StatusCode == 200 {
			// Keep the authenticated page and its selection tool in one response.
			// Some embedded browsers omit the preview cookie on script requests.
			// Where a project specifies CSP, preserve its external script policy.
			script := `<script src="/.threadline/pick.js"></script>`
			if res.Header.Get("Content-Security-Policy") == "" {
				parent, _ := json.Marshal(g.parent)
				script = fmt.Sprintf("<script>(%s)(%s)</script>", picker, parent)
			}
			res.Body = &tail{Reader: io.MultiReader(res.Body, strings.NewReader(script)), Closer: res.Body}
			res.Header.Del("Content-Length")
			res.Header.Del("ETag")
			res.ContentLength = -1
		}
		return nil
	}}
	proxy.ServeHTTP(w, r)
}

type tail struct {
	io.Reader
	io.Closer
}
