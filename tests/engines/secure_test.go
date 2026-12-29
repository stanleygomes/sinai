package engines

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stanleygomes/sinai/tests/harness"
)

// certificate makes an authority and a certificate for localhost.
func certificate(t *testing.T) (authority, cert, key []byte) {
	t.Helper()
	make := func(c, parent *x509.Certificate, signer *ecdsa.PrivateKey) ([]byte, *ecdsa.PrivateKey) {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		if signer == nil {
			signer = k
		}
		der, err := x509.CreateCertificate(rand.Reader, c, parent, &k.PublicKey, signer)
		if err != nil {
			t.Fatal(err)
		}
		return der, k
	}
	root := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"}, NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	rootDER, rootKey := make(root, root, nil)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "localhost"}, NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"localhost"}}
	leafDER, leafKey := make(leaf, root, rootKey)
	raw, err := x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		t.Fatal(err)
	}
	block := func(kind string, b []byte) []byte { return pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: b}) }
	return block("CERTIFICATE", rootDER), block("CERTIFICATE", leafDER), block("EC PRIVATE KEY", raw)
}

func TestTLS(t *testing.T) {
	t.Parallel()
	authority, cert, key := certificate(t)
	script := fmt.Sprintf("printf '%%s' '%s' > /tmp/c.pem; printf '%%s' '%s' > /tmp/k.pem; chown postgres /tmp/*.pem; chmod 600 /tmp/k.pem; exec docker-entrypoint.sh postgres -c ssl=on -c ssl_cert_file=/tmp/c.pem -c ssl_key_file=/tmp/k.pem", cert, key)
	c := harness.Start(t, "postgres:17", 5432, []string{"POSTGRES_PASSWORD=" + readerPassword}, []string{"sh", "-c", script})
	c.Ready(time.Minute, "select 1", "psql", "-h", "127.0.0.1", "-U", "postgres")
	s := harness.Serve(t)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, authority, 0o600); err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("postgres://postgres@localhost:%d/postgres", c.Port)
	s.Want(0, readerPassword+"\n", "connections", "add", "good", "--url", url, "--tls", "verify", "--ca", ca, "--password-stdin")
	s.Want(0, "", "allow", s.User, "good", "read")
	if out := s.Want(0, "", "query", "good", "select ssl::text from pg_stat_ssl where pid = pg_backend_pid()", "--format", "csv").Out; !strings.Contains(out, "true") {
		t.Errorf("not encrypted: %s", out)
	}
	// The same server, without the authority that vouches for it.
	if a := s.Run(readerPassword+"\n", "connections", "add", "bad", "--url", url, "--tls", "verify", "--password-stdin"); a.Code == 0 {
		t.Errorf("an unknown certificate was accepted: %s", a.Out)
	}
	s.NeverSaid(readerPassword)
}

// TestFakeDatabase: the real database is down, and another program takes its
// port to wait for the password.
func TestFakeDatabase(t *testing.T) {
	t.Parallel()
	replies := map[string][]byte{
		// "send me the password in the open"
		"postgres": {'R', 0, 0, 0, 8, 0, 0, 0, 3},
	}
	for kind, reply := range replies {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		var mu sync.Mutex
		var got bytes.Buffer
		go func() {
			for {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				go func() {
					defer func() { _ = conn.Close() }()
					_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
					first := make([]byte, 4096)
					n, _ := conn.Read(first)
					_, _ = conn.Write(reply)
					rest, _ := io.ReadAll(conn)
					mu.Lock()
					defer mu.Unlock()
					got.Write(first[:n])
					got.Write(rest)
				}()
			}
		}()
		s := harness.Serve(t)
		url := fmt.Sprintf("%s://reader@127.0.0.1:%d/shop", kind, l.Addr().(*net.TCPAddr).Port)
		if a := s.Run(readerPassword+"\n", "connections", "add", "shop", "--url", url, "--password-stdin"); a.Code == 0 {
			t.Errorf("%s: a fake server passed: %s", kind, a.Out)
		}
		time.Sleep(100 * time.Millisecond)
		mu.Lock()
		if got.Len() == 0 || bytes.Contains(got.Bytes(), []byte(readerPassword)) {
			t.Errorf("%s: the fake server got the password", kind)
		}
		mu.Unlock()
	}
}
