package link

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Only these built-in integrations have a fixed destination. In particular,
// never send a user-supplied SMTP or webhook host to the fallback resolver.
var officialHosts = map[string]string{
	"dingtalk":   "oapi.dingtalk.com",
	"feishu":     "open.feishu.cn",
	"wecom":      "qyapi.weixin.qq.com",
	"pushplus":   "www.pushplus.plus",
	"serverchan": "sctapi.ftqq.com",
	"bark":       "api.day.app",
	"telegram":   "api.telegram.org",
}

var (
	fakeIPRange      = netip.MustParsePrefix("198.18.0.0/15")
	errChannelFakeIP = errors.New("notification destination returned a synthetic IP")
	errChannelDNS    = errors.New("notification fallback DNS unavailable")
)

type channelLookup func(context.Context, string) ([]netip.Addr, error)

// A synthetic address is only a trigger to resolve again, never a dial target.
// Require a uniform answer set and recheck the entire fallback answer.
func channelAddresses(ctx context.Context, ips []netip.Addr, officialHost string, lookup channelLookup) ([]netip.Addr, error) {
	if len(ips) == 0 {
		return nil, privateEndpoint
	}
	synthetic := 0
	for _, ip := range ips {
		if fakeIPRange.Contains(ip.Unmap()) {
			synthetic++
		} else if !publicChannelIP(ip) {
			return nil, privateEndpoint
		}
	}
	if synthetic == 0 {
		return ips, nil
	}
	if synthetic != len(ips) {
		return nil, privateEndpoint
	}
	if officialHost == "" {
		return nil, errChannelFakeIP
	}
	resolved, err := lookup(ctx, officialHost)
	if err != nil || len(resolved) == 0 {
		return nil, errChannelDNS
	}
	for _, ip := range resolved {
		if !publicChannelIP(ip) {
			return nil, privateEndpoint
		}
	}
	return resolved, nil
}

// Bootstrap the resolver without another system DNS query. The HTTPS origin
// determines the TLS server name. Never forward a channel URL, headers or body.
var channelDNSClient = &http.Client{
	Timeout:       3 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != "dns.alidns.com:443" {
				return nil, errChannelDNS
			}
			d := net.Dialer{Timeout: time.Second}
			for _, ip := range []string{"223.5.5.5:443", "223.6.6.6:443"} {
				if c, err := d.DialContext(ctx, network, ip); err == nil {
					return c, nil
				}
			}
			return nil, errChannelDNS
		},
		MaxIdleConns: 2, MaxConnsPerHost: 4, IdleConnTimeout: 45 * time.Second,
		TLSHandshakeTimeout: 2 * time.Second, MaxResponseHeaderBytes: 8192, DisableCompression: true,
	},
}

func resolveOfficialChannel(ctx context.Context, host string) ([]netip.Addr, error) {
	return queryChannelDNS(ctx, channelDNSClient, host)
}

func queryChannelDNS(ctx context.Context, client *http.Client, host string) ([]netip.Addr, error) {
	target := "https://dns.alidns.com/resolve?name=" + url.QueryEscape(host) + "&type=A"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errChannelDNS
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errChannelDNS
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errChannelDNS
	}
	const limit = 16 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil, errChannelDNS
	}
	type record struct {
		Name, Data string
		Type       int
	}
	var msg struct {
		Status   *int
		TC       bool
		Question record
		Answer   []record
	}
	if json.Unmarshal(data, &msg) != nil || msg.Status == nil || *msg.Status != 0 || msg.TC ||
		msg.Question.Type != 1 || !strings.EqualFold(msg.Question.Name, host+".") {
		return nil, errChannelDNS
	}
	// Accept A records for the requested name or the end of its CNAME chain.
	aliases := make(map[string]string)
	for _, rr := range msg.Answer {
		if rr.Type == 5 {
			aliases[strings.ToLower(rr.Name)] = strings.ToLower(rr.Data)
		}
	}
	name := host + "."
	for hops := 0; aliases[name] != ""; hops++ {
		if hops >= 16 {
			return nil, errChannelDNS
		}
		name = aliases[name]
	}
	var ips []netip.Addr
	for _, rr := range msg.Answer {
		if rr.Type != 1 {
			continue
		}
		ip, err := netip.ParseAddr(rr.Data)
		if err != nil || !ip.Is4() || !strings.EqualFold(rr.Name, name) {
			return nil, errChannelDNS
		}
		ips = append(ips, ip)
	}
	if len(ips) == 0 {
		return nil, errChannelDNS
	}
	return ips, nil
}
