// Package client is how the interfaces talk to the service. It decides
// nothing.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"path/filepath"
	"syscall"
	"time"

	"github.com/stanleygomes/sinai/internal/api/wire"
	"github.com/stanleygomes/sinai/internal/domain"
)

// ErrDown tells that no service answers.
var ErrDown = errors.New("the Sinai service is not running (sudo systemctl start sinai)")

// ErrNotAdmin tells that this user cannot open the admin socket.
var ErrNotAdmin = errors.New("only the administrator can do this: use sudo")

// Client talks to one socket.
type Client struct {
	http *http.Client
	via  string
}

func open(socket, via string) *Client {
	return &Client{via: via, http: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}}}
}

// Agent opens the socket that everyone uses, in the folder run.
func Agent(run, via string) *Client { return open(filepath.Join(run, "agent.sock"), via) }

// Admin opens the socket of the administrator.
func Admin(run string) *Client { return open(filepath.Join(run, "admin.sock"), "cli") }

func (c *Client) send(ctx context.Context, path string, in any) (io.ReadCloser, error) {
	var body bytes.Buffer
	if err := wire.Write(&body, in); err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://sinai"+path, &body)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(wire.HeaderVia, c.via)
	answer, err := c.http.Do(r)
	switch {
	case errors.Is(err, fs.ErrPermission):
		return nil, ErrNotAdmin
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ECONNREFUSED):
		return nil, ErrDown
	case err != nil:
		return nil, err
	case answer.StatusCode == http.StatusOK:
		return answer.Body, nil
	}
	defer func() { _ = answer.Body.Close() }()
	var f wire.Failure
	if err := json.NewDecoder(answer.Body).Decode(&f); err != nil {
		return nil, domain.Errorf(domain.Internal, "unexpected answer of the service: %s", answer.Status)
	}
	return nil, &domain.Error{Code: f.Code, Message: f.Message}
}

// Call sends in to a path and reads the answer.
func Call[Out any](ctx context.Context, c *Client, path string, in any) (Out, error) {
	var out Out
	body, err := c.send(ctx, path, in)
	if err != nil {
		return out, err
	}
	defer func() { _ = body.Close() }()
	err = json.NewDecoder(body).Decode(&out)
	return out, err
}

// Export reads a table or a query to its end, line by line. An answer cut in
// the middle is a failure.
func (c *Client) Export(ctx context.Context, in wire.Statement, use func(wire.Line) error) error {
	body, err := c.send(ctx, wire.PathExport, in)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	d := json.NewDecoder(body)
	for {
		var line wire.Line
		if err := d.Decode(&line); err != nil {
			return domain.Errorf(domain.Internal, "the export was cut before its end")
		}
		if line.Failure != nil {
			return &domain.Error{Code: line.Failure.Code, Message: line.Failure.Message}
		}
		if line.End {
			return nil
		}
		if err := use(line); err != nil {
			return err
		}
	}
}

// Wait polls a request until it has an answer, or for a time (0: no limit).
func (c *Client) Wait(ctx context.Context, r wire.Request, limit time.Duration) (wire.Request, error) {
	var over <-chan time.Time
	if limit > 0 {
		over = time.After(limit)
	}
	for r.Status == "pending" || r.Status == "running" {
		select {
		case <-ctx.Done():
			return r, ctx.Err()
		case <-over:
			return r, nil
		case <-time.After(500 * time.Millisecond):
		}
		next, err := Call[wire.Request](ctx, c, wire.PathRequest, wire.ID{ID: r.ID})
		if err != nil {
			return r, err
		}
		r = next
	}
	return r, nil
}
