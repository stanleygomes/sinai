package domain

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestSecretNeverPrints(t *testing.T) {
	s := NewSecret("canary-42")
	holder := struct{ Password Secret }{s}
	encoded, err := json.Marshal(holder)
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{
		fmt.Sprint(s), fmt.Sprintf("%v %+v %#v %s %q %x %d", s, s, s, s, s, s, s),
		fmt.Sprintf("%v %+v %#v", holder, holder, holder), string(encoded), s.LogValue().String(),
	} {
		if strings.Contains(out, "canary") || strings.Contains(out, "63616e617279") {
			t.Errorf("secret shown: %s", out)
		}
	}
	if s.Reveal() != "canary-42" {
		t.Error("Reveal must give the value")
	}
}

func TestConnectionNeedsTLSOutsideThisMachine(t *testing.T) {
	c := Connection{Name: "shop", Kind: "x", Environment: Test, TLS: TLSOff, Host: "db.example.com"}
	if c.Check() == nil {
		t.Error("plain connection to another machine accepted")
	}
	c.SSH = "bastion"
	if err := c.Check(); err != nil {
		t.Error(err)
	}
	c.SSH, c.Host = "", "127.0.0.1"
	if err := c.Check(); err != nil {
		t.Error(err)
	}
}

func TestDestinationChangesWithTheServer(t *testing.T) {
	base := Connection{Kind: "x", Host: "a", Port: 1, TLS: TLSVerify}
	for name, change := range map[string]func(*Connection){
		"host": func(c *Connection) { c.Host = "b" },
		"port": func(c *Connection) { c.Port = 2 },
		"tls":  func(c *Connection) { c.TLS = TLSOff },
		"ca":   func(c *Connection) { c.CA = "other" },
	} {
		other := base
		change(&other)
		if other.Destination(nil) == base.Destination(nil) {
			t.Errorf("%s does not change the destination", name)
		}
	}
	if base.Destination(&SSHProfile{Host: "h"}) == base.Destination(nil) {
		t.Error("ssh does not change the destination")
	}
}
