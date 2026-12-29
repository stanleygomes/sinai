// Package catalog keeps the connections, the SSH profiles and who may use
// what.
package catalog

import (
	"cmp"
	"slices"
	"sync"

	"github.com/stanleygomes/sinai/internal/core/policy"
	"github.com/stanleygomes/sinai/internal/domain"
)

// Data is everything the catalog holds. It has no password.
type Data struct {
	Connections []domain.Connection `json:"connections"`
	SSH         []domain.SSHProfile `json:"ssh"`
	Grants      []domain.Grant      `json:"grants"`
}

// Store keeps the data between runs.
type Store interface {
	Load() (Data, error)
	Save(d Data) error
}

// Catalog answers and changes. It is safe for many calls at once.
type Catalog struct {
	mu    sync.RWMutex
	data  Data
	store Store
}

// Open reads what is stored.
func Open(store Store) (*Catalog, error) {
	data, err := store.Load()
	if err != nil {
		return nil, err
	}
	return &Catalog{data: data, store: store}, nil
}

// Visible is a connection as one user sees it.
type Visible struct {
	domain.Connection
	Level domain.Level
}

func noConnection(name string) error {
	return domain.Errorf(domain.NotFound, "no connection called %q that you can use (see: sinai connections)", name)
}

// For lists what a user may use.
func (c *Catalog) For(uid uint32) []Visible {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []Visible
	for _, conn := range c.data.Connections {
		if g, ok := c.grant(uid, conn.Name); ok {
			out = append(out, Visible{Connection: conn, Level: g.Level})
		}
	}
	return out
}

func (c *Catalog) grant(uid uint32, name string) (domain.Grant, bool) {
	i := slices.IndexFunc(c.data.Grants, func(g domain.Grant) bool { return g.UID == uid && g.Connection == name })
	if i < 0 {
		return domain.Grant{}, false
	}
	return c.data.Grants[i], true
}

// Access finds a connection for a user. One that exists without permission
// gives the same answer as one that does not exist.
func (c *Catalog) Access(uid uint32, name string) (Visible, error) {
	for _, v := range c.For(uid) {
		if v.Name == name {
			return v, nil
		}
	}
	return Visible{}, noConnection(name)
}

// All lists every connection, for the administrator.
func (c *Catalog) All() Data {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return clone(c.data)
}

func clone(d Data) Data {
	return Data{Connections: slices.Clone(d.Connections), SSH: slices.Clone(d.SSH), Grants: slices.Clone(d.Grants)}
}

// Connection finds one by name, for the administrator.
func (c *Catalog) Connection(name string) (domain.Connection, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, conn := range c.data.Connections {
		if conn.Name == name {
			return conn, nil
		}
	}
	return domain.Connection{}, domain.Errorf(domain.NotFound, "no connection called %q", name)
}

// SSH finds an SSH profile by name.
func (c *Catalog) SSH(name string) (domain.SSHProfile, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, p := range c.data.SSH {
		if p.Name == name {
			return p, nil
		}
	}
	return domain.SSHProfile{}, domain.Errorf(domain.NotFound, "no SSH profile called %q", name)
}

// change edits a copy and keeps it only when it was saved.
func (c *Catalog) change(edit func(*Data) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := clone(c.data)
	if err := edit(&next); err != nil {
		return err
	}
	if err := c.store.Save(next); err != nil {
		return err
	}
	c.data = next
	return nil
}

