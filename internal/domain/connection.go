package domain

import (
	"fmt"
	"regexp"
	"strings"
)

// TLSMode is how the connection to the server is protected.
type TLSMode string

// The TLS modes.
const (
	// TLSVerify encrypts and checks the certificate.
	TLSVerify TLSMode = "verify"
	// TLSOff does not encrypt: only for this machine or through SSH.
	TLSOff TLSMode = "off"
)

// Connection is a registered database. It never holds a password.
type Connection struct {
	Name        string            `json:"name"`
	Kind        Kind              `json:"engine"`
	Host        string            `json:"host,omitempty"`
	Port        int               `json:"port,omitempty"`
	Database    string            `json:"database,omitempty"`
	User        string            `json:"user,omitempty"`
	WriteUser   string            `json:"write_user,omitempty"`
	Environment Environment       `json:"environment"`
	TLS         TLSMode           `json:"tls"`
	CA          string            `json:"ca,omitempty"`
	SSH         string            `json:"ssh,omitempty"`
	Options     map[string]string `json:"options,omitempty"`
	// Version changes with every edit: a request made for another version
	// of the connection no longer runs.
	Version int64 `json:"version"`
}

// SSHAuth is how an SSH profile logs in.
type SSHAuth string

// The SSH logins.
const (
	SSHPassword SSHAuth = "password"
	SSHKey      SSHAuth = "key"
)

// SSHProfile is an SSH server that connections can go through.
type SSHProfile struct {
	Name string  `json:"name"`
	Host string  `json:"host"`
	Port int     `json:"port"`
	User string  `json:"user"`
	Auth SSHAuth `json:"auth"`
	// HostKey is the only server key accepted, in authorized_keys format.
	HostKey string `json:"host_key"`
}

// Grant lets one Linux user use one connection up to a level.
type Grant struct {
	UID        uint32 `json:"uid"`
	User       string `json:"user"`
	Connection string `json:"connection"`
	Level      Level  `json:"level"`
}

var nameRule = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)

// CheckName tells why a name cannot be used.
func CheckName(name string) error {
	if !nameRule.MatchString(name) {
		return Errorf(Invalid, "invalid name %q: use letters, digits, '.', '_' and '-'", name)
	}
	return nil
}

// Local reports whether host is this very machine.
func Local(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "" || h == "localhost" || h == "::1" || strings.HasPrefix(h, "127.") || strings.HasPrefix(h, "/")
}

// Check tells why a connection cannot be saved.
func (c Connection) Check() error {
	if err := CheckName(c.Name); err != nil {
		return err
	}
	if !c.Environment.Valid() {
		return Errorf(Invalid, "invalid environment %q: production, test or development", c.Environment)
	}
	if c.TLS != TLSVerify && c.TLS != TLSOff {
		return Errorf(Invalid, "invalid tls %q: verify or off", c.TLS)
	}
	if c.TLS == TLSOff && c.SSH == "" && !Local(c.Host) {
		return Errorf(Invalid, "%s is another machine: without TLS the password would cross the network in the open; use --tls verify or --ssh", c.Host)
	}
	if c.Port < 0 || c.Port > 65535 {
		return Errorf(Invalid, "invalid port %d", c.Port)
	}
	return nil
}

// Destination identifies the server a password is typed for. When any part
// changes, the saved password no longer opens.
func (c Connection) Destination(ssh *SSHProfile) string {
	hop := ""
	if ssh != nil {
		hop = ssh.Destination()
	}
	return fmt.Sprintf("db %q %q %d %q %q %q", c.Kind, strings.ToLower(c.Host), c.Port, c.TLS, c.CA, hop)
}

// Destination identifies the SSH server a secret is typed for.
func (p SSHProfile) Destination() string {
	return fmt.Sprintf("ssh %q %d %q %q", strings.ToLower(p.Host), p.Port, p.Auth, p.HostKey)
}
