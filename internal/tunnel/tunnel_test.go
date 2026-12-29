package tunnel

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/stanleygomes/sinai/internal/domain"
)

const canary = "Canary-SSH-5"

// server is a small SSH server that forwards, as OpenSSH does.
type server struct {
	port  int
	mu    sync.Mutex
	conns []net.Conn
	tried []string // passwords it was given
}

func signer(t *testing.T) (ssh.Signer, ed25519.PrivateKey) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return s, key
}

func serve(t *testing.T, host ssh.Signer, user ssh.PublicKey) *server {
	t.Helper()
	s := &server{}
	config := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.tried = append(s.tried, string(p))
			if string(p) != canary {
				return nil, io.EOF
			}
			return nil, nil
		},
		PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if user == nil || string(k.Marshal()) != string(user.Marshal()) {
				return nil, io.EOF
			}
			return nil, nil
		},
	}
	config.AddHostKey(host)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close(); s.drop() })
	s.port = l.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.conns = append(s.conns, conn)
			s.mu.Unlock()
			go forward(conn, config)
		}
	}()
	return s
}

func (s *server) drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.conns {
		_ = c.Close()
	}
	s.conns = nil
}

func forward(conn net.Conn, config *ssh.ServerConfig) {
	_, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(requests)
	for c := range channels {
		data := c.ExtraData()
		n := binary.BigEndian.Uint32(data)
		host, port := string(data[4:4+n]), binary.BigEndian.Uint32(data[4+n:])
		target, err := net.Dial("tcp", address(host, int(port)))
		if err != nil {
			_ = c.Reject(ssh.ConnectionFailed, "no")
			continue
		}
		channel, requests, err := c.Accept()
		if err != nil {
			return
		}
		go ssh.DiscardRequests(requests)
		go func() { _, _ = io.Copy(channel, target); _ = channel.Close() }()
		go func() { _, _ = io.Copy(target, channel); _ = target.Close() }()
	}
}

// echo is the database on the other side.
func echo(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()
	return l.Addr().String()
}

func talk(t *testing.T, tun *Tunnel, to string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := tun.DialContext(ctx, "tcp", to)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Write([]byte("hello")); err != nil {
		return err
	}
	got := make([]byte, 5)
	if _, err := io.ReadFull(c, got); err != nil || string(got) != "hello" {
		t.Errorf("%q %v", got, err)
	}
	return nil
}

func profile(s *server, host ssh.Signer, auth domain.SSHAuth) domain.SSHProfile {
	return domain.SSHProfile{Name: "bastion", Host: "127.0.0.1", Port: s.port, User: "ana", Auth: auth, HostKey: string(ssh.MarshalAuthorizedKey(host.PublicKey()))}
}

func TestPassword(t *testing.T) {
	host, _ := signer(t)
	s, to := serve(t, host, nil), echo(t)
	tun := New(Login{Profile: profile(s, host, domain.SSHPassword), Secret: domain.NewSecret(canary)})
	defer func() { _ = tun.Close() }()
	if err := talk(t, tun, to); err != nil {
		t.Fatal(err)
	}
	s.drop() // the network falls, and the next call opens it again
	if err := talk(t, tun, to); err != nil {
		t.Errorf("it did not come back: %v", err)
	}
	if err := talk(t, tun, "127.0.0.1:1"); domain.CodeOf(err) != domain.Unreachable {
		t.Errorf("a database that is not there gave %v", err)
	}
	key, print, err := HostKey(context.Background(), "127.0.0.1", s.port)
	if err != nil || key != string(ssh.MarshalAuthorizedKey(host.PublicKey())) || !strings.HasPrefix(print, "SHA256:") {
		t.Errorf("HostKey: %s %s %v", key, print, err)
	}
}

// A server with another key gets no password.
func TestFakeServer(t *testing.T) {
	real, _ := signer(t)
	fake, _ := signer(t)
	s := serve(t, fake, nil)
	err := talk(t, New(Login{Profile: profile(s, real, domain.SSHPassword), Secret: domain.NewSecret(canary)}), echo(t))
	if err == nil || strings.Contains(err.Error(), canary) {
		t.Errorf("got %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.tried) != 0 {
		t.Error("the fake server got the password")
	}
}

func TestPrivateKey(t *testing.T) {
	host, _ := signer(t)
	mine, raw := signer(t)
	s, to := serve(t, host, mine.PublicKey()), echo(t)
	plain, err := ssh.MarshalPrivateKey(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := ssh.MarshalPrivateKeyWithPassphrase(raw, "", []byte(canary))
	if err != nil {
		t.Fatal(err)
	}
	p := profile(s, host, domain.SSHKey)
	for name, l := range map[string]Login{
		"plain":  {Profile: p, Secret: domain.NewSecret(string(pem.EncodeToMemory(plain)))},
		"sealed": {Profile: p, Secret: domain.NewSecret(string(pem.EncodeToMemory(sealed))), Passphrase: domain.NewSecret(canary)},
	} {
		if err := talk(t, New(l), to); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if needs, err := CheckKey(domain.NewSecret(string(pem.EncodeToMemory(sealed))), domain.Secret{}); err == nil || !needs {
		t.Errorf("a sealed key without a passphrase: %v %v", needs, err)
	}
}
