package preview

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPrivateAssetScope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		if r.URL.Path == "/redirect.js" {
			w.WriteHeader(302)
		}
		if r.URL.Path == "/auth.js" {
			w.Header().Set("Set-Cookie", "token=x")
		}
		w.Write([]byte("asset"))
	}))
	defer srv.Close()
	hub := &Hub{Origin: "http://127.0.0.1:9011", Ports: []int{srv.Listener.Addr().(*net.TCPAddr).Port}}
	ctx := context.Background()
	v, err := hub.Open(ctx, "device:project", Routes{Root: hub.Ports[0]})
	if err != nil {
		t.Fatal(err)
	}
	defer hub.CloseOwner("")
	for _, path := range []string{"/api/x.js", "/ws/x.js", "//example.invalid/code.js", "/../../a.js", "/.threadline/keys.js", "/redirect.js", "/auth.js", "/index.html", "/%2e%2e/x.js", "https://example.invalid/x.js"} {
		if _, err := hub.Asset(ctx, "device:project", v.ID, path); err == nil {
			t.Fatal(path)
		}
	}
	if _, err := hub.Asset(ctx, "device:other", v.ID, "/file.js"); err == nil {
		t.Fatal("scope")
	}
	if _, err := hub.Asset(ctx, "device:project", v.ID, "/file.js?v=abc"); err != nil {
		t.Fatal(err)
	}
	hub.Revoke("device:project", v.ID)
	if _, err := hub.Asset(ctx, "device:project", v.ID, "/file.js"); err == nil {
		t.Fatal("revoked")
	}
}
