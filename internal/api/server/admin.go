package server

import (
	"context"
	"net/http"

	"github.com/stanleygomes/sinai/internal/api/wire"
	"github.com/stanleygomes/sinai/internal/audit"
	"github.com/stanleygomes/sinai/internal/core"
	"github.com/stanleygomes/sinai/internal/core/admin"
	"github.com/stanleygomes/sinai/internal/core/run"
	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/system"
	"github.com/stanleygomes/sinai/internal/tunnel"
)

// events is the answer of the log.
type events struct {
	Events []core.Event `json:"events"`
}

func secret(text *string) *domain.Secret {
	if text == nil {
		return nil
	}
	s := domain.NewSecret(*text)
	return &s
}

// Admin has what only the administrator may ask.
func Admin(a *admin.Service, s *run.Service, log *audit.Log) http.Handler {
	mux := http.NewServeMux()
	connections(mux, a)
	servers(mux, a)
	permissions(mux, a)
	waiting(mux, s)
	route(mux, wire.PathAdminLog, func(_ context.Context, _ core.Caller, f audit.Filter) (events, error) {
		found, err := log.Search(f)
		if found == nil {
			found = []core.Event{}
		}
		return events{Events: found}, err
	})
	return mux
}

func connections(mux *http.ServeMux, a *admin.Service) {
	route(mux, wire.PathAdminConnections, func(_ context.Context, _ core.Caller, _ wire.Empty) (wire.Everything, error) {
		d := a.Catalog.All()
		return wire.Everything{Connections: d.Connections, SSH: d.SSH, Grants: d.Grants}, nil
	})
	route(mux, wire.PathAdminSave, func(_ context.Context, who core.Caller, in wire.Save) (wire.Saved, error) {
		saved, err := a.Save(who, admin.Edit{
			Name: in.Name, New: in.New, Fields: in.Fields, Password: secret(in.Password), WritePassword: secret(in.WritePassword),
		})
		return wire.Saved{Connection: saved.Connection, NeedsPassword: saved.NeedsPassword, Exposed: saved.Exposed}, err
	})
	route(mux, wire.PathAdminRemove, func(_ context.Context, who core.Caller, in wire.About) (wire.Empty, error) {
		return wire.Empty{}, a.Remove(who, in.Connection)
	})
	route(mux, wire.PathAdminTest, func(ctx context.Context, who core.Caller, in wire.About) (wire.Tested, error) {
		canWrite, err := a.Test(ctx, who, in.Connection)
		return wire.Tested{CanWrite: canWrite}, err
	})
}

func servers(mux *http.ServeMux, a *admin.Service) {
	route(mux, wire.PathAdminSSHKey, func(ctx context.Context, _ core.Caller, in wire.SSHKey) (wire.SSHKey, error) {
		key, print, err := tunnel.HostKey(ctx, in.Host, in.Port)
		return wire.SSHKey{Host: in.Host, Port: in.Port, Key: key, Fingerprint: print}, err
	})
	route(mux, wire.PathAdminSSHSave, func(_ context.Context, who core.Caller, in wire.SSHSave) (wire.Empty, error) {
		value, pass := domain.NewSecret(in.Secret), domain.NewSecret(in.Passphrase)
		if in.Profile.Auth == domain.SSHKey {
			if _, err := tunnel.CheckKey(value, pass); err != nil {
				return wire.Empty{}, err
			}
		}
		return wire.Empty{}, a.SaveSSH(who, in.Profile, value, pass)
	})
	route(mux, wire.PathAdminSSHRemove, func(_ context.Context, who core.Caller, in wire.About) (wire.Empty, error) {
		return wire.Empty{}, a.RemoveSSH(who, in.Connection)
	})
}

func permissions(mux *http.ServeMux, a *admin.Service) {
	route(mux, wire.PathAdminAllow, func(_ context.Context, who core.Caller, in wire.Grant) (domain.Grant, error) {
		uid, name, err := system.UserID(in.User)
		g := domain.Grant{UID: uid, User: name, Connection: in.Connection, Level: domain.Level(in.Level)}
		if err != nil {
			return g, err
		}
		return g, a.Allow(who, g)
	})
	route(mux, wire.PathAdminRevoke, func(_ context.Context, who core.Caller, in wire.Grant) (wire.Empty, error) {
		uid, name, err := system.UserID(in.User)
		if err != nil {
			return wire.Empty{}, err
		}
		return wire.Empty{}, a.Revoke(who, uid, name, in.Connection)
	})
}

func waiting(mux *http.ServeMux, s *run.Service) {
	route(mux, wire.PathAdminPending, func(_ context.Context, _ core.Caller, _ wire.Empty) (requests, error) {
		return showAll(s.Waiting()), nil
	})
	route(mux, wire.PathAdminRequest, func(_ context.Context, _ core.Caller, in wire.ID) (request, error) {
		r, err := s.Book.Get(in.ID)
		return show(r), err
	})
	route(mux, wire.PathAdminApprove, func(ctx context.Context, who core.Caller, in wire.ID) (request, error) {
		r, err := s.Approve(ctx, who, in.ID, in.Statement)
		return show(r), err
	})
	route(mux, wire.PathAdminReject, func(_ context.Context, who core.Caller, in wire.ID) (request, error) {
		r, err := s.Reject(who, in.ID)
		return show(r), err
	})
}
