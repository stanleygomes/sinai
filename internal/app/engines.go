// Package app puts the pieces together. It is the only one that knows them
// all.
package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/stanleygomes/sinai/internal/core/admin"
	"github.com/stanleygomes/sinai/internal/core/catalog"
	"github.com/stanleygomes/sinai/internal/core/run"
	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
	"github.com/stanleygomes/sinai/internal/engine/all"
	"github.com/stanleygomes/sinai/internal/tunnel"
	"github.com/stanleygomes/sinai/internal/vault"
)

const (
	loginTime = 20 * time.Second
	idle      = 5 * time.Minute
)

// databases keeps logins open between calls. It implements what the core
// asks for: [run.Databases] and [admin.Engines].
type databases struct {
	catalog *catalog.Catalog
	vault   *vault.Vault

	mu     sync.Mutex
	logins map[loginKey]*login
}

type loginKey struct {
	name    string
	version int64
	write   bool
}

// login is one connection of the catalog, open or about to be.
type login struct {
	opening sync.Mutex
	session engine.Session
	tunnel  *tunnel.Tunnel
	clean   func(error) error

	mu     sync.Mutex
	inUse  int
	last   time.Time
	closed bool
}

func newDatabases(c *catalog.Catalog, v *vault.Vault) *databases {
	return &databases{catalog: c, vault: v, logins: map[loginKey]*login{}}
}

func find(kind domain.Kind) (engine.Engine, error) {
	for _, e := range all.Engines() {
		if e.Spec().Kind == kind {
			return e, nil
		}
	}
	return nil, domain.Errorf(domain.Invalid, "unknown engine %q: use %s", kind, strings.Join(names(), ", "))
}

func names() []string {
	var out []string
	for _, e := range all.Engines() {
		out = append(out, string(e.Spec().Kind))
	}
	return out
}

func example(kind domain.Kind) string {
	e, err := find(kind)
	if err != nil {
		return ""
	}
	return e.Spec().Example
}

// Kind finds an engine by name or URL scheme.
func (*databases) Kind(name string) (domain.Kind, int, bool, error) {
	for _, e := range all.Engines() {
		s := e.Spec()
		if string(s.Kind) == name || slices.Contains(s.Schemes, name) {
			return s.Kind, s.Port, s.File, nil
		}
	}
	_, err := find(domain.Kind(name))
	return "", 0, false, err
}

// Exposed: without TLS or SSH, some servers get the password itself, or
// enough to find it.
func (*databases) Exposed(c domain.Connection) bool {
	e, err := find(c.Kind)
	return err == nil && e.Spec().PlainLogin && c.User != "" && c.TLS == domain.TLSOff && c.SSH == ""
}

// Classify asks the engine what a text does.
func (*databases) Classify(kind domain.Kind, text string) ([]domain.Statement, error) {
	e, err := find(kind)
	if err != nil {
		return nil, err
	}
	return e.Classify(text), nil
}

// Session gives an open login, or logs in.
func (d *databases) Session(ctx context.Context, c domain.Connection, write bool) (run.Session, error) {
	key := loginKey{name: c.Name, version: c.Version, write: write}
	d.mu.Lock()
	l := d.logins[key]
	if l == nil {
		l = &login{last: time.Now()}
		d.logins[key] = l
	}
	d.mu.Unlock()
	l.opening.Lock()
	defer l.opening.Unlock()
	if l.session == nil {
		if err := d.open(ctx, l, c, write); err != nil {
			d.drop(key, l)
			return nil, err
		}
	}
	return &borrowed{l: l, drop: func() { d.drop(key, l) }}, nil
}

func (d *databases) open(ctx context.Context, l *login, c domain.Connection, write bool) error {
	e, err := find(c.Kind)
	if err != nil {
		return err
	}
	t := engine.Target{Connection: c, User: c.User, ReadOnly: !write, Dial: direct}
	destination := c.Destination(nil)
	if c.SSH != "" {
		profile, err := d.catalog.SSH(c.SSH)
		if err != nil {
			return err
		}
		destination = c.Destination(&profile)
		if l.tunnel, err = d.through(profile); err != nil {
			return err
		}
		t.Dial = l.tunnel.DialContext
	}
	name := admin.ReadSecret(c.Name)
	if write && c.WriteUser != "" {
		t.User, name = c.WriteUser, admin.WriteSecret(c.Name)
	}
	if t.User != "" || d.vault.Has(name, destination) {
		password, ok := d.vault.Get(name, destination)
		if !ok && !e.Spec().File {
			return domain.Errorf(domain.Unreachable, "%s has no password saved for this server: the administrator must set it (sudo sinai connections edit %s --password)", c.Name, c.Name)
		}
		t.Password = password
	}
	if t.TLS, err = tlsOf(c); err != nil {
		return err
	}
	l.clean = cleaner(t)
	ctx, cancel := context.WithTimeout(ctx, loginTime)
	defer cancel()
	l.session, err = e.Open(ctx, t)
	if err != nil {
		l.session = nil
		if l.tunnel != nil {
			_ = l.tunnel.Close()
		}
	}
	return l.clean(err)
}

