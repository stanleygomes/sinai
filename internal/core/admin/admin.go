// Package admin is what only the administrator does: connections, SSH
// profiles and permissions. Every change is in the audit log, without the
// passwords.
package admin

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stanleygomes/sinai/internal/core"
	"github.com/stanleygomes/sinai/internal/core/catalog"
	"github.com/stanleygomes/sinai/internal/domain"
)

// Secrets keeps passwords. There is no way to read one here.
type Secrets interface {
	Put(name, destination string, s domain.Secret) error
	Delete(name string) error
	Has(name, destination string) bool
}

// Engines tells what the engines are.
type Engines interface {
	// Kind finds an engine by name or URL scheme.
	Kind(name string) (kind domain.Kind, port int, file bool, err error)
	// Try logs in. canWrite tells whether the reading login could write.
	Try(ctx context.Context, c domain.Connection) (canWrite bool, err error)
	// Exposed tells that whoever takes the port of this server gets the
	// password.
	Exposed(c domain.Connection) bool
	// Forget drops the open logins of a connection.
	Forget(name string)
}

// Service changes the catalog.
type Service struct {
	Catalog *catalog.Catalog
	Secrets Secrets
	Engines Engines
	Audit   core.Auditor
	Now     func() time.Time
}

// ReadSecret names the password of the reading login in the vault.
func ReadSecret(connection string) string { return "db:" + connection + ":read" }

// WriteSecret names the password of the writing login.
func WriteSecret(connection string) string { return "db:" + connection + ":write" }

// SSHSecret names the password or the key of an SSH profile.
func SSHSecret(profile string) string { return "ssh:" + profile }

// SSHPassphrase names the passphrase of the key of an SSH profile.
func SSHPassphrase(profile string) string { return "ssh:" + profile + ":passphrase" }

// record logs the end of a change.
func (s *Service) record(who core.Caller, action, connection, detail string, failure error) error {
	e := core.Event{Time: s.Now(), Caller: who, Action: action, Connection: connection, Detail: detail, Outcome: core.Done}
	if failure != nil {
		e.Outcome, e.Error = core.Failed, failure.Error()
	}
	if err := s.Audit.Record(e); err != nil && failure == nil {
		return domain.Errorf(domain.Internal, "done, but the audit log could not be written")
	}
	return failure
}

// Edit is a new connection, or a change to one. Fields has only what
// changes.
type Edit struct {
	Name          string
	New           bool
	Fields        map[string]string
	Password      *domain.Secret
	WritePassword *domain.Secret
}

// Saved is what came of an edit.
type Saved struct {
	Connection domain.Connection
	// NeedsPassword: the server changed, so the saved password was dropped.
	NeedsPassword bool
	// Exposed: whoever takes the port of this server gets the password.
	Exposed bool
}

// Save creates or changes a connection.
func (s *Service) Save(who core.Caller, e Edit) (Saved, error) {
	saved, err := s.save(e)
	action := "connections.edit"
	if e.New {
		action = "connections.add"
	}
	var changes []string
	for _, k := range slices.Sorted(maps.Keys(e.Fields)) {
		switch k {
		case "ca":
			changes = append(changes, "ca changed")
			continue
		case "url": // one with a password was refused, but it is logged too
			if u, err := url.Parse(e.Fields[k]); err == nil && u.User.String() == u.User.Username() {
				changes = append(changes, "url="+u.Redacted())
			}
			continue
		}
		changes = append(changes, k+"="+e.Fields[k])
	}
	if e.Password != nil {
		changes = append(changes, "password changed")
	}
	if e.WritePassword != nil {
		changes = append(changes, "write password changed")
	}
	return saved, s.record(who, action, e.Name, strings.Join(changes, ", "), err)
}

func (s *Service) save(e Edit) (Saved, error) {
	var c domain.Connection
	if !e.New {
		old, err := s.Catalog.Connection(e.Name)
		if err != nil {
			return Saved{}, err
		}
		c = old
		c.Options = maps.Clone(old.Options)
	}
	c.Name = e.Name
	if err := s.apply(&c, e.Fields, e.New); err != nil {
		return Saved{}, err
	}
	if err := s.Catalog.Put(c, e.New); err != nil {
		return Saved{}, err
	}
	defer s.Engines.Forget(c.Name)
	to, err := s.destination(c)
	if err != nil {
		return Saved{}, err
	}
	for name, secret := range map[string]*domain.Secret{ReadSecret(c.Name): e.Password, WriteSecret(c.Name): e.WritePassword} {
		if secret == nil {
			continue
		}
		if secret.Empty() {
			err = s.Secrets.Delete(name)
		} else {
			err = s.Secrets.Put(name, to, *secret)
		}
		if err != nil {
			return Saved{}, err
		}
	}
	c, err = s.Catalog.Connection(c.Name)
	return Saved{Connection: c, NeedsPassword: c.User != "" && !s.Secrets.Has(ReadSecret(c.Name), to), Exposed: s.Engines.Exposed(c)}, err
}

func (s *Service) destination(c domain.Connection) (string, error) {
	if c.SSH == "" {
		return c.Destination(nil), nil
	}
	p, err := s.Catalog.SSH(c.SSH)
	return c.Destination(&p), err
}

