// Package server answers on the two sockets. The one of the agents has no
// route that changes a permission: it is not refused there, it does not
// exist.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/stanleygomes/sinai/internal/api/wire"
	"github.com/stanleygomes/sinai/internal/core"
	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/system"
)

const maxBody = 1 << 20

type callerKey struct{}

// Serve answers on a Unix socket until ctx ends. When only is set, the
// kernel must say that the other side is that user.
func Serve(ctx context.Context, path string, mode fs.FileMode, only *uint32, routes http.Handler) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "unix", path)
	if err != nil {
		return err
	}
	if err := os.Chmod(path, mode); err != nil {
		return errors.Join(err, listener.Close())
	}
	s := &http.Server{
		Handler:           guard(only, routes),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       10 * time.Minute,
		MaxHeaderBytes:    8 << 10,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
		ConnContext: func(ctx context.Context, conn net.Conn) context.Context {
			who, err := system.Peer(conn)
			if err != nil {
				return ctx // without a caller, guard refuses
			}
			return context.WithValue(ctx, callerKey{}, who)
		},
	}
	stop := context.AfterFunc(ctx, func() {
		last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = s.Shutdown(last)
	})
	defer stop()
	if err := s.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func guard(only *uint32, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, known := r.Context().Value(callerKey{}).(core.Caller)
		if !known || only != nil && who.UID != *only {
			fail(w, domain.Errorf(domain.Denied, "only the administrator can do this: use sudo"))
			return
		}
		if via := r.Header.Get(wire.HeaderVia); via == "cli" || via == "mcp" {
			who.Via = via
		}
		defer func() {
			if p := recover(); p != nil {
				// The value may hold data of someone: only the fact is logged.
				slog.Error("a call broke", "path", r.URL.Path) //nolint:gosec // slog quotes it
				fail(w, domain.Errorf(domain.Internal, "Sinai failed on this call"))
			}
		}()
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, who)))
	})
}

func caller(ctx context.Context) core.Caller {
	who, _ := ctx.Value(callerKey{}).(core.Caller)
	return who
}

var statuses = map[domain.Code]int{
	domain.Invalid: http.StatusBadRequest, domain.NotFound: http.StatusNotFound, domain.Denied: http.StatusForbidden,
	domain.Conflict: http.StatusConflict, domain.Database: http.StatusUnprocessableEntity,
	domain.Unreachable: http.StatusBadGateway, domain.Timeout: http.StatusGatewayTimeout, domain.Busy: http.StatusTooManyRequests,
}

// failure is what the other side may read. An error that is not ours could
// carry anything, so it stays in the log of the service.
func failure(err error) wire.Failure {
	var ours *domain.Error
	if errors.As(err, &ours) {
		return wire.Failure{Code: ours.Code, Message: ours.Message}
	}
	slog.Error("internal error", "error", err)
	return wire.Failure{Code: domain.Internal, Message: "Sinai failed on this call (see: journalctl -u sinai)"}
}

func fail(w http.ResponseWriter, err error) {
	f := failure(err)
	status, ok := statuses[f.Code]
	if !ok {
		status = http.StatusInternalServerError
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = wire.Write(w, f)
}

// route reads In, calls do and writes Out.
func route[In, Out any](mux *http.ServeMux, path string, do func(ctx context.Context, who core.Caller, in In) (Out, error)) {
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var in In
		if err := read(w, r, &in); err != nil {
			fail(w, err)
			return
		}
		out, err := do(r.Context(), caller(r.Context()), in)
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = wire.Write(w, out)
	})
}

func read(w http.ResponseWriter, r *http.Request, in any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	d.DisallowUnknownFields()
	if err := d.Decode(in); err != nil {
		return domain.Errorf(domain.Invalid, "invalid message: %v", err)
	}
	return nil
}
