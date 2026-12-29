package admin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stanleygomes/sinai/internal/core"
	"github.com/stanleygomes/sinai/internal/core/catalog"
	"github.com/stanleygomes/sinai/internal/domain"
)

type memory struct{ data catalog.Data }

func (m *memory) Load() (catalog.Data, error) { return m.data, nil }
func (m *memory) Save(d catalog.Data) error   { m.data = d; return nil }

type vault map[string]string

func (v vault) Put(name, destination string, s domain.Secret) error {
	v[name] = destination + "\x00" + s.Reveal()
	return nil
}
func (v vault) Delete(name string) error { delete(v, name); return nil }
func (v vault) Has(name, destination string) bool {
	return strings.HasPrefix(v[name], destination+"\x00")
}

type engines struct{}

func (engines) Kind(name string) (domain.Kind, int, bool, error) {
	switch name {
	case "server":
		return "server", 5000, false, nil
	case "file":
		return "file", 0, true, nil
	}
	return "", 0, false, domain.Errorf(domain.Invalid, "unknown engine %q", name)
}
func (engines) Try(context.Context, domain.Connection) (bool, error) { return false, nil }
func (engines) Exposed(domain.Connection) bool                       { return false }
func (engines) Forget(string)                                        {}

type diary struct{ events []core.Event }

func (d *diary) Record(e core.Event) error { d.events = append(d.events, e); return nil }

func service(t *testing.T) (*Service, vault, *diary) {
	t.Helper()
	c, err := catalog.Open(&memory{})
	if err != nil {
		t.Fatal(err)
	}
	v, d := vault{}, &diary{}
	return &Service{Catalog: c, Secrets: v, Engines: engines{}, Audit: d, Now: time.Now}, v, d
}

// canary is a password that must not show up.
func canary() *domain.Secret { out := domain.NewSecret("canary"); return &out }

func TestSafeByDefault(t *testing.T) {
	s, _, _ := service(t)
	got, err := s.Save(core.Caller{}, Edit{Name: "a", New: true, Fields: map[string]string{"url": "server://ana@db.example.com/shop"}, Password: canary()})
	c := got.Connection
	if err != nil || c.Environment != domain.Production || c.TLS != domain.TLSVerify || c.Port != 5000 || c.User != "ana" || c.Database != "shop" || got.NeedsPassword {
		t.Errorf("%+v, %v", got, err)
	}
	for name, fields := range map[string]map[string]string{
		"password in the URL":    {"url": "server://ana:canary@db/shop"},
		"password in an option":  {"engine": "server", "option.password": "canary"},
		"no TLS to another host": {"engine": "server", "host": "db.example.com", "tls": "off"},
		"unknown engine":         {"engine": "x"},
		"unknown field":          {"engine": "server", "color": "red"},
	} {
		if _, err := s.Save(core.Caller{}, Edit{Name: "b", New: true, Fields: fields}); err == nil || strings.Contains(err.Error(), "canary") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The password is for one server. Pointing the connection to another one
// must not send it there.
func TestAnotherServerAnotherPassword(t *testing.T) {
	for _, change := range []map[string]string{{"host": "127.0.0.1"}, {"port": "6000"}, {"tls": "verify"}} {
		s, _, _ := service(t)
		if _, err := s.Save(core.Caller{}, Edit{Name: "a", New: true, Fields: map[string]string{"url": "server://ana@localhost/shop"}, Password: canary()}); err != nil {
			t.Fatal(err)
		}
		got, err := s.Save(core.Caller{}, Edit{Name: "a", Fields: change})
		if err != nil || !got.NeedsPassword {
			t.Errorf("%v: the password still serves (%v)", change, err)
		}
	}
}

func TestLogHasNoPassword(t *testing.T) {
	s, v, d := service(t)
	who := core.Caller{User: "root"}
	fields := map[string]string{"url": "server://ana@localhost/shop"}
	if _, err := s.Save(who, Edit{Name: "a", New: true, Fields: fields, Password: canary(), WritePassword: canary()}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSSH(who, domain.SSHProfile{Name: "b", Host: "h", Port: 22, User: "u", Auth: domain.SSHPassword, HostKey: "k"}, *canary(), *canary()); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(who, "a"); err != nil {
		t.Fatal(err)
	}
	if v.Has(ReadSecret("a"), "") || len(v) != 2 {
		t.Errorf("the passwords stayed: %d", len(v))
	}
	text, err := json.Marshal(d.events)
	if err != nil || strings.Contains(string(text), "canary") || len(d.events) != 3 {
		t.Errorf("%s %v", text, err)
	}
}
