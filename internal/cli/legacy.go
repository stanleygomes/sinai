package cli

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/stanleygomes/sinai/internal/api/client"
	"github.com/stanleygomes/sinai/internal/api/wire"
	"github.com/stanleygomes/sinai/internal/domain"
)

// locked: the private key needs a passphrase, or does not open at all.
func locked(key string) bool {
	_, err := ssh.ParseRawPrivateKey([]byte(key))
	return err != nil
}

// table is one [[connection]] of the old file, with its subtables as
// "options.name".
type table map[string]string

// oldTables reads the part of TOML that the desktop version writes: tables,
// and keys with a text, a number or a boolean.
func oldTables(src string) ([]table, error) {
	var out []table
	var current table
	prefix := ""
	for n, l := range strings.Split(src, "\n") {
		l = strings.TrimSpace(l)
		switch {
		case l == "" || strings.HasPrefix(l, "#"):
		case strings.HasPrefix(l, "[["):
			current, prefix = nil, ""
			if l == "[[connection]]" {
				current = table{}
				out = append(out, current)
			}
		case strings.HasPrefix(l, "["):
			name, ours := strings.CutPrefix(strings.Trim(l, "[]"), "connection.")
			prefix = name + "."
			if !ours {
				current = nil
			}
		case current != nil:
			key, value, ok := strings.Cut(l, "=")
			value = strings.TrimSpace(value)
			if ok && strings.HasPrefix(value, `"`) {
				var err error
				if value, err = strconv.Unquote(value); err != nil {
					return nil, domain.Errorf(domain.Invalid, "line %d of the file is not understood", n+1)
				}
			}
			value = strings.Trim(value, "'")
			current[prefix+strings.Trim(strings.TrimSpace(key), `"`)] = value
		}
	}
	return out, nil
}

// nameOf makes a valid name out of a free one.
func nameOf(free string) string {
	out := strings.Map(func(r rune) rune {
		if r == '.' || r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '-'
	}, strings.TrimSpace(free))
	return strings.Trim(out, "-._")
}

func oldFields(t table) (map[string]string, string) {
	f := map[string]string{"engine": t["kind"], "host": t["host"], "port": t["port"], "database": t["database"], "user": t["user"], "env": t["environment"]}
	if t["path"] != "" {
		f["database"] = t["path"]
	}
	for k, v := range f {
		if v == "" {
			delete(f, k)
		}
	}
	if t["ssh_profile"] != "" {
		return nil, "it goes through SSH: add the profile with sinai ssh add, then the connection by hand"
	}
	return f, ""
}

func importOld(ctx context.Context, c *Call) error {
	src, err := os.ReadFile(c.args[0])
	if err != nil {
		return err
	}
	all, err := oldTables(string(src))
	if err != nil {
		return err
	}
	if len(all) == 0 {
		return domain.Errorf(domain.NotFound, "no connection in this file")
	}
	for _, t := range all {
		name := nameOf(t["name"])
		f, why := oldFields(t)
		if why == "" {
			if _, err := client.Call[wire.Saved](ctx, c.admin(), wire.PathAdminSave, wire.Save{Name: name, New: true, Fields: f}); err != nil {
				why = err.Error()
			}
		}
		if why != "" {
			if c.Width > 0 {
				c.warn(name + " skipped: " + why)
				continue
			}
			fmt.Fprintf(c.Out, "skipped  %s: %s\n", name, why)
			continue
		}
		if c.Width > 0 {
			c.done("%s added.", name)
			c.next("Its password:", "sudo sinai connections edit "+name+" --password")
			continue
		}
		fmt.Fprintf(c.Out, "added    %s (its password: sudo sinai connections edit %s --password)\n", name, name)
	}
	return nil
}