// apply sets the fields, and for a new connection what is missing: the
// strictest environment, and TLS outside this machine.
func (s *Service) apply(c *domain.Connection, fields map[string]string, isNew bool) error {
	if text, ok := fields["url"]; ok {
		if err := s.fromURL(c, text); err != nil {
			return err
		}
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		if key == "url" {
			continue
		}
		if err := s.set(c, key, fields[key]); err != nil {
			return err
		}
	}
	_, port, file, err := s.Engines.Kind(string(c.Kind))
	if err != nil {
		return err
	}
	if file {
		c.Host, c.Port, c.TLS = "", 0, domain.TLSOff
	} else if c.Port == 0 {
		c.Port = port
	}
	if !isNew {
		return nil
	}
	if c.Host == "" && !file {
		c.Host = "localhost"
	}
	if c.Environment == "" {
		c.Environment = domain.Production
	}
	if c.TLS == "" {
		c.TLS = domain.TLSVerify
		if domain.Local(c.Host) || c.SSH != "" {
			c.TLS = domain.TLSOff
		}
	}
	return nil
}

func (s *Service) set(c *domain.Connection, key, value string) error {
	switch key {
	case "engine":
		kind, _, _, err := s.Engines.Kind(value)
		if err != nil {
			return err
		}
		if c.Kind != "" && c.Kind != kind {
			return domain.Errorf(domain.Invalid, "the engine of a connection does not change: add another one")
		}
		c.Kind = kind
	case "host":
		c.Host = value
	case "port":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 {
			return domain.Errorf(domain.Invalid, "invalid port %q", value)
		}
		c.Port = n
	case "database":
		c.Database = value
	case "user":
		c.User = value
	case "write-user":
		c.WriteUser = value
	case "env":
		c.Environment = domain.Environment(value)
	case "tls":
		c.TLS = domain.TLSMode(value)
	case "ca":
		c.CA = value
	case "ssh":
		c.SSH = value
	default:
		name, isOption := strings.CutPrefix(key, "option.")
		if !isOption || name == "" {
			return domain.Errorf(domain.Invalid, "unknown field %q", key)
		}
		if strings.Contains(strings.ToLower(name), "pass") {
			return domain.Errorf(domain.Invalid, "a password does not go in an option: use --password-stdin")
		}
		if c.Options == nil {
			c.Options = map[string]string{}
		}
		c.Options[name] = value
	}
	return nil
}

func (s *Service) fromURL(c *domain.Connection, text string) error {
	u, err := url.Parse(text)
	if err != nil || u.Scheme == "" {
		return domain.Errorf(domain.Invalid, "invalid URL: use engine://user@host:port/database")
	}
	if _, has := u.User.Password(); has {
		return domain.Errorf(domain.Invalid, "this URL has a password, and other programs can see it: take it out and change it, then type it when asked")
	}
	kind, _, file, err := s.Engines.Kind(u.Scheme)
	if err != nil {
		return err
	}
	c.Kind = kind
	if file {
		c.Database = u.Path
		return nil
	}
	c.Host, c.User, c.Database = u.Hostname(), u.User.Username(), strings.TrimPrefix(u.Path, "/")
	if u.Port() != "" {
		if c.Port, err = strconv.Atoi(u.Port()); err != nil {
			return domain.Errorf(domain.Invalid, "invalid port in the URL")
		}
	}
	return nil
}

// Remove deletes a connection, its permissions and its passwords.
func (s *Service) Remove(who core.Caller, name string) error {
	err := s.Catalog.Remove(name)
	if err == nil {
		s.Engines.Forget(name)
		for _, secret := range []string{ReadSecret(name), WriteSecret(name)} {
			if err = s.Secrets.Delete(secret); err != nil {
				break
			}
		}
	}
	return s.record(who, "connections.rm", name, "", err)
}

// Test logs in and tells whether the reading login could write.
func (s *Service) Test(ctx context.Context, who core.Caller, name string) (canWrite bool, err error) {
	c, err := s.Catalog.Connection(name)
	if err == nil {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		s.Engines.Forget(name)
		canWrite, err = s.Engines.Try(ctx, c)
	}
	return canWrite, s.record(who, "connections.test", name, "", err)
}

// SaveSSH creates or replaces an SSH profile.
func (s *Service) SaveSSH(who core.Caller, p domain.SSHProfile, secret, passphrase domain.Secret) error {
	err := s.Catalog.PutSSH(p)
	if err == nil {
		err = s.Secrets.Put(SSHSecret(p.Name), p.Destination(), secret)
	}
	if err == nil && passphrase.Empty() {
		err = s.Secrets.Delete(SSHPassphrase(p.Name))
	} else if err == nil {
		err = s.Secrets.Put(SSHPassphrase(p.Name), p.Destination(), passphrase)
	}
	for _, c := range s.Catalog.All().Connections {
		if c.SSH == p.Name {
			s.Engines.Forget(c.Name)
		}
	}
	return s.record(who, "ssh.add", "", fmt.Sprintf("%s: %s@%s:%d, %s", p.Name, p.User, p.Host, p.Port, p.Auth), err)
}

// RemoveSSH deletes an SSH profile and its secrets.
func (s *Service) RemoveSSH(who core.Caller, name string) error {
	err := s.Catalog.RemoveSSH(name)
	for _, secret := range []string{SSHSecret(name), SSHPassphrase(name)} {
		if err == nil {
			err = s.Secrets.Delete(secret)
		}
	}
	return s.record(who, "ssh.rm", "", name, err)
}

// Allow gives a user a level on a connection.
func (s *Service) Allow(who core.Caller, g domain.Grant) error {
	return s.record(who, "allow", g.Connection, g.User+"="+string(g.Level), s.Catalog.Allow(g))
}

// Revoke takes the permission of a user away.
func (s *Service) Revoke(who core.Caller, uid uint32, name, connection string) error {
	return s.record(who, "revoke", connection, name, s.Catalog.Revoke(uid, connection))
}
