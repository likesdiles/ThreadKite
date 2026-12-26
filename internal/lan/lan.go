// Package lan issues a single IP-bound certificate for a private LAN. The
// authority private key is deliberately discarded after signing one leaf.
package lan

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"threadline/internal/platform"
	"time"
)

func Address(explicit string) (string, error) {
	if explicit != "" {
		ip := net.ParseIP(explicit)
		if ip.To4() == nil || (!ip.IsPrivate() && !ip.IsLoopback()) {
			return "", errors.New("-lan requires a private IPv4 address")
		}
		return ip.String(), nil
	}
	nets, e := net.Interfaces()
	if e != nil {
		return "", e
	}
	for _, n := range nets {
		if n.Flags&net.FlagUp == 0 || n.Flags&net.FlagLoopback != 0 || !(runtime.GOOS == "windows" || strings.HasPrefix(n.Name, "en") || strings.HasPrefix(n.Name, "eth") || strings.HasPrefix(n.Name, "wl")) {
			continue
		}
		addrs, _ := n.Addrs()
		for _, addr := range addrs {
			ip, _, e := net.ParseCIDR(addr.String())
			if e == nil && ip.To4() != nil && ip.IsPrivate() {
				return ip.String(), nil
			}
		}
	}
	return "", errors.New("未找到局域网 IPv4 地址，请用 -bind 指定电脑的内网地址")
}

type Bundle struct {
	Cert, Key, Root, Fingerprint string
}

func Prepare(base, addr string) (Bundle, error) {
	ip := net.ParseIP(addr)
	if ip.To4() == nil || !ip.IsPrivate() && !ip.IsLoopback() {
		return Bundle{}, errors.New("invalid LAN address")
	}
	dir := filepath.Join(base, "lan-"+ip.String())
	b := Bundle{Cert: filepath.Join(dir, "server.pem"), Key: filepath.Join(dir, "server.key"), Root: filepath.Join(dir, "Threadline-LAN.cer")}
	info, e := os.Lstat(dir)
	if errors.Is(e, os.ErrNotExist) {
		if e := issue(dir, ip); e != nil {
			return Bundle{}, e
		}
	} else if e != nil || !info.IsDir() || !platform.Private(dir, info) {
		return Bundle{}, errors.New("invalid LAN certificate directory")
	}
	pair, e := tls.LoadX509KeyPair(b.Cert, b.Key)
	if e != nil {
		return Bundle{}, e
	}
	rootDER, e := os.ReadFile(b.Root)
	if e != nil {
		return Bundle{}, e
	}
	root, e := x509.ParseCertificate(rootDER)
	if e != nil {
		return Bundle{}, e
	}
	leaf, e := x509.ParseCertificate(pair.Certificate[0])
	if e != nil {
		return Bundle{}, e
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	if _, e = leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: addr}); e != nil {
		return Bundle{}, fmt.Errorf("局域网证书失效，请备份并移走 %s 后重新配对证书", dir)
	}
	b.Fingerprint = fmt.Sprintf("%X", sha256.Sum256(rootDER))
	return b, nil
}

func issue(dir string, ip net.IP) error {
	rootKey, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		return e
	}
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		return e
	}
	now := time.Now()
	serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if e != nil {
		return e
	}
	ca := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "ThreadKite LAN " + ip.String()}, NotBefore: now.Add(-10 * time.Minute), NotAfter: now.Add(180 * 24 * time.Hour), IsCA: true, MaxPathLenZero: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, e := x509.CreateCertificate(rand.Reader, ca, ca, rootKey.Public(), rootKey)
	if e != nil {
		return e
	}
	leaf := &x509.Certificate{SerialNumber: new(big.Int).Add(serial, big.NewInt(1)), Subject: pkix.Name{CommonName: "ThreadKite"}, IPAddresses: []net.IP{ip.To4()}, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	server, e := x509.CreateCertificate(rand.Reader, leaf, ca, key.Public(), rootKey)
	if e != nil {
		return e
	}
	keyBytes, e := x509.MarshalPKCS8PrivateKey(key)
	if e != nil {
		return e
	}
	temp, e := os.MkdirTemp(filepath.Dir(dir), ".lan-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(temp)
	for name, data := range map[string][]byte{
		"Threadline-LAN.cer": der,
		"server.pem":         pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server}),
		"server.key":         pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyBytes}),
	} {
		if e = os.WriteFile(filepath.Join(temp, name), data, 0600); e != nil {
			return e
		}
	}
	return os.Rename(temp, dir)
}
