package lan

import (
	"context"
	"errors"
	"net"
	"strconv"
	"time"

	zeroconf "github.com/libp2p/zeroconf/v2"
)

const service = "_threadline._tcp"

// Only advertise on the interface serving LAN TLS. Invitations, workstation
// names, user accounts, certificate material and project names stay private.
func Announce(address string, port int) (func(), error) {
	ip := net.ParseIP(address)
	if !ip.IsPrivate() || ip.To4() == nil {
		return nil, errors.New("private IP required")
	}
	all, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	for _, iface := range all {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagMulticast == 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			v, _, _ := net.ParseCIDR(a.String())
			if !v.Equal(ip) {
				continue
			}
			tag := "threadline-" + strconv.Itoa(int(ip.To4()[2])*256+int(ip.To4()[3])) + "-" + strconv.Itoa(port)
			server, e := zeroconf.RegisterProxy(tag, service, "local.", port, tag, []string{address}, []string{"v=1", "tls=1"}, []net.Interface{iface})
			if e != nil {
				return nil, e
			}
			return server.Shutdown, nil
		}
	}
	return nil, errors.New("multicast interface unavailable")
}

// Results are untrusted address hints, never a certificate trust decision.
func Browse(parent context.Context, show func(string)) error {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	entries := make(chan *zeroconf.ServiceEntry, 16)
	done := make(chan error, 1)
	go func() {
		done <- zeroconf.Browse(ctx, service, "local.", entries, zeroconf.SelectIPTraffic(zeroconf.IPv4))
	}()
	seen := map[string]bool{}
	for {
		select {
		case err := <-done:
			return err
		case item, ok := <-entries:
			if !ok {
				return nil
			}
			if item == nil || item.Port < 1024 || item.Port > 65535 {
				continue
			}
			for _, ip := range item.AddrIPv4 {
				if !ip.IsPrivate() {
					continue
				}
				url := "https://" + net.JoinHostPort(ip.String(), strconv.Itoa(item.Port))
				if !seen[url] {
					show(url)
					seen[url] = true
				}
			}
		}
	}
}
