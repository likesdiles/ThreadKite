package link

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestChannelAddressPolicy(t *testing.T) {
	ip := netip.MustParseAddr
	fake := ip("198.18.3.183")
	fakes := []netip.Addr{fake, ip("::ffff:198.19.0.22")}
	public := []netip.Addr{ip("1.1.1.1")}
	host := officialHosts["dingtalk"]
	for _, v := range []struct {
		name, host     string
		system, backup []netip.Addr
		called         bool
		want           error
	}{
		{"direct", host, public, nil, false, nil},
		{"custom direct", "", public, nil, false, nil},
		{"empty", host, nil, nil, false, privateEndpoint},
		{"proxy", host, fakes, public, true, nil},
		{"custom proxy", "", fakes, public, false, errChannelFakeIP},
		{"mixed", host, []netip.Addr{fake, public[0]}, nil, false, privateEndpoint},
		{"mixed private", host, []netip.Addr{fake, ip("192.168.1.3")}, nil, false, privateEndpoint},
		{"loopback", host, []netip.Addr{ip("::1")}, nil, false, privateEndpoint},
		{"empty backup", host, fakes, nil, true, errChannelDNS},
		{"another fake", host, fakes, fakes, true, privateEndpoint},
		{"mixed backup", host, fakes, []netip.Addr{public[0], ip("10.0.0.1")}, true, privateEndpoint},
		{"reserved backup", host, fakes, []netip.Addr{ip("169.254.169.254")}, true, privateEndpoint},
	} {
		t.Run(v.name, func(t *testing.T) {
			calls := 0
			ips, err := channelAddresses(t.Context(), v.system, v.host, func(ctx context.Context, h string) ([]netip.Addr, error) {
				calls++
				if h != host {
					t.Fatal("unexpected DNS name")
				}
				return v.backup, nil
			})
			if err != v.want || (calls == 1) != v.called || calls > 1 || err == nil && !slices.Equal(ips, public) || err != nil && len(ips) > 0 {
				t.Fatal(ips, err, calls)
			}
		})
	}
	for e, code := range map[error]string{errChannelDNS: "fakeip_dns", errChannelFakeIP: "fakeip", privateEndpoint: "blocked"} {
		if channelNetworkError(errors.Join(e, errors.New("not for display"))) != code {
			t.Fatal(code)
		}
	}
}

func TestOfficialTransportIsolation(t *testing.T) {
	if len(officialTransports) != 7 {
		t.Fatal("review fixed destinations")
	}
	for _, k := range []string{"smtp", "ntfy", "gotify", "webhook"} {
		if officialTransports[k] != nil {
			t.Fatal(k)
		}
	}
	for k, h := range officialHosts {
		tr := officialTransports[k]
		if tr == nil || tr == channelTransport || tr.Proxy != nil {
			t.Fatal(k)
		}
		for _, address := range []string{"other.example.org:443", h + ":465"} {
			if c, e := tr.DialContext(t.Context(), "tcp", address); c != nil || !errors.Is(e, privateEndpoint) {
				t.Fatal(k, address)
			}
		}
	}
	transport := channelDNSClient.Transport.(*http.Transport)
	if transport.Proxy != nil || channelDNSClient.Timeout <= 0 {
		t.Fatal("resolver transport")
	}
	if _, e := transport.DialContext(t.Context(), "tcp", "other.example.org:443"); !errors.Is(e, errChannelDNS) {
		t.Fatal("resolver host")
	}
}

func TestChannelDNSResponse(t *testing.T) {
	const response = `{"Status":0,"TC":false,"Question":{"name":"oapi.dingtalk.com.","type":1},"Answer":[{"type":1,"name":"edge.example.","data":"1.1.1.1"},{"type":5,"name":"oapi.dingtalk.com.","data":"EDGE.example."}]}`
	for _, v := range []struct {
		name, body string
		status     int
	}{
		{"alias", response, 200},
		{"different question", strings.Replace(response, "oapi.dingtalk.com.", "unrelated.example.", 1), 200},
		{"unrelated answer", strings.Replace(response, "edge.example.", "unrelated.example.", 1), 200},
		{"truncated", strings.Replace(response, "false", "true", 1), 200},
		{"malformed", "{", 200},
		{"oversize", response + strings.Repeat(" ", 16384), 200},
		{"loop", strings.Replace(response, "EDGE.example.", "oapi.dingtalk.com.", 1), 200},
		{"nxdomain", strings.Replace(response, "Status\":0", "Status\":3", 1), 200},
		{"redirect", response, 302},
		{"unavailable", response, 503},
	} {
		t.Run(v.name, func(t *testing.T) {
			calls := 0
			client := *channelDNSClient
			client.Transport = simulatedPush(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls != 1 || r.Method != "GET" || r.URL.String() != "https://dns.alidns.com/resolve?name=oapi.dingtalk.com&type=A" || r.Body != nil || len(r.Header) != 0 {
					t.Fatal("unexpected resolver request")
				}
				return &http.Response{StatusCode: v.status, Header: http.Header{"Location": {"https://other.example.org"}}, Body: io.NopCloser(strings.NewReader(v.body))}, nil
			})
			ips, e := queryChannelDNS(t.Context(), &client, "oapi.dingtalk.com")
			if v.name == "alias" {
				if e != nil || len(ips) != 1 || ips[0].String() != "1.1.1.1" {
					t.Fatal(ips, e)
				}
			} else if !errors.Is(e, errChannelDNS) || len(ips) > 0 {
				t.Fatal(ips, e)
			}
		})
	}
}
