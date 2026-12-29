package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func managedFixture(t *testing.T) (*Managed, string) {
	t.Helper()
	m, err := OpenManaged(filepath.Join(t.TempDir(), "private"), "friends.example.org", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := privateFile(filepath.Join(m.dir, "admin.key"))
	if err != nil {
		t.Fatal(err)
	}
	return m, strings.TrimSpace(string(b))
}
func control(m *Managed, token, body string) *httptest.ResponseRecorder {
	method := "POST"
	if body == "" {
		method = "GET"
	}
	req := httptest.NewRequest(method, "http://127.0.0.1:9081/api/sites", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	m.Admin(w, req)
	return w
}
func credentials(t *testing.T, w *httptest.ResponseRecorder) (string, string) {
	t.Helper()
	lines := strings.Split(w.Body.String(), "\n")
	if w.Code != 200 || len(lines) != 4 || lines[2] != "THREADLINE_MANAGED_SITE=1" {
		t.Fatalf("invalid download (%d)", w.Code)
	}
	host, key := strings.TrimPrefix(lines[0], "DESK_HOST="), strings.TrimPrefix(lines[1], "THREADLINE_RELAY_KEY=")
	if len(key) != 64 || !strings.HasSuffix(host, ".friends.example.org") || !strings.Contains(w.Header().Get("Content-Disposition"), host+".threadline") {
		t.Fatal("invalid credentials")
	}
	return host, key
}
func TestManagedAdmin(t *testing.T) {
	m, token := managedFixture(t)
	for _, request := range [][2]string{{"http://example.org:9081/api/sites", ""}, {"http://localhost:9081/api/sites", "https://untrusted.example.org"}, {"http://localhost:9081/api/sites?token=x", ""}} {
		req := httptest.NewRequest("GET", request[0], nil)
		req.Header.Set("Origin", request[1])
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		m.Admin(w, req)
		if w.Code != 403 {
			t.Fatal("admin origin or host")
		}
	}
	create := `{"action":"create","name":"Alice"}`
	if control(m, "", create).Code != 401 || control(m, "wrong", "").Code != 401 {
		t.Fatal("admin auth")
	}
	for _, bad := range []string{create + create, `{"action":"create","name":" "}`, `{"action":"create","name":"a","key":"bad"}`, strings.Repeat(" ", 2049) + create} {
		if control(m, token, bad).Code != 400 {
			t.Fatal("bad request")
		}
	}
	var wg sync.WaitGroup
	results := make(chan *httptest.ResponseRecorder, 8)
	for range cap(results) {
		wg.Go(func() { results <- control(m, token, create) })
	}
	wg.Wait()
	close(results)
	successes := 0
	for w := range results {
		if w.Code == 409 {
			continue
		}
		_, key := credentials(t, w)
		successes++
		raw, err := privateFile(filepath.Join(m.dir, "sites.json"))
		if err != nil || strings.Contains(string(raw), key) || strings.Contains(string(raw), token) || !strings.Contains(string(raw), digest(key)) {
			t.Fatal("registry must store only key digests")
		}
		list := control(m, token, "")
		if list.Code != 200 || strings.Contains(list.Body.String(), "digest") || strings.Contains(list.Body.String(), key) || list.Header().Get("Cache-Control") != "no-store" || control(m, key, "").Code != 401 {
			t.Fatal("credential isolation")
		}
	}
	if successes != 1 {
		t.Fatal("concurrent create")
	}
	if _, err := OpenManaged(m.dir, "other.example.org", ""); err == nil {
		t.Fatal("domain mismatch")
	}
	if err := os.WriteFile(filepath.Join(m.dir, "sites.json"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenManaged(m.dir, m.domain, ""); err == nil {
		t.Fatal("corrupt registry accepted")
	}
}

func TestManagedIsolation(t *testing.T) {
	m, token := managedFixture(t)
	a, ka := credentials(t, control(m, token, `{"action":"create","name":"A"}`))
	b, kb := credentials(t, control(m, token, `{"action":"create","name":"B"}`))
	if a == b || ka == kb {
		t.Fatal("shared credentials")
	}
	edge := httptest.NewTLSServer(m)
	defer edge.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cfg := edge.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	cfg.ServerName = "127.0.0.1"
	d := websocket.Dialer{TLSClientConfig: cfg, HandshakeTimeout: 3 * time.Second, NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", edge.Listener.Addr().String())
	}}
	start := func(host, key string) chan error {
		done := make(chan error, 1)
		m.mu.RLock()
		hub := m.hubs[host]
		m.mu.RUnlock()
		if hub == nil {
			t.Fatal("missing managed hub")
		}
		go func() {
			done <- connect(ctx, "https://"+host, key, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Host != host || r.Header.Get("Authorization")+r.Header.Get("Cookie")+r.Header.Get(InventoryHeader) != "" {
					http.Error(w, "leak", 500)
					return
				}
				w.Header().Set("Set-Cookie", "shared=yes; Domain=friends.example.org")
				io.WriteString(w, host)
			}), d, nil)
		}()
		// The client can finish the WebSocket handshake before the hub
		// registers the session. Wait for the same state ServeHTTP reads.
		timeout := time.NewTimer(4 * time.Second)
		defer timeout.Stop()
		tick := time.NewTicker(5 * time.Millisecond)
		defer tick.Stop()
		for {
			hub.mu.RLock()
			online := hub.active != nil
			hub.mu.RUnlock()
			if online {
				return done
			}
			select {
			case err := <-done:
				t.Fatal(err)
			case <-timeout.C:
				t.Fatal("agent timeout")
			case <-tick.C:
			}
		}
	}
	check := func(host, url, key, origin string, code int) {
		t.Helper()
		req, _ := http.NewRequest("GET", edge.URL+url, nil)
		req.Host = host
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Cookie", "user=x")
		req.Header.Set(InventoryHeader, "fake")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := edge.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != code || res.Header.Get("Set-Cookie") != "" || code == 200 && url == "/" && string(body) != host {
			t.Fatalf("unexpected response for %s: got %d want %d", url, res.StatusCode, code)
		}
	}
	waitClosed := func(done chan error) {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("agent still connected")
		}
	}
	op := func(action string, rev int, code int) *httptest.ResponseRecorder {
		t.Helper()
		w := control(m, token, fmt.Sprintf(`{"action":%q,"revision":%d,"host":%q}`, action, rev, a))
		if w.Code != code {
			t.Fatalf("%s: got %d", action, w.Code)
		}
		return w
	}
	check("unknown.example.org", "/", token, "", 403)
	check(a, "/api/sites", token, "", 404)
	check(a, path, kb, "", 403)
	check(a, "/.threadline/tls?domain="+a, "", "", 200)
	first := start(a, ka)
	start(b, kb)
	check(a, path, ka, "", 409)
	check(a, "/", token, "https://"+b, 403)
	check(a, "/", token, "https://"+a, 200)
	check(b, "/", token, "", 200)
	var list struct{ Sites []site }
	if json.Unmarshal(control(m, token, "").Body.Bytes(), &list) != nil || len(list.Sites) != 2 || !list.Sites[0].Online || !list.Sites[1].Online {
		t.Fatal("connection statuses")
	}
	dir := m.dir
	m.dir = filepath.Join(dir, "missing")
	op("disable", 1, 500)
	m.dir = dir
	check(a, "/", token, "", 200)
	op("disable", 1, 204)
	waitClosed(first)
	check(a, "/", ka, "", 403)
	check(a, path, ka, "", 403)
	check(b, "/.threadline/tls?domain="+a, "", "", 403)
	check(b, "/", token, "", 200)
	copy, err := OpenManaged(m.dir, m.domain, "")
	if err != nil || copy.hubs[a] != nil || copy.hubs[b] == nil || copy.sites[a].Enabled || control(copy, token, "").Code != 200 {
		t.Fatal("restart lost disabled state")
	}
	op("enable", 1, 409)

	op("enable", 2, 204)
	second := start(a, ka)
	host, key := credentials(t, op("rotate", 3, 200))
	waitClosed(second)
	if host != a || key == ka {
		t.Fatal("rotation")
	}
	check(a, path, ka, "", 403)
	start(a, key)
	check(a, "/", token, "", 200)
	check(b, "/", token, "", 200)
	op("disable", 4, 204)
	_, replacement := credentials(t, op("rotate", 5, 200))
	check(a, path, replacement, "", 403)
	op("enable", 6, 204)
	check(a, path, key, "", 403)
	start(a, replacement)
	check(a, "/", token, "", 200)
}

