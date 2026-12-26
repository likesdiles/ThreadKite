package main

import (
	"github.com/pion/stun/v4"
	"net"
	"net/netip"
	"testing"
)

func TestBinding(t *testing.T) {
	c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	go serve(c)
	if err := probe(c.LocalAddr().String()); err != nil {
		t.Fatal(err)
	}
	addr := netip.MustParseAddrPort("192.0.2.1:6000")
	for _, bad := range [][]byte{nil, make([]byte, 580), stun.MustBuild(stun.TransactionID, stun.BindingSuccess).Raw} {
		if response(bad, addr) != nil {
			t.Fatal("unexpected response")
		}
	}
}
