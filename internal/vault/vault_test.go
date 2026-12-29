package vault

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stanleygomes/sinai/internal/disk"
	"github.com/stanleygomes/sinai/internal/domain"
)

func TestTiedToTheDestination(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "v")
	if err := disk.Folder(dir); err != nil {
		t.Fatal(err)
	}
	v, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Put("db:shop", "server-a", domain.NewSecret("canary-42")); err != nil {
		t.Fatal(err)
	}
	v, err = Open(dir) // another run
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := v.Get("db:shop", "server-a"); !ok || s.Reveal() != "canary-42" {
		t.Error("the secret did not come back")
	}
	if _, ok := v.Get("db:shop", "server-b"); ok {
		t.Error("opened for another server")
	}
	v.entries["db:other"] = v.entries["db:shop"]
	if _, ok := v.Get("db:other", "server-a"); ok {
		t.Error("opened under another name")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "vault.json"))
	if bytes.Contains(raw, []byte("canary")) {
		t.Error("the file shows the password")
	}
	if err := v.Delete("db:shop"); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Get("db:shop", "server-a"); ok {
		t.Error("still there after Delete")
	}
}
