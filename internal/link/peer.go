package link

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

// ICE signaling goes through the enrolled device's encrypted link. DTLS
// carries the same request envelopes, including replay and revocation checks.
type Peers struct {
	STUN   string
	mu     sync.Mutex
	active map[*webrtc.PeerConnection]string
	closed bool
}

func (p *Peers) Close() {
	p.mu.Lock()
	p.closed = true
	all := p.active
	p.active = nil
	p.mu.Unlock()
	for pc := range all {
		pc.Close()
	}
}

var peerError = errors.New("direct connection unavailable")

// Docker bridges are local to the host. On a busy workstation they add
// dozens of unreachable ICE pairs and disclose unrelated subnet addresses.
// Keep physical, VPN, container eth0 and user-named LAN bridges eligible.
var dockerBridge = regexp.MustCompile(`^(docker[0-9]+|br-[a-f0-9]{12}|veth[a-f0-9]{7,})$`)

func peerInterface(name string) bool { return !dockerBridge.MatchString(name) }

const frameSize = 16 << 10
const maxPeerWire = 3 << 20

func (p *Peers) Answer(ctx context.Context, s *Store, d Device, offer string, fn Process) (string, error) {
	if d.Role != "owner" || !s.Active(d.ID) {
		return "", Denied
	}
	if len(offer) > 64<<10 || strings.Count(offer, "m=application ") != 1 || strings.Contains(offer, "m=audio ") || strings.Contains(offer, "m=video ") || strings.Count(offer, "a=candidate:") > 64 {
		return "", peerError
	}
	var settings webrtc.SettingEngine
	settings.SetInterfaceFilter(peerInterface)
	settings.SetSTUNGatherTimeout(1500 * time.Millisecond)
	settings.SetICETimeouts(6*time.Second, 15*time.Second, 2*time.Second)
	settings.SetRemoteIPFilter(func(ip net.IP) bool { return ip.IsGlobalUnicast() })
	cfg := webrtc.Configuration{}
	if p.STUN != "" {
		cfg.ICEServers = []webrtc.ICEServer{{URLs: []string{p.STUN}}}
	}
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(settings)).NewPeerConnection(cfg)
	if err != nil {
		return "", peerError
	}
	p.mu.Lock()
	if p.active == nil {
		p.active = make(map[*webrtc.PeerConnection]string)
	}
	count := 0
	for _, device := range p.active {
		if device == d.ID {
			count++
		}
	}
	if p.closed || len(p.active) >= 16 || count >= 3 {
		p.mu.Unlock()
		pc.Close()
		return "", peerError
	}
	p.active[pc] = d.ID
	p.mu.Unlock()
	life, cancel := context.WithCancel(context.Background())
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			p.mu.Lock()
			delete(p.active, pc)
			p.mu.Unlock()
			go pc.Close()
		})
	}
	var opened atomic.Bool
	var last atomic.Int64
	last.Store(time.Now().Unix())
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-life.Done():
				return
			case now := <-ticker.C:
				if !opened.Load() || now.Unix()-last.Load() > 300 || !s.Active(d.ID) {
					stop()
					return
				}
			}
		}
	}()
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateFailed || state == webrtc.PeerConnectionStateClosed {
			stop()
		}
	})
	var claimed atomic.Bool
	pc.OnDataChannel(func(ch *webrtc.DataChannel) {
		if ch.Label() != "threadline-v1" || !ch.Ordered() || claimed.Swap(true) {
			stop()
			return
		}
		ch.OnClose(stop)
		ch.OnOpen(func() {
			opened.Store(true)
			kind := "p2p"
			pair, e := pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair()
			if e == nil && pair != nil && pair.Local.Typ == webrtc.ICECandidateTypeHost &&
				net.ParseIP(pair.Remote.Address).IsPrivate() {
				kind = "lan"
			}
			if ch.SendText(kind) != nil {
				stop()
			}
		})
		var input []byte
		ch.OnMessage(func(m webrtc.DataChannelMessage) {
			if m.IsString || len(m.Data) < 2 || len(m.Data) > frameSize || m.Data[0] > 1 || len(input)+len(m.Data)-1 > maxPeerWire {
				stop()
				return
			}
			input = append(input, m.Data[1:]...)
			if m.Data[0] == 0 {
				return
			}
			last.Store(time.Now().Unix())
			ctx, end := context.WithTimeout(life, 12*time.Second)
			defer end()
			out, e := s.serve(ctx, d.ID, input, func(ctx context.Context, dev Device, op string, body json.RawMessage) (any, error) {
				if dev.Role != "owner" {
					return nil, Denied
				}
				switch op {
				case "file.download", "image.chunk", "upload.chunk", "upload.status", "preview.asset", "overview", "list", "files", "connection.health":
					return fn(ctx, dev, op, body)
				}
				return nil, Denied
			})
			input = nil
			if e != nil || len(out) > maxPeerWire {
				stop()
				return
			}
			for len(out) > 0 {
				n := min(frameSize-1, len(out))
				frame := make([]byte, n+1)
				if n == len(out) {
					frame[0] = 1
				}
				copy(frame[1:], out[:n])
				if ch.BufferedAmount() > 4<<20 || ch.Send(frame) != nil {
					stop()
					return
				}
				out = out[n:]
			}
		})
	})
	if pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}) != nil {
		stop()
		return "", peerError
	}
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		stop()
		return "", peerError
	}
	ready := webrtc.GatheringCompletePromise(pc)
	if pc.SetLocalDescription(answer) != nil {
		stop()
		return "", peerError
	}
	select {
	case <-ctx.Done():
		stop()
		return "", peerError
	case <-life.Done():
		return "", peerError
	case <-ready:
	}
	desc := pc.LocalDescription()
	if desc == nil {
		stop()
		return "", peerError
	}
	return desc.SDP, nil
}
