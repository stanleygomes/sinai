// Package disk writes files that must be whole and private: a file is
// replaced at once or not at all, and only its owner reads it.
package disk

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// Private is the mode of every file Sinai writes.
const Private fs.FileMode = 0o600

// Folder makes a private folder, or checks that the one there is private.
func Folder(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	return check(path)
}

// check refuses a path that others can open.
func check(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s is a link, and Sinai does not follow links here", path)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s can be opened by other users (mode %o): it must be private", path, info.Mode().Perm())
	}
	return nil
}

// Write replaces a file at once.
func Write(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // 0600
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Read reads a private file. A missing one gives nil.
func Read(path string) ([]byte, error) {
	if err := check(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// WriteJSON replaces a file with v.
func WriteJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return Write(path, append(data, '\n'))
}

// ReadJSON fills v. A missing file leaves it as it is.
func ReadJSON(path string, v any) error {
	data, err := Read(path)
	if err != nil || data == nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s is damaged: %w", path, err)
	}
	return nil
}

// Append opens a private file to add lines to.
func Append(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, Private)
	if err != nil {
		return nil, err
	}
	if err := check(path); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

// Lock takes a file for this process until it ends or unlock is called. It
// fails at once when another process has it.
func Lock(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, Private)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { //nolint:gosec // a file descriptor is small
		return nil, errors.Join(fmt.Errorf("another Sinai service uses %s", filepath.Dir(path)), f.Close())
	}
	return func() { _ = f.Close() }, nil
}
