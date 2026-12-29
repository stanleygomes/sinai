package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/stanleygomes/sinai/internal/api/server"
	"github.com/stanleygomes/sinai/internal/audit"
	"github.com/stanleygomes/sinai/internal/core/admin"
	"github.com/stanleygomes/sinai/internal/core/approval"
	"github.com/stanleygomes/sinai/internal/core/catalog"
	"github.com/stanleygomes/sinai/internal/core/run"
	"github.com/stanleygomes/sinai/internal/disk"
	"github.com/stanleygomes/sinai/internal/store"
	"github.com/stanleygomes/sinai/internal/system"
	"github.com/stanleygomes/sinai/internal/vault"
)

// Places is where the service keeps things, and who commands it.
type Places struct {
	Data, Log, Run string
	Admin          uint32
}

// Serve runs the service until ctx ends.
func Serve(ctx context.Context, p Places) error {
	if err := system.Harden(); err != nil {
		return fmt.Errorf("cannot protect the process: %w", err)
	}
	if err := disk.Folder(p.Data); err != nil {
		return err
	}
	unlock, err := disk.Lock(filepath.Join(p.Data, "lock"))
	if err != nil {
		return err
	}
	defer unlock()
	files := store.Store{Dir: p.Data}
	log, err := audit.Open(p.Log)
	if err != nil {
		return err
	}
	secrets, err := vault.Open(p.Data)
	if err != nil {
		return err
	}
	connections, err := catalog.Open(files)
	if err != nil {
		return err
	}
	book, err := approval.Open(files, time.Now)
	if err != nil {
		return err
	}
	db := newDatabases(connections, secrets)
	runner := &run.Service{Catalog: connections, Book: book, Databases: db, Audit: log, Limits: run.Usual(), Now: time.Now}
	keeper := &admin.Service{Catalog: connections, Secrets: secrets, Engines: db, Audit: log, Now: time.Now}

	// Everyone may reach the folder: the sockets inside have their own mode.
	if err := errors.Join(os.MkdirAll(p.Run, 0o700), os.Chmod(p.Run, 0o755)); err != nil { //nolint:gosec // see above
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go db.sweep(ctx)
	ends := make(chan error, 2)
	go func() {
		defer cancel()
		ends <- server.Serve(ctx, filepath.Join(p.Run, "agent.sock"), 0o666, nil, server.Agent(runner, example))
	}()
	go func() {
		defer cancel()
		ends <- server.Serve(ctx, filepath.Join(p.Run, "admin.sock"), 0o600, &p.Admin, server.Admin(keeper, runner, log))
	}()
	return errors.Join(<-ends, <-ends)
}
