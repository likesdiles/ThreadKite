package preview

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestFastLaunchIsSelfContained(t *testing.T) {
	hub := &Hub{Origin: "https://desk.example.test", Domain: "view.example.test", Ports: []int{service(t, "root")}}
	defer hub.CloseOwner("")
	v, err := hub.Open(context.Background(), "owner", Routes{Root: hub.Ports[0]})
	if err != nil {
		t.Fatal(err)
	}
	get := func(url string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		hub.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		return w
	}
	res := get(v.URL + "?fast=1")
	hash := sha256.Sum256([]byte(bootstrap))
	if res.Code != 200 || len(res.Result().Cookies()) != 1 ||
		!strings.Contains(res.Header().Get("Content-Security-Policy"), "'sha256-"+base64.StdEncoding.EncodeToString(hash[:])+"'") ||
		!strings.Contains(res.Body.String(), "<script>"+bootstrap+"</script>") || strings.Count(bootstrap, "location.replace") != 1 {
		t.Fatal("invalid private bootstrap")
	}
	if get(v.URL+"?fast=1").Code != 403 || get(v.Origin+"/.threadline/assets.js").Code != 403 {
		t.Fatal("replay or unpaired worker allowed")
	}
}
