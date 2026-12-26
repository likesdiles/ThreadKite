package link

import (
	"strings"
	"testing"
)

func TestMemberDevicesAndRevocation(t *testing.T) {
	s, e := Open(":memory:", "p1")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	claim := func(token string) string {
		id, _, _ := strings.Cut(token, ".")
		if _, e := s.claim(Device{ID: id}, "fixture"); e != nil {
			t.Fatal(e)
		}
		return id
	}
	newUser := func(role string) string {
		v, e := s.Invite("Alex", role)
		if e != nil {
			t.Fatal(e)
		}
		return claim(v)
	}
	a, b, c := newUser("owner"), newUser("operator"), newUser("reader")
	me := Device{Role: "owner", ID: a, Member: a}
	extra, e := s.AddDevice(b)
	if e != nil {
		t.Fatal(e)
	}
	other := claim(extra)
	spare, e := s.AddDevice(b)
	if e != nil {
		t.Fatal(e)
	}
	spareID, _, _ := strings.Cut(spare, ".")
	devices, e := s.Devices()
	if e != nil || len(devices) != 4 {
		t.Fatal(e)
	}
	for _, d := range devices {
		if d.ID == other && (d.Role != "operator" || d.Member != b || d.User != "Alex") {
			t.Fatal("inheritance")
		}
	}
	if _, e = s.RevokeMember(me, a); e == nil {
		t.Fatal("self deletion")
	}
	s.scope = "p2"
	if _, e = s.AddDevice(b); e == nil {
		t.Fatal("cross-project join")
	}
	if _, e = s.RevokeMember(me, b); e == nil {
		t.Fatal("cross-project removal")
	}
	s.scope = "p1"
	if e = s.Revoke(b); e != nil {
		t.Fatal(e)
	}
	ids, e := s.RevokeMember(me, b)
	if e != nil || len(ids) != 2 || s.alive(other) || !s.alive(c) || !s.alive(a) {
		t.Fatal("identity isolation", e)
	}
	if _, e = s.claim(Device{ID: spareID}, "late"); e == nil {
		t.Fatal("revoked invite accepted")
	}
}
