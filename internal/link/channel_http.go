package link

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	channelHost     = regexp.MustCompile(`(?i)^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{1,62}$`)
	channelKey      = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	chatID          = regexp.MustCompile(`^(-?[0-9]+|@[A-Za-z0-9_]+)$`)
	botToken        = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)
	privateEndpoint = errors.New("non-public destination")
	reserved        = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"), fakeIPRange,
		netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("3fff::/20"),
	}
)

func publicChannelIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	if ip.Is6() && ip.As16()[0]&0xe0 != 0x20 {
		return false
	}
	for _, p := range reserved {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}
func validHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return publicChannelIP(ip)
	}
	h := strings.ToLower(host)
	return len(h) <= 253 && channelHost.MatchString(h) && !strings.HasSuffix(h, ".local") && !strings.HasSuffix(h, ".localhost") && !strings.HasSuffix(h, ".internal")
}

// Resolve on each connection, reject mixed public/private answers and dial
// only the checked literals. TLS still verifies the original server name.
func dialChannel(ctx context.Context, network, address, officialHost string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || !validHost(host) || (port != "443" && port != "465") {
		return nil, privateEndpoint
	}
	if officialHost != "" && (host != officialHost || port != "443") {
		return nil, privateEndpoint
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	ips, err = channelAddresses(ctx, ips, officialHost, resolveOfficialChannel)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		var conn net.Conn
		conn, err = (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, err
}

// Keep arbitrary URLs out of the connection pools used by fixed providers,
// including when a custom webhook happens to use the same hostname.
func newChannelTransport(officialHost string) *http.Transport {
	return &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialChannel(ctx, network, address, officialHost)
		},
		TLSHandshakeTimeout: 4 * time.Second, IdleConnTimeout: 45 * time.Second,
		MaxIdleConns: 12, MaxConnsPerHost: 5, MaxResponseHeaderBytes: 16384, DisableCompression: true,
	}
}

var channelTransport = newChannelTransport("")
var officialTransports = func() map[string]*http.Transport {
	m := make(map[string]*http.Transport)
	for provider, host := range officialHosts {
		m[provider] = newChannelTransport(host)
	}
	return m
}()

func (s channelSettings) valid() bool {
	t, k := s.Target, s.Secret
	if len(t) > 2048 || len(k) > 1024 || strings.ContainsAny(t+k, " \r\n\t\x00") {
		return false
	}
	for _, r := range k {
		if r < 33 || r > 126 {
			return false
		}
	}
	if s.Provider == "smtp" {
		return validHost(t) && k != "" && mailbox(s.Sender) && mailbox(s.Recipient)
	}
	if s.Sender != "" || s.Recipient != "" {
		return false
	}
	switch s.Provider {
	case "pushplus", "bark":
		return t == "" && channelKey.MatchString(k)
	case "serverchan":
		return t == "" && strings.HasPrefix(k, "SCT") && channelKey.MatchString(k)
	case "telegram":
		return chatID.MatchString(t) && botToken.MatchString(k)
	}
	u, err := url.Parse(t)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Fragment != "" || u.Port() != "" && u.Port() != "443" || !validHost(u.Hostname()) || strings.ContainsAny(t, "\\#") {
		return false
	}
	switch s.Provider {
	case "ntfy":
		_, topic, _ := strings.Cut(u.Path, "/")
		return channelKey.MatchString(topic) && len(topic) <= 64 && u.RawQuery == ""
	case "gotify":
		return k != "" && u.RawQuery == ""
	case "webhook":
		return true
	case "feishu":
		id, ok := strings.CutPrefix(u.Path, "/open-apis/bot/v2/hook/")
		return u.Hostname() == officialHosts[s.Provider] && ok && channelKey.MatchString(id) && u.RawQuery == ""
	case "wecom":
		return u.Hostname() == officialHosts[s.Provider] && u.Path == "/cgi-bin/webhook/send" && u.Query().Get("key") != "" && k == ""
	case "dingtalk":
		return u.Hostname() == officialHosts[s.Provider] && u.Path == "/robot/send" && u.Query().Get("access_token") != ""
	}
	return false
}