func TestManagedCertificateHosts(t *testing.T) {
	m, token := managedFixture(t)
	file := filepath.Join(m.dir, "hosts")
	a := "u-" + strings.Repeat("1", 24) + "." + m.domain
	b := "u-" + strings.Repeat("2", 24) + "." + m.domain
	load := func(value string, ok bool) *Managed {
		t.Helper()
		if err := os.WriteFile(file, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := OpenManaged(m.dir, m.domain, file)
		if (err == nil) != ok {
			t.Fatalf("unexpected host list validation: %v", err)
		}
		return got
	}
	for _, invalid := range []string{"", a + "\n" + a, a + ".bad", "not-a-site." + m.domain} {
		load(invalid, false)
	}
	m = load(a+"\n"+b+"\n", true)
	first, _ := credentials(t, control(m, token, `{"action":"create","name":"one"}`))
	if first != a || m.capacity() != 2 {
		t.Fatal("wrong allocation")
	}
	if control(m, token, fmt.Sprintf(`{"action":"disable","host":%q,"revision":1}`, a)).Code != 204 {
		t.Fatal("disable")
	}
	load(b, false)
	m = load(b+"\n"+a, true)
	second, _ := credentials(t, control(m, token, `{"action":"create","name":"two"}`))
	if second != b || control(m, token, `{"action":"create","name":"three"}`).Code != 409 {
		t.Fatal("reused site or exceeded certificate")
	}
}

func TestManagedDelete(t *testing.T) {
	m, token := managedFixture(t)
	hosts := filepath.Join(m.dir, "hosts")
	a := "u-" + strings.Repeat("a", 24) + "." + m.domain
	b := "u-" + strings.Repeat("b", 24) + "." + m.domain
	c := "u-" + strings.Repeat("c", 24) + "." + m.domain
	if err := os.WriteFile(hosts, []byte(a+"\n"+b+"\n"+c+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	restart := func() {
		t.Helper()
		fresh, err := OpenManaged(m.dir, m.domain, hosts)
		if err != nil {
			t.Fatal(err)
		}
		m = fresh
	}
	restart()
	create := `{"action":"create","name":"deletion candidate"}`
	_, key := credentials(t, control(m, token, create))
	_, other := credentials(t, control(m, token, `{"action":"create","name":"stay"}`))
	op := func(action string, rev int) string {
		return fmt.Sprintf(`{"action":%q,"host":%q,"revision":%d}`, action, a, rev)
	}
	if control(m, token, op("delete", 1)).Code != 409 {
		t.Fatal("enabled deletion")
	}
	if control(m, token, op("disable", 1)).Code != 204 {
		t.Fatal("disable failed")
	}
	restart() // read the previous release's array format
	del := op("delete", 2)
	if control(m, key, del).Code != 401 || control(m, token, op("delete", 1)).Code != 409 {
		t.Fatal("auth or stale revision")
	}
	dir := m.dir
	m.dir = filepath.Join(dir, "missing")
	if control(m, token, del).Code != 500 || m.sites[a].Digest != digest(key) || len(m.retired) != 0 {
		t.Fatal("failed delete changed state")
	}
	m.dir = dir
	sibling := m.hubs[b]
	responses := make(chan int, 2)
	for range 2 {
		go func() { responses <- control(m, token, del).Code }()
	}
	first, second := <-responses, <-responses
	if !(first == 204 && second == 409 || first == 409 && second == 204) {
		t.Fatalf("concurrent delete codes %d %d", first, second)
	}
	if sibling == nil || m.hubs[b] != sibling || m.hubs[a] != nil || len(m.sites) != 1 {
		t.Fatal("sibling affected")
	}
	data, err := privateFile(filepath.Join(dir, "sites.json"))
	if err != nil || strings.Contains(string(data), a) || strings.Contains(string(data), digest(key)) || strings.Contains(string(data), "deletion candidate") {
		t.Fatal("retained deleted user")
	}
	restart()
	if !m.hubs[b].authorized("Bearer "+other) || control(m, token, op("enable", 2)).Code != 409 {
		t.Fatal("restart lost isolation")
	}
	req := httptest.NewRequest("GET", "https://"+a+path, nil)
	req.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal("old key still routable")
	}
	again, newKey := credentials(t, control(m, token, create))
	if again != c || newKey == key || m.hubs[c].authorized("Bearer "+key) || m.capacity() != 2 {
		t.Fatal("deleted origin or credentials reused")
	}
	restart()
	if control(m, token, del).Code != 409 || len(m.sites) != 2 || m.capacity() != 2 || control(m, token, `{"action":"create","name":"over"}`).Code != 409 {
		t.Fatal("retired origin reallocated")
	}
}

func TestManagedDeleteFinalUser(t *testing.T) {
	m, token := managedFixture(t)
	host, _ := credentials(t, control(m, token, `{"action":"create","name":"last"}`))
	for i, op := range []string{"disable", "delete"} {
		if control(m, token, fmt.Sprintf(`{"action":%q,"host":%q,"revision":%d}`, op, host, i+1)).Code != 204 {
			t.Fatal(op)
		}
	}
	fresh, err := OpenManaged(m.dir, m.domain, "")
	if err != nil || len(fresh.sites) != 0 || !strings.Contains(control(fresh, token, "").Body.String(), `"sites":[]`) {
		t.Fatal("empty registry failed to reopen")
	}
}
