package link

import "testing"

func TestPeerInterfaces(t *testing.T) {
	for _, name := range []string{"docker0", "br-1e87759905ac", "veth0a2212a"} {
		if peerInterface(name) {
			t.Errorf("included virtual bridge %s", name)
		}
	}
	for _, name := range []string{"br-lan", "en0", "eth0", "utun4", "Wi-Fi", "tailscale0", "bridge0", "br-12"} {
		if !peerInterface(name) {
			t.Errorf("excluded usable interface %s", name)
		}
	}
}