func signChannel(key, body string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(body))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
func channelRequest(ctx context.Context, r channelRecord, kind string) (*http.Request, error) {
	target, key := r.dest.Target, r.dest.Secret
	message := channelMessages[kind]
	text := "ThreadKite · " + message
	type fields = map[string]any
	contentType := "application/json"
	var data fields
	var body string
	switch r.Provider {
	case "pushplus":
		target = "https://" + officialHosts[r.Provider] + "/send"
		data = fields{"token": key, "title": "ThreadKite", "content": message, "template": "txt"}
	case "serverchan":
		target = "https://" + officialHosts[r.Provider] + "/" + key + ".send"
		contentType = "application/x-www-form-urlencoded"
		body = url.Values{"title": {text}, "noip": {"1"}}.Encode()
	case "bark":
		target = "https://" + officialHosts[r.Provider] + "/push"
		data = fields{"device_key": key, "title": "ThreadKite", "body": message}
	case "telegram":
		data = fields{"chat_id": target, "text": text}
		target = "https://" + officialHosts[r.Provider] + "/bot" + key + "/sendMessage"
	case "ntfy":
		contentType = "text/plain; charset=utf-8"
		body = text
	case "gotify":
		target = strings.TrimSuffix(target, "/") + "/message"
		data = fields{"title": "ThreadKite", "message": message, "priority": 8}
	case "feishu":
		data = fields{"msg_type": "text", "content": fields{"text": text}}
		if key != "" {
			ts := strconv.FormatInt(time.Now().Unix(), 10)
			data["timestamp"], data["sign"] = ts, signChannel(ts+"\n"+key, "")
		}
	case "wecom", "dingtalk":
		data = fields{"msgtype": "text", "text": fields{"content": text}}
		if r.Provider == "dingtalk" && key != "" {
			u, err := url.Parse(target)
			if err != nil {
				return nil, err
			}
			q := u.Query()
			ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
			q.Set("timestamp", ts)
			q.Set("sign", signChannel(key, ts+"\n"+key))
			u.RawQuery = q.Encode()
			target = u.String()
		}
	case "webhook":
		data = fields{"event": kind, "title": "ThreadKite", "message": message}
	default:
		return nil, privateEndpoint
	}
	if data != nil {
		b, _ := json.Marshal(data)
		body = string(b)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", target, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	if r.Provider == "ntfy" && kind != "done" {
		req.Header.Set("Priority", "4")
	}
	if key != "" {
		switch r.Provider {
		case "webhook", "ntfy":
			req.Header.Set("Authorization", "Bearer "+key)
		case "gotify":
			req.Header.Set("X-Gotify-Key", key)
		}
	}
	return req, nil
}

// A 200 with an application error is not acceptance. Never return the
// provider response or network error, which may echo a secret in the URL.
func channelReceipt(provider string, body io.Reader) string {
	if provider == "webhook" {
		return "accepted"
	}
	raw, err := io.ReadAll(io.LimitReader(body, 32769))
	if err != nil || len(raw) > 32768 {
		return "response"
	}
	var p struct {
		Code, ErrCode, StatusCode *int
		OK                        *bool
		ID                        json.RawMessage
	}
	if json.Unmarshal(raw, &p) != nil {
		return "response"
	}
	code, want := p.Code, 0
	switch provider {
	case "telegram":
		if p.OK == nil {
			return "response"
		}
		if *p.OK {
			return "accepted"
		}
		return "rejected"
	case "gotify", "ntfy":
		if len(p.ID) > 0 && !bytes.Equal(p.ID, []byte("null")) && !bytes.Equal(p.ID, []byte(`""`)) {
			return "accepted"
		}
		if code != nil {
			return "rejected"
		}
		return "response"
	case "dingtalk", "wecom":
		code = p.ErrCode
	case "feishu":
		if code == nil {
			code = p.StatusCode
		}
	case "pushplus", "bark":
		want = 200
	}
	if code == nil {
		return "response"
	}
	if *code != want {
		return "code:" + strconv.Itoa(*code)
	}
	return "accepted"
}

func channelNetworkError(err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var host x509.HostnameError
	var ne net.Error
	switch {
	case errors.Is(err, errChannelFakeIP):
		return "fakeip"
	case errors.Is(err, errChannelDNS):
		return "fakeip_dns"
	case errors.Is(err, privateEndpoint):
		return "blocked"
	case errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case errors.As(err, &dns):
		return "dns"
	case errors.As(err, &cert) || errors.As(err, &host):
		return "tls"
	default:
		return "network"
	}
}

// A positive duration is a channel-wide backoff, not a command to repeat
// the request. Only the automatic worker can retry a short delay once.
func channelBackoff(status int, header string, now time.Time) time.Duration {
	switch status {
	case 429, 502, 503, 504:
	default:
		return 0
	}
	delay := time.Second
	if status == 429 {
		delay = 5 * time.Second
	}
	if seconds, err := strconv.ParseUint(strings.TrimSpace(header), 10, 64); err == nil {
		delay = time.Duration(min(seconds, 3600)) * time.Second
	} else if until, err := http.ParseTime(header); err == nil {
		delay = until.Sub(now)
	}
	return min(time.Hour, max(time.Second, delay))
}

func (n *Notifier) deliverChannel(parent context.Context, r channelRecord, kind string) (string, time.Duration) {
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	if channelMessages[kind] == "" || !(channelSettings{Provider: r.Provider, destination: r.dest}).valid() {
		return "destination", 0
	}
	if r.Provider == "smtp" {
		return sendMail(ctx, r.dest, kind), 0
	}
	req, err := channelRequest(ctx, r, kind)
	if err != nil {
		return "destination", 0
	}
	transport := n.channels.transport
	if transport == nil {
		if official := officialTransports[r.Provider]; official != nil {
			transport = official
		} else {
			transport = channelTransport
		}
	}
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return channelNetworkError(err), 0
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		status := res.StatusCode
		return "http:" + strconv.Itoa(status), channelBackoff(status, res.Header.Get("Retry-After"), time.Now())
	}
	return channelReceipt(r.Provider, res.Body), 0
}
