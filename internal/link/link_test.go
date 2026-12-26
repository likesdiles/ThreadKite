package link

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestPairOnceReplayAndRevoke(t *testing.T) {
	s, e := Open(":memory:", "project-a")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	invite, e := s.Invite("Alice", "owner")
	if e != nil {
		t.Fatal(e)
	}
	id, key, _ := strings.Cut(invite, ".")
	seal := func(key, op string) []byte {
		a, _ := box(key)
		b, _ := json.Marshal(Request{Op: op, At: time.Now().Unix(), Body: json.RawMessage(`{"name":"phone"}`)})
		return a.Seal(nil, nil, b, []byte("tl1:request:"+id))
	}
	ctx := context.Background()
	b := seal(key, "claim")
	if _, e = s.serve(ctx, id, b, nil); e != nil {
		t.Fatal(e)
	}
	if _, e = s.serve(ctx, id, seal(key, "claim"), nil); e == nil {
		t.Fatal("claim reuse")
	}
	if e = s.db.QueryRow("select secret from devices where id=?", id).Scan(&key); e != nil {
		t.Fatal(e)
	}
	data := seal(key, "home")
	called := 0
	fn := func(context.Context, Device, string, json.RawMessage) (any, error) {
		called++
		return "private results", nil
	}
	s.scope = "project-b"
	if _, e = s.serve(ctx, id, data, fn); e == nil {
		t.Fatal("scope")
	}
	s.scope = "project-a"
	out, e := s.serve(ctx, id, data, fn)
	if e != nil || strings.Contains(string(out), "private results") {
		t.Fatal("encryption")
	}
	if _, e = s.serve(ctx, id, data, fn); e == nil {
		t.Fatal("replay")
	}
	if e = s.Revoke(id); e != nil {
		t.Fatal(e)
	}
	if _, e = s.serve(ctx, id, seal(key, "home"), fn); e == nil || called != 1 {
		t.Fatal("revocation")
	}
}
