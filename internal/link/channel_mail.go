package link

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"slices"
	"strings"
	"time"
)

func mailbox(s string) bool {
	if len(s) > 254 || strings.ContainsAny(s, "\r\n<> ") {
		return false
	}
	for _, r := range s {
		if r < 33 || r > 126 {
			return false
		}
	}
	m, err := mail.ParseAddress(s)
	return err == nil && m.Name == "" && m.Address == s
}

// Some mailboxes advertise LOGIN but not PLAIN. Never authenticate before
// implicit TLS and server-name verification on port 465.
type mailLogin struct {
	dest destination
	step int
}

func (a *mailLogin) Start(s *smtp.ServerInfo) (string, []byte, error) {
	if !s.TLS || s.Name != a.dest.Target {
		return "", nil, Denied
	}
	return "LOGIN", nil, nil
}
func (a *mailLogin) Next(_ []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	a.step++
	switch a.step {
	case 1:
		return []byte(a.dest.Sender), nil
	case 2:
		return []byte(a.dest.Secret), nil
	default:
		return nil, Denied
	}
}

func sendMail(ctx context.Context, d destination, kind string) string {
	raw, err := dialChannel(ctx, "tcp", net.JoinHostPort(d.Target, "465"), "")
	if err != nil {
		return channelNetworkError(err)
	}
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		raw.SetDeadline(deadline)
	}
	conn := tls.Client(raw, &tls.Config{ServerName: d.Target, MinVersion: tls.VersionTLS12})
	if err := conn.HandshakeContext(ctx); err != nil {
		return channelNetworkError(err)
	}
	return submitMail(conn, d, kind)
}
func submitMail(conn net.Conn, d destination, kind string) string {
	c, err := smtp.NewClient(conn, d.Target)
	if err != nil {
		return "smtp"
	}
	defer c.Close()
	if _, ok := c.TLSConnectionState(); !ok {
		return "tls"
	}
	if err = c.Hello("localhost"); err != nil {
		return "smtp"
	}
	_, methods := c.Extension("AUTH")
	var auth smtp.Auth
	switch {
	case slices.Contains(strings.Fields(methods), "PLAIN"):
		auth = smtp.PlainAuth("", d.Sender, d.Secret, d.Target)
	case slices.Contains(strings.Fields(methods), "LOGIN"):
		auth = &mailLogin{dest: d}
	default:
		return "auth"
	}
	if c.Auth(auth) != nil {
		return "auth"
	}
	if c.Mail(d.Sender) != nil || c.Rcpt(d.Recipient) != nil {
		return "mailbox"
	}
	w, err := c.Data()
	if err != nil {
		return "smtp"
	}
	subject := mime.BEncoding.Encode("utf-8", "ThreadKite · "+channelMessages[kind])
	body := base64.StdEncoding.EncodeToString([]byte(channelMessages[kind]))
	for i := 76; i < len(body); i += 78 {
		body = body[:i] + "\r\n" + body[i:]
	}
	_, err = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nDate: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n", d.Sender, d.Recipient, time.Now().Format(time.RFC1123Z), subject, body)
	if err != nil || w.Close() != nil {
		return "smtp"
	}
	c.Quit()
	return "accepted"
}
