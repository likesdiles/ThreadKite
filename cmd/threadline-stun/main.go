// A standalone binding-only STUN responder. No TURN allocations, alternate
// response destinations, traffic forwarding or client address logs.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/netip"
	"time"

	"github.com/pion/stun/v4"
	"golang.org/x/time/rate"
)

func response(packet []byte, remote netip.AddrPort) []byte {
	if len(packet) < 20 || len(packet) > 512 || !remote.IsValid() || !stun.IsMessage(packet) {
		return nil
	}
	var request stun.Message
	if stun.Decode(packet, &request) != nil || request.Type != stun.BindingRequest || int(request.Length)+20 != len(packet) {
		return nil
	}
	addr := stun.XORMappedAddress{IP: net.IP(remote.Addr().Unmap().AsSlice()), Port: int(remote.Port())}
	reply, e := stun.Build(stun.NewTransactionIDSetter(request.TransactionID), stun.BindingSuccess, &addr, stun.Fingerprint)
	if e != nil {
		return nil
	}
	return reply.Raw
}

func serve(conn *net.UDPConn) error {
	var buf [513]byte
	limiter := rate.NewLimiter(200, 80)
	// Bound the number of remembered addresses even under spoofed traffic.
	counts := map[netip.Addr]int{}
	until := time.Now().Add(time.Second)
	for {
		n, addr, err := conn.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			return err
		}
		if !limiter.Allow() {
			continue
		}
		if time.Now().After(until) {
			clear(counts)
			until = time.Now().Add(time.Second)
		}
		counts[addr.Addr()]++
		if counts[addr.Addr()] > 24 {
			continue
		}
		if data := response(buf[:n], addr); data != nil {
			conn.WriteToUDPAddrPort(data, addr)
		}
	}
}

func probe(target string) error {
	conn, err := net.DialTimeout("udp4", target, 4*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	req := stun.MustBuild(stun.TransactionID, stun.BindingRequest)
	var buf [512]byte
	for range 3 {
		conn.SetDeadline(time.Now().Add(1500 * time.Millisecond))
		if _, err := conn.Write(req.Raw); err != nil {
			return err
		}
		n, err := conn.Read(buf[:])
		if err != nil {
			continue
		}
		var m stun.Message
		var addr stun.XORMappedAddress
		if stun.Decode(buf[:n], &m) == nil && m.Type == stun.BindingSuccess && m.TransactionID == req.TransactionID && addr.GetFrom(&m) == nil && addr.Port > 0 {
			fmt.Println("STUN binding OK")
			return nil
		}
	}
	return errors.New("STUN address check timed out")
}

func main() {
	listen := flag.String("listen", "127.0.0.1:3478", "UDP listening address")
	target := flag.String("check", "", "only verify a STUN binding")
	flag.Parse()
	if *target != "" {
		if e := probe(*target); e != nil {
			log.Fatal(e)
		}
		return
	}
	addr, e := net.ResolveUDPAddr("udp", *listen)
	if e != nil {
		log.Fatal(e)
	}
	c, e := net.ListenUDP("udp", addr)
	if e != nil {
		log.Fatal(e)
	}
	defer c.Close()
	if err := serve(c); err != nil {
		log.Fatal(err)
	}
}
