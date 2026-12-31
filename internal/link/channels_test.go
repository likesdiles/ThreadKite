package link

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChannelBurst(t *testing.T) {
	var w channelWorker
	push := func(kind string) { w.push(pendingAlert{kind: kind, created: time.Now()}) }
	for range 1000 {
		push("done")
	}
	push("approval")
	push("question")
	push("failed")
	for range 1000 {
		push("done")
	}
	if w.dropped != 1971 || len(w.queue) != 32 || w.queue[0].kind != "approval" || w.queue[1].kind != "question" || w.queue[2].kind != "failed" {
		t.Fatal("lost urgent notifications")
	}
}

func TestChannelDestinations(t *testing.T) {
	for _, target := range []string{"http://example.com", "https://localhost", "https://host.internal", "https://a.local", "https://user:pass@example.com", "https://127.0.0.1", "https://[::ffff:127.0.0.1]", "https://10.0.0.1", "https://169.254.169.254/latest", "https://example.com:22", "https://example.com/#secret", "https://example.com\nHeader:A"} {
		if (channelSettings{Provider: "webhook", destination: destination{Target: target}}).valid() {
			t.Fatalf("allowed %q", target)
		}
	}
	for _, host := range []string{"0.0.0.0", "192.168.1.1", "198.18.1.1", "100.64.0.1", "192.0.2.1", "169.254.169.254", "240.0.0.1", "::", "::1", "fd00::1", "64:ff9b::a00:1", "::ffff:10.0.0.1", "2001:db8::1", "fe80::1%en0"} {
		if publicChannelIP(netip.MustParseAddr(host)) {
			t.Fatal(host)
		}
	}
	for _, host := range []string{"1.1.1.1", "2606:4700:4700::1111"} {
		if !publicChannelIP(netip.MustParseAddr(host)) {
			t.Fatal(host)
		}
	}
	for _, p := range []string{"feishu", "wecom", "dingtalk", "telegram", "smtp", "unknown"} {
		if (channelSettings{Provider: p, destination: destination{Target: "https://other.example.com", Secret: "fixture"}}).valid() {
			t.Fatal(p)
		}
	}
	if mailbox("a@example.org\r\nBcc:bad@example.org") {
		t.Fatal("mail injection")
	}
}

