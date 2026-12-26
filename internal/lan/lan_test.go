package lan

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestSingleIP(t *testing.T) {
	for _, v := range []string{"0.0.0.0", "8.8.8.8", "224.0.0.2", "example.org"} {
		if _, e := Address(v); e == nil {
			t.Fatal("public bind allowed")
		}
	}
	root := t.TempDir()
	b, e := Prepare(root, "127.0.0.1")
	if e != nil {
		t.Fatal(e)
	}
	again, e := Prepare(root, "127.0.0.1")
	if e != nil || again != b {
		t.Fatal("unexpected silent rotation")
	}
	key, e := tls.LoadX509KeyPair(b.Cert, b.Key)
	if e != nil {
		t.Fatal(e)
	}
	der, e := os.ReadFile(b.Root)
	if e != nil {
		t.Fatal(e)
	}
	ca, e := x509.ParseCertificate(der)
	if e != nil || !ca.IsCA {
		t.Fatal("missing public certificate")
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	leaf, e := x509.ParseCertificate(key.Certificate[0])
	if e != nil || leaf.VerifyHostname("127.0.0.2") == nil {
		t.Fatal("certificate must be bound to one IP")
	}
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.TLS = &tls.Config{Certificates: []tls.Certificate{key}}
	server.StartTLS()
	defer server.Close()
	client := http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	res, e := client.Get(server.URL)
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
}
