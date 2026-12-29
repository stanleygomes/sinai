// Package tunnel reaches a database through SSH. It opens no port on this
// machine: another program could use it.
package tunnel

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/stanleygomes/sinai/internal/domain"
)

const patience = 15 * time.Second

// Login is what opens an SSH session.
type Login struct {
	Profile domain.SSHProfile
	// Secret is the password, or the private key itself.
	Secret domain.Secret
	// Passphrase opens a private key that has one.
	Passphrase domain.Secret
}

func (l Login) method() (ssh.AuthMethod, error) {
	if l.Profile.Auth == domain.SSHPassword {
		return ssh.Password(l.Secret.Reveal()), nil
	}
	var signer ssh.Signer
	var err error
	if l.Passphrase.Empty() {
		signer, err = ssh.ParsePrivateKey([]byte(l.Secret.Reveal()))
	} else {
		signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(l.Secret.Reveal()), []byte(l.Passphrase.Reveal()))
	}
	if err != nil {
		return nil, domain.Errorf(domain.Invalid, "the SSH private key does not open: wrong format or passphrase")
	}
	return ssh.PublicKeys(signer), nil
}

// CheckKey tells whether a private key opens, and whether it needs a
// passphrase.
func CheckKey(key, passphrase domain.Secret) (needsPassphrase bool, err error) {
	_, err = Login{Profile: domain.SSHProfile{Auth: domain.SSHKey}, Secret: key, Passphrase: passphrase}.method()
	if err != nil && passphrase.Empty() {
		var missing *ssh.PassphraseMissingError
		_, raw := ssh.ParseRawPrivateKey([]byte(key.Reveal()))
		return errors.As(raw, &missing), err
	}
	return false, err
}

// Tunnel is an SSH session that comes back when it falls.
type Tunnel struct {
	login Login
	mu    sync.Mutex
	live  *ssh.Client
}

// New prepares a tunnel; it connects at the first use.
func New(l Login) *Tunnel { return &Tunnel{login: l} }

func (t *Tunnel) client(ctx context.Context, fresh bool) (*ssh.Client, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.live != nil && !fresh {
		return t.live, nil
	}
	if t.live != nil {
		_ = t.live.Close()
		t.live = nil
	}
	client, err := connect(ctx, t.login)
	if err != nil {
		return nil, err
	}
	t.live = client
	return client, nil
}

func connect(ctx context.Context, l Login) (*ssh.Client, error) {
	method, err := l.method()
	if err != nil {
		return nil, err
	}
	known, _, _, _, err := ssh.ParseAuthorizedKey([]byte(l.Profile.HostKey))
	if err != nil {
		return nil, domain.Errorf(domain.Invalid, "the saved key of the SSH server is damaged")
	}
	config := &ssh.ClientConfig{
		User: l.Profile.User, Auth: []ssh.AuthMethod{method}, Timeout: patience,
		HostKeyCallback: ssh.FixedHostKey(known), HostKeyAlgorithms: algorithms(known.Type()),
	}
	client, err := handshake(ctx, address(l.Profile.Host, l.Profile.Port), config)
	if err != nil {
		return nil, domain.Errorf(domain.Unreachable, "the SSH server %q did not let Sinai in: it is down, the login is wrong or its key changed", l.Profile.Name)
	}
	return client, nil
}

// algorithms: an RSA key signs in newer ways than its own name.
func algorithms(kind string) []string {
	if kind == ssh.KeyAlgoRSA {
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
	}
	return []string{kind}
}

func address(host string, port int) string { return net.JoinHostPort(host, strconv.Itoa(port)) }

func handshake(ctx context.Context, address string, config *ssh.ClientConfig) (*ssh.Client, error) {
	conn, err := (&net.Dialer{Timeout: patience}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(patience))
	c, channels, requests, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, channels, requests), nil
}

// DialContext opens a connection on the other side. A session that fell is
// opened again, once.
func (t *Tunnel) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	client, err := t.client(ctx, false)
	if err != nil {
		return nil, err
	}
	conn, err := client.DialContext(ctx, network, address)
	if err == nil {
		return conn, nil
	}
	var refused *ssh.OpenChannelError
	if errors.As(err, &refused) {
		return nil, domain.Errorf(domain.Unreachable, "the SSH server could not reach the database")
	}
	if client, err = t.client(ctx, true); err != nil {
		return nil, err
	}
	conn, err = client.DialContext(ctx, network, address)
	if err != nil {
		return nil, domain.Errorf(domain.Unreachable, "the SSH server could not reach the database")
	}
	return conn, nil
}

// Close ends the session.
func (t *Tunnel) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.live == nil {
		return nil
	}
	err := t.live.Close()
	t.live = nil
	return err
}

// HostKey asks a server for its key, without logging in. A person compares
// the fingerprint before it is saved, so it is the one that ssh shows: ed25519
// when the server has it.
func HostKey(ctx context.Context, host string, port int) (key, fingerprint string, err error) {
	order := []string{ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	config := &ssh.ClientConfig{User: "sinai", Timeout: patience, HostKeyAlgorithms: order, HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
		key, fingerprint = string(ssh.MarshalAuthorizedKey(k)), ssh.FingerprintSHA256(k)
		return errors.New("only looking")
	}}
	if client, err := handshake(ctx, address(host, port), config); err == nil {
		_ = client.Close()
	}
	if key == "" {
		return "", "", domain.Errorf(domain.Unreachable, "no SSH server answered at %s:%d", host, port)
	}
	return key, fingerprint, nil
}
