// Package store keeps connections, permissions and requests in JSON files.
package store

import (
	"path/filepath"

	"github.com/stanleygomes/sinai/internal/core/approval"
	"github.com/stanleygomes/sinai/internal/core/catalog"
	"github.com/stanleygomes/sinai/internal/disk"
)

// Store is the folder of the files.
type Store struct{ Dir string }

func (s Store) catalog() string  { return filepath.Join(s.Dir, "catalog.json") }
func (s Store) requests() string { return filepath.Join(s.Dir, "requests.json") }

// Load reads the catalog.
func (s Store) Load() (catalog.Data, error) {
	var d catalog.Data
	err := disk.ReadJSON(s.catalog(), &d)
	return d, err
}

// Save replaces the catalog.
func (s Store) Save(d catalog.Data) error { return disk.WriteJSON(s.catalog(), d) }

// LoadRequests reads the requests.
func (s Store) LoadRequests() ([]approval.Request, error) {
	var all []approval.Request
	err := disk.ReadJSON(s.requests(), &all)
	return all, err
}

// SaveRequests replaces the requests.
func (s Store) SaveRequests(all []approval.Request) error { return disk.WriteJSON(s.requests(), all) }
