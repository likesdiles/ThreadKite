package relay

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFleetIsolation(t *testing.T) {
	dir := t.TempDir()
	add := func(label, group string) string {
		key := strings.Repeat(label, 32)
		config := fmt.Sprintf("%s.desk.example %s.view.example %s %x\n", label, label, group, sha256.Sum256([]byte(key)))
		if e := os.WriteFile(filepath.Join(dir, label+".route"), []byte(config), 0600); e != nil {
			t.Fatal(e)
		}
		return key
	}
	a := add("one", "mine")
	b := add("two", "mine")
	add("three", "other")
	if _, err := ReadRoutes(dir, "one.desk.example", b); err == nil {
		t.Fatal("accepted mismatched primary key")
	}
	handler, err := ReadRoutes(dir, "one.desk.example", a)
	if err != nil {
		t.Fatal(err)
	}
	send := func(host, path, key string, code int) *http.Request {
		t.Helper()
		req := httptest.NewRequest("GET", "https://"+host+path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set(InventoryHeader, "forged")
		record := httptest.NewRecorder()
		handler.ServeHTTP(record, req)
		if record.Code != code {
			t.Fatalf("%s: expected %d, got %d", path, code, record.Code)
		}
		return req
	}
	send("one.desk.example", path, b, 403)
	send(strings.Repeat("a", 32)+".one.view.example", path, a, 403)
	send("relay:8080", "/.threadline/tls?domain=two.desk.example", "", 200)
	send("relay:8080", "/.threadline/tls?domain=unknown.example", "", 403)
	send("unknown.example", "/", "", 403)
	r := send("one.desk.example", "/api/link/id", "", 503)
	if r.Header.Get(InventoryHeader) != `[{"host":"two.desk.example","online":false}]` {
		t.Fatal("foreign visibility group leaked")
	}
	if send("three.desk.example", "/api/link/id", "", 503).Header.Get(InventoryHeader) != "[]" {
		t.Fatal("foreign peers visible")
	}
	if err = os.WriteFile(filepath.Join(dir, "bad.route"), []byte(fmt.Sprintf("bad.desk.example one.view.example other %x", sha256.Sum256([]byte("bad")))), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadRoutes(dir, "one.desk.example", a); err == nil {
		t.Fatal("accepted duplicate preview domain")
	}
}