func direct(ctx context.Context, network, address string) (net.Conn, error) {
	return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, address)
}

func (d *databases) through(p domain.SSHProfile) (*tunnel.Tunnel, error) {
	secret, ok := d.vault.Get(admin.SSHSecret(p.Name), p.Destination())
	if !ok {
		return nil, domain.Errorf(domain.Unreachable, "the SSH profile %s has no password or key saved for this server", p.Name)
	}
	passphrase, _ := d.vault.Get(admin.SSHPassphrase(p.Name), p.Destination())
	return tunnel.New(tunnel.Login{Profile: p, Secret: secret, Passphrase: passphrase}), nil
}

func tlsOf(c domain.Connection) (*tls.Config, error) {
	if c.TLS != domain.TLSVerify {
		return nil, nil
	}
	config := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	if c.CA != "" {
		config.RootCAs = x509.NewCertPool()
		if !config.RootCAs.AppendCertsFromPEM([]byte(c.CA)) {
			return nil, domain.Errorf(domain.Invalid, "the CA certificate of %s is not valid PEM", c.Name)
		}
	}
	return config, nil
}

// cleaner takes the password, the address and the login out of an error. A
// driver may also tell the address the name of the server led to.
func cleaner(t engine.Target) func(error) error {
	hide := []string{`\b\d{1,3}(\.\d{1,3}){3}:\d+\b`, `\[[0-9a-fA-F:.]+(%\w+)?\]:\d+\b`}
	if p := t.Password.Reveal(); p != "" {
		hide = append(hide, regexp.QuoteMeta(p))
	}
	for _, word := range []string{t.Connection.Host, t.User} {
		if len(word) > 1 {
			hide = append(hide, `\b`+regexp.QuoteMeta(word)+`\b`)
		}
	}
	if strings.HasPrefix(t.Connection.Database, "/") {
		hide = append(hide, regexp.QuoteMeta(t.Connection.Database))
	}
	pattern := regexp.MustCompile(strings.Join(hide, "|"))
	return func(err error) error {
		err = engine.Failure(err)
		if err == nil {
			return nil
		}
		return domain.Errorf(domain.CodeOf(err), "%s", pattern.ReplaceAllString(err.Error(), "***"))
	}
}

func (d *databases) drop(key loginKey, l *login) {
	d.mu.Lock()
	if d.logins[key] == l {
		delete(d.logins, key)
	}
	d.mu.Unlock()
	l.close()
}

func (l *login) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.inUse > 0 || l.session == nil {
		return // the last call closes it
	}
	_ = l.session.Close()
	if l.tunnel != nil {
		_ = l.tunnel.Close()
	}
}

// Forget closes the logins of a connection that changed.
func (d *databases) Forget(name string) {
	d.closeWhere(func(k loginKey, _ *login) bool { return k.name == name })
}

func (d *databases) closeWhere(match func(loginKey, *login) bool) {
	d.mu.Lock()
	var gone []*login
	for key, l := range d.logins {
		if match(key, l) {
			gone = append(gone, l)
			delete(d.logins, key)
		}
	}
	d.mu.Unlock()
	for _, l := range gone {
		l.close()
	}
}

// sweep closes the logins nobody uses, until ctx ends.
func (d *databases) sweep(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			d.closeWhere(func(loginKey, *login) bool { return true })
			return
		case now := <-tick.C:
			d.closeWhere(func(_ loginKey, l *login) bool {
				l.mu.Lock()
				defer l.mu.Unlock()
				return l.inUse == 0 && now.Sub(l.last) > idle
			})
		}
	}
}

// Try logs in and asks whether the reading login could write.
func (d *databases) Try(ctx context.Context, c domain.Connection) (bool, error) {
	if c.WriteUser != "" {
		if _, err := d.Session(ctx, c, true); err != nil {
			return false, domain.Errorf(domain.CodeOf(err), "write user: %s", err.Error())
		}
	}
	s, err := d.Session(ctx, c, false)
	if err != nil {
		return false, err
	}
	var can bool
	err = s.(*borrowed).use(func(db engine.Session) error { can, err = db.CanWrite(ctx); return err })
	return can, err
}