func TestChannelProtocols(t *testing.T) {
	cases := []struct{ provider, target, key, host, part, reply string }{
		{"feishu", "https://open.feishu.cn/open-apis/bot/v2/hook/abc", "sign", "open.feishu.cn", `"sign":`, `{"code":0}`},
		{"dingtalk", "https://oapi.dingtalk.com/robot/send?access_token=abc", "sign", "oapi.dingtalk.com", `"msgtype":"text"`, `{"errcode":0}`},
		{"wecom", "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc", "", "qyapi.weixin.qq.com", `"content":`, `{"errcode":0}`},
		{"ntfy", "https://push.example.org/topic", "token", "push.example.org", "ThreadKite", `{"id":"123"}`},
		{"gotify", "https://push.example.org", "token", "push.example.org", `"priority":8`, `{"id":37}`},
		{"pushplus", "", "token", "www.pushplus.plus", `"token":"token"`, `{"code":200}`},
		{"serverchan", "", "SCTtest", "sctapi.ftqq.com", "title=", `{"code":0}`},
		{"telegram", "-1234567", "123:token", "api.telegram.org", `"chat_id":"-1234567"`, `{"ok":true}`},
		{"bark", "", "token", "api.day.app", `"device_key":"token"`, `{"code":200}`},
		{"webhook", "https://hooks.example.org/v1/notify", "token", "hooks.example.org", `"event":"failed"`, ""},
	}
	for _, v := range cases {
		t.Run(v.provider, func(t *testing.T) {
			n := &Notifier{}
			r := channelRecord{channelInfo: channelInfo{Provider: v.provider}, dest: destination{Target: v.target, Secret: v.key}}
			requests := 0
			status := 200
			n.channels.transport = simulatedPush(func(req *http.Request) (*http.Response, error) {
				requests++
				b, _ := io.ReadAll(req.Body)
				expected := v.part
				if v.provider == "webhook" {
					expected = `"event":"` + map[int]string{200: "failed", 307: "test", 503: "done"}[status] + `"`
				}
				if req.Method != "POST" || req.URL.Host != v.host || !strings.Contains(string(b), expected) {
					t.Fatal("invalid provider request")
				}
				switch v.provider {
				case "dingtalk":
					if req.URL.Query().Get("sign") == "" || req.URL.Query().Get("timestamp") == "" {
						t.Fatal("missing signature")
					}
				case "ntfy", "webhook":
					if req.Header.Get("Authorization") != "Bearer token" {
						t.Fatal("missing token")
					}
				case "gotify":
					if req.Header.Get("X-Gotify-Key") != "token" || req.URL.Path != "/message" {
						t.Fatal("gotify auth")
					}
				case "serverchan":
					if req.URL.Path != "/SCTtest.send" {
						t.Fatal("SendKey")
					}
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://private.example.com"}}, Body: io.NopCloser(strings.NewReader(v.reply))}, nil
			})
			if result, _ := n.deliverChannel(t.Context(), r, "failed"); result != "accepted" {
				t.Fatal(result)
			}
			status = 307
			if result, retry := n.deliverChannel(t.Context(), r, "test"); result != "http:307" || retry != 0 || requests != 2 {
				t.Fatal("followed redirect", result)
			}
			status = 503
			if result, retry := n.deliverChannel(t.Context(), r, "done"); result != "http:503" || retry != time.Second {
				t.Fatal(result)
			}
			if v.provider != "webhook" {
				result := channelReceipt(v.provider, strings.NewReader(`{"errcode":10,"code":403,"ok":false,"msg":"private"}`))
				if result == "accepted" || strings.Contains(result, "private") {
					t.Fatal("false receipt")
				}
				if channelReceipt(v.provider, strings.NewReader("not json")) != "response" {
					t.Fatal("unverified receipt")
				}
			}
		})
	}
}

func TestChannelLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.sqlite")
	s, e := Open(path, "scope-a")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	d := Device{ID: "owner1", Role: "owner"}
	if _, e = s.db.Exec(`INSERT INTO devices(id,scope,role,invite) VALUES(?,?,?,0)`, d.ID, s.scope, d.Role); e != nil {
		t.Fatal(e)
	}
	n, e := s.Notifications("", "")
	if e != nil {
		t.Fatal(e)
	}
	call := func(op string, v any) channelResponse {
		t.Helper()
		raw, _ := json.Marshal(v)
		resp, err := n.Channels(t.Context(), d, "channels."+op, raw)
		if err != nil {
			t.Fatal(err)
		}
		encoded, _ := json.Marshal(resp)
		if strings.Contains(string(encoded), "private") || strings.Contains(string(encoded), "example.org") {
			t.Fatal("credential leak")
		}
		return resp.(channelResponse)
	}
	create := func(name string) channelInfo {
		t.Helper()
		v := call("save", map[string]any{"provider": "webhook", "name": name, "events": []string{"failed"}, "enabled": true, "secret": "private", "target": "https://" + name + ".example.org/private"})
		if v.Issue != "" || len(v.Channels) == 0 {
			t.Fatal("save", v.Issue)
		}
		return v.Channels[len(v.Channels)-1]
	}
	a := create("slow")
	b := create("fast")
	n, e = s.Notifications("", "")
	if e != nil {
		t.Fatal(e)
	}
	if len(call("list", struct{}{}).Channels) != 2 {
		t.Fatal("restart")
	}
	other, e := Open(path, "scope-b")
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	x, _ := other.Notifications("", "")
	if len(x.channels.workers) > 0 {
		t.Fatal("foreign destination")
	}
	ch := make(chan string, 16)
	stopped := make(chan bool, 1)
	n.channels.transport = simulatedPush(func(req *http.Request) (*http.Response, error) {
		var fields map[string]string
		if err := json.NewDecoder(req.Body).Decode(&fields); err != nil || len(fields) != 3 || strings.Contains(fields["message"], "private") || req.Header.Get("Authorization") != "Bearer private" {
			t.Error("unsafe payload")
		}
		ch <- req.URL.Host + ":" + fields["event"]
		if req.URL.Host == "slow.example.org" {
			<-req.Context().Done()
			stopped <- true
			return nil, req.Context().Err()
		}
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	})
	receive := func() string {
		t.Helper()
		select {
		case event := <-ch:
			return event
		case <-time.After(2 * time.Second):
			t.Fatal("event timeout")
			return ""
		}
	}
	n.Notify("question", "private-project")
	n.NotifyOwners("failed", "private-project")
	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		seen[receive()] = true
	}
	if !seen["slow.example.org:failed"] || !seen["fast.example.org:failed"] {
		t.Fatal("filter or isolation", seen)
	}
	a.Enabled = false
	n.Notify("failed", "private-project")
	a2 := call("save", a).Channels[0]
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("pause did not cancel")
	}
	if call("save", a).Issue != "changed" {
		t.Fatal("stale save")
	}
	if receive() != "fast.example.org:failed" {
		t.Fatal("wrong delivery")
	}
	if r := call("test", b); r.Channels[1].Result != "accepted" || receive() != "fast.example.org:test" {
		t.Fatal("test fanout")
	}
	if call("test", b).Issue != "wait" {
		t.Fatal("missing test cooldown")
	}
	if len(call("delete", a2).Channels) != 1 {
		t.Fatal("delete")
	}
	if err := s.Revoke(d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := n.Channels(t.Context(), d, "channels.list", json.RawMessage(`{}`)); err != Denied {
		t.Fatal("revocation")
	}
	n.Notify("failed", "private-project")
	select {
	case <-ch:
		t.Fatal("unexpected delivery")
	case <-time.After(400 * time.Millisecond):
	}
}

func TestChannelMailTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	a.SetDeadline(time.Now().Add(3 * time.Second))
	b.SetDeadline(time.Now().Add(3 * time.Second))
	// An in-memory SMTP session over verified TLS, no external email.
	done := make(chan error, 1)
	go func() {
		conn := tls.Server(b, server.TLS.Clone())
		reader := bufio.NewReader(conn)
		for _, step := range [][2]string{
			{"220 localhost", "EHLO "}, {"250-localhost\r\n250 AUTH PLAIN", "AUTH PLAIN "}, {"235 OK", "MAIL FROM:"}, {"250 OK", "RCPT TO:"}, {"250 OK", "DATA"},
		} {
			fmt.Fprint(conn, step[0]+"\r\n")
			line, err := reader.ReadString('\n')
			if err != nil || !strings.HasPrefix(line, step[1]) {
				done <- fmt.Errorf("expected %s", step[1])
				return
			}
		}
		fmt.Fprint(conn, "354 go\r\n")
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				done <- err
				return
			}
			if line == ".\r\n" {
				break
			}
		}
		fmt.Fprint(conn, "250 ok\r\n")
		reader.ReadString('\n')
		fmt.Fprint(conn, "221 bye\r\n")
		b.Close()
		done <- nil
	}()
	conn := tls.Client(a, &tls.Config{ServerName: "example.com", RootCAs: roots})
	if err := conn.HandshakeContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	result := submitMail(conn, destination{"example.com", "mail-pass", "a@example.com", "b@example.com"}, "test")
	if err := <-done; err != nil || result != "accepted" {
		t.Fatal(result, err)
	}
}

func TestDesktopHostChannelMigrationAndIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.sqlite")
	open := func(scope, site string) (*Notifier, Device) {
		t.Helper()
		s, err := Open(path, scope)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		if site != "" {
			if err = s.UseHostChannels(site); err != nil {
				t.Fatal(err)
			}
		}
		id, _ := pairTestDevice(t, s)
		n, err := s.Notifications("", "")
		if err != nil {
			t.Fatal(err)
		}
		return n, Device{ID: id, Role: "owner"}
	}
	call := func(n *Notifier, d Device, op string, raw string) channelResponse {
		t.Helper()
		out, err := n.Channels(t.Context(), d, "channels."+op, json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(out)
		if strings.Contains(string(b), "access_token") || strings.Contains(string(b), "fixture-secret") {
			t.Fatal("credentials exposed")
		}
		return out.(channelResponse)
	}
	const site = "https://a.example.org"
	const input = `{"provider":"dingtalk","target":"https://oapi.dingtalk.com/robot/send?access_token=fixture-secret","name":"demo","enabled":true,"events":["done"]}`
	old, creator := open("original", "")
	channel := call(old, creator, "save", input).Channels[0]
	if !old.recordDelivery(channel.ID, channel.Version, channelReceiptEntry{Event: "done", Result: "accepted"}) {
		t.Fatal("receipt")
	}
	legacy, legacyOwner := open("unknown", "")
	call(legacy, legacyOwner, "save", input)
	host, owner := open("original", site)
	if err := host.Store.Revoke(creator.ID); err != nil {
		t.Fatal(err)
	}
	if _, e := host.Channels(t.Context(), creator, "channels.list", json.RawMessage(`{}`)); e != Denied {
		t.Fatal("revoked creator retained access")
	}
	if _, e := host.Channels(t.Context(), legacyOwner, "channels.save", json.RawMessage(input)); e != Denied {
		t.Fatal("unrelated owner retained access")
	}
	if len(call(host, owner, "list", "{}").Channels) != 1 || len(call(legacy, legacyOwner, "list", "{}").Channels) != 1 {
		t.Fatal("unsafe legacy migration")
	}
	if err := host.Store.Reset(); err != nil {
		t.Fatal(err)
	}
	changed, paired := open("updated-projects", site)
	for _, op := range []string{"list", "test", "save", "delete"} {
		if _, err := changed.Channels(t.Context(), owner, "channels."+op, json.RawMessage(input)); err != Denied {
			t.Fatalf("former pairing could still manage channels via %s: %v", op, err)
		}
	}
	raw := fmt.Sprintf(`{"historyId":%q}`, channel.ID)
	result := call(changed, paired, "list", raw)
	if !result.HostChannels || len(result.Channels) != 1 || result.Channels[0].ID != channel.ID || !result.Channels[0].Enabled || changed.channels.workers[channel.ID] == nil || len(result.Receipts) != 1 || result.Receipts[0].Result != "accepted" {
		t.Fatal("lost host channel or receipts")
	}
	other, foreign := open("another", "https://b.example.org")
	if r := call(other, foreign, "list", raw); len(r.Channels)+len(r.Receipts) != 0 {
		t.Fatal("cross-site read")
	}
	del := fmt.Sprintf(`{"id":%q,"version":%q}`, channel.ID, channel.Version)
	if call(other, foreign, "delete", del).Issue != "changed" {
		t.Fatal("cross-site delete")
	}
	if r := call(changed, paired, "delete", del); r.Issue != "" || len(r.Channels) != 0 {
		t.Fatal("explicit delete failed")
	}
	call(changed, paired, "save", input)
	if err := changed.Store.Revoke(paired.ID); err != nil {
		t.Fatal(err)
	}
	next, nextOwner := open("new-pairing", site)
	if len(call(next, nextOwner, "list", "{}").Channels) != 1 {
		t.Fatal("lost newly created channel")
	}
}
