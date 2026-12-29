package server

import (
	"context"
	"net/http"

	"github.com/stanleygomes/sinai/internal/api/wire"
	"github.com/stanleygomes/sinai/internal/core"
	"github.com/stanleygomes/sinai/internal/core/approval"
	"github.com/stanleygomes/sinai/internal/core/run"
	"github.com/stanleygomes/sinai/internal/domain"
)

// output has the shape of [wire.Execution], before it becomes JSON.
type output struct {
	Results []domain.Result `json:"results,omitempty"`
	Request *request        `json:"request,omitempty"`
}

// request is a request without what is only for the service.
type request struct {
	approval.Request
	UID     *struct{} `json:"uid,omitempty"`
	Version *struct{} `json:"version,omitempty"`
}

func show(r approval.Request) request { return request{Request: r} }

type requests struct {
	Requests []request `json:"requests"`
}

func showAll(all []approval.Request) requests {
	out := requests{Requests: make([]request, len(all))}
	for i, r := range all {
		out.Requests[i] = show(r)
	}
	return out
}

// Agent has what a user may ask.
func Agent(s *run.Service, example func(domain.Kind) string) http.Handler {
	mux := http.NewServeMux()
	route(mux, wire.PathConnections, func(_ context.Context, who core.Caller, _ wire.Empty) (wire.Connections, error) {
		all, err := s.List(who)
		out := wire.Connections{Connections: make([]wire.Connection, len(all))}
		for i, c := range all {
			out.Connections[i] = wire.Connection{
				Name: c.Name, Engine: string(c.Kind), Database: c.Database, Environment: string(c.Environment),
				Access: string(c.Level), Example: example(c.Kind),
			}
		}
		return out, err
	})
	route(mux, wire.PathTables, func(ctx context.Context, who core.Caller, in wire.About) (wire.Tables, error) {
		all, err := s.Objects(ctx, who, in.Connection)
		if all == nil {
			all = []domain.Object{}
		}
		return wire.Tables{Tables: all}, err
	})
	route(mux, wire.PathDescribe, func(ctx context.Context, who core.Caller, in wire.About) (domain.Table, error) {
		return s.Describe(ctx, who, in.Connection, in.Table)
	})
	route(mux, wire.PathQuery, func(ctx context.Context, who core.Caller, in wire.Statement) (domain.Rows, error) {
		return s.Query(ctx, who, in.Connection, in.Statement, in.Limit)
	})
	route(mux, wire.PathExecute, func(ctx context.Context, who core.Caller, in wire.Statement) (output, error) {
		done, err := s.Execute(ctx, who, in.Connection, in.Statement)
		out := output{Results: done.Results}
		if done.Request != nil {
			r := show(*done.Request)
			out.Request = &r
		}
		return out, err
	})
	route(mux, wire.PathRequests, func(_ context.Context, who core.Caller, _ wire.Empty) (requests, error) {
		return showAll(s.Requests(who)), nil
	})
	route(mux, wire.PathRequest, func(_ context.Context, who core.Caller, in wire.ID) (request, error) {
		r, err := s.Request(who, in.ID)
		return show(r), err
	})
	mux.HandleFunc("POST "+wire.PathExport, func(w http.ResponseWriter, r *http.Request) { export(s, w, r) })
	return mux
}

// lines writes an export as it is read.
type lines struct {
	w       http.ResponseWriter
	started bool
	n       int
}

func (l *lines) Columns(columns []domain.Column) error {
	l.started = true
	l.w.Header().Set("Content-Type", "application/x-ndjson")
	return wire.Write(l.w, struct {
		Columns []domain.Column `json:"columns"`
	}{columns})
}

func (l *lines) Row(cells []any) error {
	l.n++
	err := wire.Write(l.w, struct {
		Row []any `json:"row"`
	}{cells})
	if f, ok := l.w.(http.Flusher); ok && l.n%500 == 0 {
		f.Flush()
	}
	return err
}

func export(s *run.Service, w http.ResponseWriter, r *http.Request) {
	var in wire.Statement
	if err := read(w, r, &in); err != nil {
		fail(w, err)
		return
	}
	out := &lines{w: w}
	err := s.Export(r.Context(), caller(r.Context()), in.Connection, in.Statement, in.Table, out)
	switch {
	case err != nil && !out.started:
		fail(w, err)
	case err != nil:
		f := failure(err)
		_ = wire.Write(w, wire.Line{Failure: &f})
	default:
		_ = wire.Write(w, wire.Line{End: true})
	}
}
