// Package vault keeps the passwords. What protects them is that only the
// user of the service can open the files; the encryption covers a copy of
// the vault that leaves alone, as in a backup.
//
// Each secret is tied to the server it was typed for: when the server
// changes, it no longer opens.
package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/stanleygomes/sinai/internal/disk"
	"github.com/stanleygomes/sinai/internal/domain"
)

// Vault is a file of sealed secrets.
type Vault struct {
	mu      sync.Mutex
	path    string
	seal    cipher.AEAD
	entries map[string][]byte
}

// Open reads the vault of a folder, or starts one.
func Open(dir string) (*Vault, error) {
	key, err := loadKey(filepath.Join(dir, "vault.key"))
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	seal, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	v := &Vault{path: filepath.Join(dir, "vault.json"), seal: seal, entries: map[string][]byte{}}
	if err := disk.ReadJSON(v.path, &v.entries); err != nil {
		return nil, err
	}
	return v, nil
}

func loadKey(path string) ([]byte, error) {
	text, err := disk.Read(path)
	if err != nil {
		return nil, err
	}
	if text != nil {
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
		if err != nil || len(key) != 32 {
			return nil, fmt.Errorf("%s is damaged", path)
		}
		return key, nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return key, disk.Write(path, []byte(base64.StdEncoding.EncodeToString(key)+"\n"))
}

func bind(name, destination string) []byte { return []byte(name + "\x00" + destination) }

// Put seals a secret for one destination, replacing the one there was.
func (v *Vault) Put(name, destination string, s domain.Secret) error {
	return v.change(func(next map[string][]byte) {
		next[name] = v.seal.Seal(nil, nil, []byte(s.Reveal()), bind(name, destination))
	})
}

// Delete forgets a secret; a missing one is fine.
func (v *Vault) Delete(name string) error {
	return v.change(func(next map[string][]byte) { delete(next, name) })
}

func (v *Vault) change(edit func(map[string][]byte)) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	next := make(map[string][]byte, len(v.entries)+1)
	for name, sealed := range v.entries {
		next[name] = sealed
	}
	edit(next)
	if err := disk.WriteJSON(v.path, next); err != nil {
		return err
	}
	v.entries = next
	return nil
}

// Get opens the secret typed for this destination. ok is false when there is
// none, or when it was typed for another one.
func (v *Vault) Get(name, destination string) (s domain.Secret, ok bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	sealed, found := v.entries[name]
	if !found {
		return domain.Secret{}, false
	}
	open, err := v.seal.Open(nil, nil, sealed, bind(name, destination))
	if err != nil {
		return domain.Secret{}, false
	}
	return domain.NewSecret(string(open)), true
}

// Has tells whether there is a secret for this destination.
func (v *Vault) Has(name, destination string) bool {
	_, ok := v.Get(name, destination)
	return ok
}
