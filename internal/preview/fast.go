package preview

import (
	"context"
	_ "embed"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

//go:embed asset-worker.js
var assetWorker string

// The private launch response sets its own cookie. Avoid a second script
// fetch before the embedded browser has committed that response. A slow
// registration and the fallback timer must never navigate the frame twice.
const bootstrap = `(async()=>{
  const setup=async()=>{
    await navigator.serviceWorker.register('/.threadline/assets.js',{scope:'/'})
    await navigator.serviceWorker.ready
  }
  try { await Promise.race([setup(),new Promise(done=>setTimeout(done,1500))]) }
  catch {}
  location.replace('/')
})()`

// The only permitted preview worker is immutable agent code. A project can
// neither provide a worker script nor register one from its own assets.
func (g *grant) fast(w http.ResponseWriter, r *http.Request) bool {
	if g.Public || r.Method != "GET" || g.Origin == g.parent {
		return false
	}
	switch r.URL.Path {
	case "/.threadline/assets.js":
		w.Header().Set("Content-Type", "text/javascript")
		w.Header().Set("Service-Worker-Allowed", "/")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; connect-src 'self'")
		io.WriteString(w, assetWorker)
	default:
		return false
	}
	return true
}

func (h *Hub) Asset(ctx context.Context, owner, id, uri string) (any, error) {
	denied := errors.New("preview asset unavailable")
	h.mu.Lock()
	g := h.grants[id]
	h.mu.Unlock()
	if g == nil || g.Public || g.owner != owner || time.Now().Unix() >= g.Until || g.ctx.Err() != nil || len(uri) > 4096 {
		return nil, denied
	}
	u, e := url.ParseRequestURI(uri)
	if e != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(u.Path, "/") || strings.ContainsAny(u.Path, "\\%") || path.Clean(u.Path) != u.Path || strings.HasPrefix(u.Path, "/.") || strings.HasPrefix(u.Path, "/api/") || strings.HasPrefix(u.Path, "/ws/") {
		return nil, denied
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".js", ".mjs", ".css", ".png", ".jpg", ".jpeg", ".webp", ".avif", ".gif", ".woff2", ".woff", ".ico":
	default:
		return nil, denied
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	stop := context.AfterFunc(g.ctx, cancel)
	defer stop()
	u.Scheme = "http"
	u.Host = addr(g.Root)
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, denied
	}
	res, err := g.transport.RoundTrip(req)
	if err != nil {
		return nil, denied
	}
	defer res.Body.Close()
	const limit = 1 << 20
	mime := res.Header.Get("Content-Type")
	if res.StatusCode != 200 || res.ContentLength > limit || res.Header.Get("Content-Encoding") != "" || res.Header.Get("Set-Cookie") != "" || strings.Contains(strings.ToLower(mime), "html") {
		return nil, denied
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(b) > limit || g.ctx.Err() != nil {
		return nil, denied
	}
	return map[string]any{"mime": mime, "data": b}, nil
}