// Put saves a connection, new or not, and gives it a new version.
func (c *Catalog) Put(conn domain.Connection, isNew bool) error {
	if err := conn.Check(); err != nil {
		return err
	}
	return c.change(func(d *Data) error {
		if conn.SSH != "" && !slices.ContainsFunc(d.SSH, func(p domain.SSHProfile) bool { return p.Name == conn.SSH }) {
			return domain.Errorf(domain.NotFound, "no SSH profile called %q", conn.SSH)
		}
		for _, g := range d.Grants {
			if g.Connection == conn.Name {
				if err := policy.CheckGrant(g.Level, conn.Environment); err != nil {
					return domain.Errorf(domain.Conflict, "%s has the write level here, and production does not take it: change the level first", g.User)
				}
			}
		}
		i := slices.IndexFunc(d.Connections, func(o domain.Connection) bool { return o.Name == conn.Name })
		switch {
		case isNew && i >= 0:
			return domain.Errorf(domain.Conflict, "there is already a connection called %q", conn.Name)
		case !isNew && i < 0:
			return domain.Errorf(domain.NotFound, "no connection called %q", conn.Name)
		case isNew:
			conn.Version = 1
			d.Connections = append(d.Connections, conn)
			slices.SortFunc(d.Connections, func(a, b domain.Connection) int { return cmp.Compare(a.Name, b.Name) })
		default:
			conn.Version = d.Connections[i].Version + 1
			d.Connections[i] = conn
		}
		return nil
	})
}

// Remove deletes a connection and every permission on it.
func (c *Catalog) Remove(name string) error {
	return c.change(func(d *Data) error {
		before := len(d.Connections)
		d.Connections = slices.DeleteFunc(d.Connections, func(o domain.Connection) bool { return o.Name == name })
		if len(d.Connections) == before {
			return domain.Errorf(domain.NotFound, "no connection called %q", name)
		}
		d.Grants = slices.DeleteFunc(d.Grants, func(g domain.Grant) bool { return g.Connection == name })
		return nil
	})
}

// PutSSH saves an SSH profile. The connections through it get a new version.
func (c *Catalog) PutSSH(p domain.SSHProfile) error {
	if err := domain.CheckName(p.Name); err != nil {
		return err
	}
	if p.Host == "" || p.User == "" || p.HostKey == "" || p.Port < 1 || p.Port > 65535 {
		return domain.Errorf(domain.Invalid, "an SSH profile needs a host, a port, a user and the key of the server")
	}
	return c.change(func(d *Data) error {
		d.SSH = slices.DeleteFunc(d.SSH, func(o domain.SSHProfile) bool { return o.Name == p.Name })
		d.SSH = append(d.SSH, p)
		slices.SortFunc(d.SSH, func(a, b domain.SSHProfile) int { return cmp.Compare(a.Name, b.Name) })
		for i := range d.Connections {
			if d.Connections[i].SSH == p.Name {
				d.Connections[i].Version++
			}
		}
		return nil
	})
}

// RemoveSSH deletes a profile that no connection uses.
func (c *Catalog) RemoveSSH(name string) error {
	return c.change(func(d *Data) error {
		for _, conn := range d.Connections {
			if conn.SSH == name {
				return domain.Errorf(domain.Conflict, "connection %q goes through this SSH profile", conn.Name)
			}
		}
		before := len(d.SSH)
		d.SSH = slices.DeleteFunc(d.SSH, func(o domain.SSHProfile) bool { return o.Name == name })
		if len(d.SSH) == before {
			return domain.Errorf(domain.NotFound, "no SSH profile called %q", name)
		}
		return nil
	})
}

// Allow gives a level, replacing the one the user had.
func (c *Catalog) Allow(g domain.Grant) error {
	return c.change(func(d *Data) error {
		i := slices.IndexFunc(d.Connections, func(o domain.Connection) bool { return o.Name == g.Connection })
		if i < 0 {
			return domain.Errorf(domain.NotFound, "no connection called %q", g.Connection)
		}
		if err := policy.CheckGrant(g.Level, d.Connections[i].Environment); err != nil {
			return err
		}
		d.Grants = without(d.Grants, g.UID, g.Connection)
		d.Grants = append(d.Grants, g)
		return nil
	})
}

// Revoke takes the permission away.
func (c *Catalog) Revoke(uid uint32, connection string) error {
	return c.change(func(d *Data) error {
		before := len(d.Grants)
		d.Grants = without(d.Grants, uid, connection)
		if len(d.Grants) == before {
			return domain.Errorf(domain.NotFound, "this user has no permission on %q", connection)
		}
		return nil
	})
}

func without(grants []domain.Grant, uid uint32, connection string) []domain.Grant {
	return slices.DeleteFunc(grants, func(g domain.Grant) bool { return g.UID == uid && g.Connection == connection })
}
