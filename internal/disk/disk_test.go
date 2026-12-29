package disk

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateOrNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := Folder(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "a.json")
	if err := WriteJSON(path, map[string]int{"a": 1}); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %o", info.Mode().Perm())
	}
	var got map[string]int
	if err := ReadJSON(path, &got); err != nil || got["a"] != 1 {
		t.Error(got, err)
	}
	if err := ReadJSON(filepath.Join(dir, "missing"), &got); err != nil {
		t.Error(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if ReadJSON(path, &got) == nil {
		t.Error("read a file open to everyone")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink("/etc/hostname", link); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(link); err == nil {
		t.Error("followed a link")
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if Folder(dir) == nil {
		t.Error("accepted a folder open to everyone")
	}
}
