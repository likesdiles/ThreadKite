package preview

import (
	"context"
	"github.com/gorilla/websocket"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"threadline/internal/link"
	"time"
)

func service(t *testing.T, name string) int {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws" && websocket.IsWebSocketUpgrade(r) {
			up := websocket.Upgrader{}
			ws, e := up.Upgrade(w, r, nil)
			if e != nil {
				return
			}
			defer ws.Close()
			for {
				k, _, err := ws.ReadMessage()
				if err != nil {
					return
				}
				if ws.WriteMessage(k, []byte(name)) != nil {
					return
				}
			}
		}
		if r.URL.Path == "/csp" {
			w.Header().Set("Content-Security-Policy", "script-src 'self'")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, name+r.URL.Path+" "+r.Header.Get("Cookie"))
	}))
	t.Cleanup(server.Close)
	return server.Listener.Addr().(*net.TCPAddr).Port
}

func TestPrivateRoutesAndRevocation(t *testing.T) {
	root, api, live := service(t, "ui"), service(t, "backend"), service(t, "live")
	h := &Hub{Origin: "http://127.0.0.1:8300", Ports: []int{root, api, live}}
	defer h.CloseOwner("")
	ctx := context.Background()
	for _, r := range []Routes{{Root: root, Public: true}, {Root: 22}, {Root: root, API: 80}, {Root: root, WS: 989}} {
		if _, e := h.Open(ctx, "alice", r); e == nil {
			t.Fatal("forbidden route")
		}
	}
	v, e := h.Open(ctx, "alice", Routes{Root: root, API: api, WS: live})
	if e != nil {
		t.Fatal(e)
	}
	if delta := v.Until - time.Now().Unix(); delta < 17998 || delta > 18000 {
		t.Fatal(delta)
	}
	_, other := h.List(ctx, "bob")
	if len(other) > 0 || h.Revoke("bob", v.ID) {
		t.Fatal("wrong owner")
	}
	client := http.Client{Timeout: time.Second * 3, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request := func(addr string, code int, c *http.Cookie) (string, []*http.Cookie) {
		t.Helper()
		r, _ := http.NewRequest("GET", addr, nil)
		if c != nil {
			r.AddCookie(c)
		}
		res, e := client.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if res.StatusCode != code {
			t.Fatalf("%d expected %d", res.StatusCode, code)
		}
		b, _ := io.ReadAll(res.Body)
		return string(b), res.Cookies()
	}
	request(v.Origin+"/", 403, nil)
	_, cookies := request(v.URL, 303, nil)
	if len(cookies) != 1 || !cookies[0].HttpOnly {
		t.Fatal("session missing")
	}
	request(v.URL, 403, nil)
	if _, e := h.Relaunch("bob", v.ID); e == nil {
		t.Fatal("foreign private launch")
	}
	renewed, e := h.Relaunch("alice", v.ID)
	if e != nil || renewed.URL == v.URL || renewed.Until != v.Until {
		t.Fatal("invalid renewed URL")
	}
	request(renewed.URL, 303, nil)
	c := cookies[0]
	for path, prefix := range map[string]string{"/": "ui/", "/api/orders": "backend/api/orders", "/api2": "ui/api2"} {
		b, _ := request(v.Origin+path, 200, c)
		if !strings.HasPrefix(b, prefix) || strings.Contains(b, c.Value) || !strings.Contains(b, "threadline-element") || !strings.Contains(b, h.Origin) {
			t.Fatal("bad routing, cookie, or injection")
		}
	}
	body, _ := request(v.Origin+"/csp", 200, c)
	if !strings.Contains(body, "/.threadline/pick.js") || strings.Contains(body, "threadline-element") {
		t.Fatal("CSP script policy changed")
	}
	request(v.Origin+"/.threadline/pick.js", 403, nil)
	ws, _, e := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(v.Origin, "http")+"/ws", http.Header{"Cookie": {c.Name + "=" + c.Value}, "Origin": {v.Origin}})
	if e != nil {
		t.Fatal(e)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	if e = ws.WriteMessage(websocket.TextMessage, []byte("ping")); e != nil {
		t.Fatal(e)
	}
	_, b, e := ws.ReadMessage()
	if string(b) != "live" || e != nil {
		t.Fatal("websocket upgrade", e)
	}
	if !h.Revoke("alice", v.ID) {
		t.Fatal("revoke failed")
	}
	if _, _, e = ws.ReadMessage(); e == nil || strings.Contains(e.Error(), "timeout") {
		t.Fatal("active socket not closed", e)
	}
}

func TestAllowSNIWithCustomPort(t *testing.T) {
	root := service(t, "public")
	h := &Hub{Origin: "https://desk.example.org:9443", Domain: "web.example.org", Ports: []int{root}}
	defer h.CloseOwner("")
	v, err := h.Open(context.Background(), "alice", Routes{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(v.URL)
	if u.Port() != "9443" || !h.Allowed(u.Hostname()) || h.Allowed(u.Host) || h.Allowed("invalid."+h.Domain) {
		t.Fatal("unexpected TLS server name")
	}
	if !h.Revoke("alice", v.ID) || h.Allowed(u.Hostname()) {
		t.Fatal("revoked TLS name")
	}
}

func TestPublicHostIsolationAndExpiry(t *testing.T) {
	root := service(t, "public")
	h := &Hub{Origin: "https://desk.example.org", Domain: "web.example.org", Ports: []int{root}}
	defer h.CloseOwner("")
	v, e := h.Open(context.Background(), "alice", Routes{Root: root, Public: true})
	if e != nil {
		t.Fatal(e)
	}
	u, _ := url.Parse(v.URL)
	if !h.Allowed(u.Host) || h.Allowed("bogus."+h.Domain) || h.Allowed(u.Host+".example") {
		t.Fatal("TLS allowlist")
	}
	get := func(address string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", address, nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	c := get(v.URL, nil).Result().Cookies()[0]
	if !c.HttpOnly || !c.Secure || !strings.HasPrefix(c.Name, "__Host-") {
		t.Fatal("cookie scope")
	}
	res := get(v.Origin+"/", c)
	if res.Code != 200 || res.Body.String() != "public/ " {
		t.Fatal("public body changed")
	}
	if strings.Contains(get(v.Origin+"/.threadline/pick.js", c).Body.String(), "threadline-element") {
		t.Fatal("public picker")
	}
	if get(v.Origin+".example/", c).Code == 200 {
		t.Fatal("host check")
	}
	h.grants[v.ID].Until = time.Now().Unix() - 1
	if get(v.Origin+"/", c).Code != 410 || h.Allowed(u.Host) {
		t.Fatal("expired grant")
	}
	h.CloseOwner("alice")
	if get(v.URL, nil).Code != 404 {
		t.Fatal("grant still active")
	}
}

func TestLabCertificateLabels(t *testing.T) {
	root := service(t, "lab")
	h := &Hub{Origin: "https://desk.example.org", Domain: "view.example.org", Ports: []int{root}}
	a, b := strings.Repeat("a", 32), strings.Repeat("b", 32)
	for _, bad := range []string{"", a + "," + a, "foo.example.org", strings.ToUpper(b)} {
		if h.UseCertificateNames(bad, nil) == nil {
			t.Fatal("malformed name accepted")
		}
	}
	if err := h.UseCertificateNames(a+","+b, nil); err != nil {
		t.Fatal(err)
	}
	defer h.CloseOwner("")
	for _, label := range []string{a, b} {
		v, err := h.Open(context.Background(), "owner", Routes{Root: root})
		if err != nil || v.Origin != "https://"+label+"."+h.Domain {
			t.Fatal("wrong HTTPS hostname")
		}
		u, err := url.Parse(v.URL)
		if err != nil || len(u.Path) != len("/.threadline/launch/")+48 {
			t.Fatal("missing independent credential")
		}
		if !h.Revoke("owner", v.ID) {
			t.Fatal("revoke")
		}
	}
	if _, err := h.Open(context.Background(), "owner", Routes{Root: root}); err == nil {
		t.Fatal("reused a demo origin")
	}
}

func TestCertificateNamesSurviveProjectChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device.sqlite")
	port := service(t, "private")
	a, b := strings.Repeat("a", 32), strings.Repeat("b", 32)
	for i, want := range []string{a, b, ""} {
		db, err := link.Open(path, string(rune('a'+i)))
		if err != nil {
			t.Fatal(err)
		}
		h := &Hub{Origin: "https://desk.example.org", Domain: "view.example.org", Ports: []int{port}}
		if err := h.UseCertificateNames(a+","+b, db.ReservePreviewHost); err != nil {
			t.Fatal(err)
		}
		v, err := h.Open(context.Background(), "phone", Routes{Root: port, Public: i == 1})
		if (want == "") != (err != nil) || v.ID != want {
			t.Fatalf("unexpected host allocation %d: %v", i, err)
		}
		h.CloseOwner("")
		if err := db.Reset(); err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
}
