// Package sqldb is what the SQL engines share: reading inside a transaction
// that is always undone, writing all or nothing, and turning cells into
// plain values. Each engine brings a [Flavor].
package sqldb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
)

// Querier runs a query; a *sql.Conn or a *sql.Tx.
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Flavor is what changes from one SQL server to another.
type Flavor struct {
	// ReadOnlyTx: BeginTx takes ReadOnly. StartRead runs first in a read.
	ReadOnlyTx bool
	StartRead  string
	// Commits tells whether a statement commits what is open, on a server
	// where a change of structure does; nil when none does.
	Commits  func(statement string) bool
	Classify func(string) []domain.Statement
	// Quote quotes an identifier. Fold is what the server does to a bare one.
	Quote func(string) string
	Fold  func(string) string
	// Cell converts a value the common rules do not know; nil when none.
	Cell func(column *sql.ColumnType, v any) (any, bool)
	// Error rewrites an error of the driver; nil keeps it.
	Error func(error) error
	// Self asks for the number of the connection, and Kill is the statement
	// that ends it: for a server that goes on with a statement after the
	// client leaves. Empty when it notices by itself.
	Self string
	Kill func(id int64) string
	// CanWrite gives one row with a number above zero when the login writes.
	CanWrite string
	Catalog  Catalog
}

const maxOpen = 4

// Session is a pool of connections with one login.
type Session struct {
	db *sql.DB
	f  Flavor
}

// Open checks that the login works.
func Open(ctx context.Context, connector driver.Connector, f Flavor) (*Session, error) {
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(2)
	s := &Session{db: db, f: f}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, s.fail(err)
	}
	return s, nil
}

func (s *Session) fail(err error) error {
	if err != nil && s.f.Error != nil {
		if better := s.f.Error(err); better != nil {
			err = better
		}
	}
	return engine.Failure(err)
}

// Close ends every connection.
func (s *Session) Close() error { return s.db.Close() }

// again repeats the start of a transaction while the pool gives connections
// that the server closed, as when it restarted. Nothing ran on them yet.
func (s *Session) again(begin func() error) error {
	err := begin()
	for range maxOpen {
		if err == nil || !s.stale(err) {
			break
		}
		err = begin()
	}
	return err
}

// stale: the server had closed the connection before this call.
func (s *Session) stale(err error) bool {
	if s.f.Error != nil && errors.Is(s.f.Error(err), driver.ErrBadConn) {
		return true
	}
	for _, gone := range []error{driver.ErrBadConn, io.EOF, io.ErrUnexpectedEOF, syscall.EPIPE, syscall.ECONNRESET} {
		if errors.Is(err, gone) {
			return true
		}
	}
	return false
}

// guard ends the statement in the server when ctx ends first. free is
// called when the statement is over.
func (s *Session) guard(ctx context.Context, tx *sql.Tx) (free func(), err error) {
	if s.f.Kill == nil {
		return func() {}, nil
	}
	var id int64
	if err := tx.QueryRowContext(ctx, s.f.Self).Scan(&id); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = s.db.ExecContext(ctx, s.f.Kill(id)) // it may have ended by itself
	})
	return func() { stop() }, nil
}

// reading gives a transaction that is undone at the end, whatever happens.
func (s *Session) reading(ctx context.Context, use func(*sql.Tx) error) error {
	var tx *sql.Tx
	err := s.again(func() (err error) {
		tx, err = s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: s.f.ReadOnlyTx})
		if err == nil && s.f.StartRead != "" {
			if _, err = tx.ExecContext(ctx, s.f.StartRead); err != nil {
				_ = tx.Rollback()
			}
		}
		return err
	})
	if err != nil {
		return s.fail(err)
	}
	defer func() { _ = tx.Rollback() }()
	free, err := s.guard(ctx, tx)
	if err != nil {
		return s.fail(err)
	}
	defer free()
	return s.fail(use(tx))
}

// Read runs one statement in a transaction that never commits.
func (s *Session) Read(ctx context.Context, statement string, sink domain.Sink) error {
	if err := engine.OnlyReads(s.f.Classify(statement)); err != nil {
		return err
	}
	return s.reading(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, statement)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		return s.pour(rows, sink)
	})
}

// pour hands every row to sink.
func (s *Session) pour(rows *sql.Rows, sink domain.Sink) error {
	types, err := rows.ColumnTypes()
	if err != nil {
		return err
	}
	columns := make([]domain.Column, len(types))
	for i, t := range types {
		columns[i] = domain.Column{Name: t.Name(), Type: typeName(t.DatabaseTypeName())}
	}
	if err := sink.Columns(columns); err != nil {
		return err
	}
	cells, targets := make([]any, len(types)), make([]any, len(types))
	for i := range cells {
		targets[i] = &cells[i]
	}
	for rows.Next() {
		if err := rows.Scan(targets...); err != nil {
			return err
		}
		out := make([]any, len(cells))
		for i, v := range cells {
			out[i] = s.cell(types[i], v)
		}
		if err := sink.Row(out); errors.Is(err, domain.ErrEnough) {
			return nil
		} else if err != nil {
			return err
		}
	}
	return rows.Err()
}

// typeName: of a type made in the database, as an enum, a driver may know
// only the number.
func typeName(name string) string {
	if _, err := strconv.Atoi(name); err == nil {
		return "user-defined"
	}
	return strings.ToLower(name)
}

// Write runs the statements in one transaction, on a connection that is
// thrown away: what they changed in the session does not reach the next call.
func (s *Session) Write(ctx context.Context, statements []string, limit int) ([]domain.Result, error) {
	if err := s.batch(statements); err != nil {
		return nil, err
	}
	var tx *sql.Tx
	leave := func() {}
	err := s.again(func() error {
		conn, err := s.db.Conn(ctx)
		if err != nil {
			return err
		}
		leave = func() {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			_ = conn.Close()
		}
		// Some drivers only find out that the server is gone when they ask.
		if err = conn.PingContext(ctx); err == nil {
			tx, err = conn.BeginTx(ctx, nil)
		}
		if err != nil {
			leave()
		}
		return err
	})
	if err != nil {
		return nil, s.fail(err)
	}
	defer leave()
	defer func() { _ = tx.Rollback() }()
	free, err := s.guard(ctx, tx)
	if err != nil {
		return nil, s.fail(err)
	}
	defer free()
	var out []domain.Result
	for _, statement := range statements {
		result, err := s.change(ctx, tx, statement, limit)
		if err != nil && s.f.Commits != nil && s.f.Commits(statement) {
			return nil, engine.Unconfirmed(s.fail(err))
		} else if err != nil {
			return nil, s.fail(err)
		}
		out = append(out, result)
	}
	if err := ctx.Err(); err != nil {
		return nil, s.fail(err) // the COMMIT was not sent
	}
	if err := tx.Commit(); err != nil {
		return nil, engine.Unconfirmed(s.fail(err))
	}
	return out, nil
}

// batch refuses what could not be undone together.
func (s *Session) batch(statements []string) error {
	if s.f.Commits == nil || len(statements) < 2 {
		return nil
	}
	for _, text := range statements {
		if s.f.Commits(text) {
			return domain.Errorf(domain.Invalid, "this server commits when the structure changes, so the statements could not be undone together: send each one alone")
		}
	}
	return nil
}

func (s *Session) change(ctx context.Context, tx *sql.Tx, statement string, limit int) (domain.Result, error) {
	if !givesRows(statement) {
		done, err := tx.ExecContext(ctx, statement)
		if err != nil {
			return domain.Result{}, err
		}
		n, err := done.RowsAffected()
		if err != nil || n < 0 {
			return domain.Result{}, nil // the server does not tell how many
		}
		return domain.Result{Affected: &n}, nil
	}
	rows, err := tx.QueryContext(ctx, statement)
	if err != nil {
		return domain.Result{}, err
	}
	defer func() { _ = rows.Close() }()
	keep := &engine.Keeper{Limit: limit, Drain: true}
	if err := s.pour(rows, keep); err != nil {
		return domain.Result{}, err
	}
	// A procedure may answer and only then fail: hear it to the end.
	for rows.NextResultSet() {
		for rows.Next() {
		}
	}
	if err := rows.Err(); err != nil {
		return domain.Result{}, err
	}
	return domain.Result{Rows: &keep.Rows}, nil
}

func givesRows(statement string) bool {
	words := strings.FieldsFunc(strings.ToUpper(statement), func(r rune) bool {
		return (r < 'A' || r > 'Z') && r != '_'
	})
	if len(words) == 0 {
		return false
	}
	switch words[0] {
	case "SELECT", "WITH", "VALUES", "TABLE", "SHOW", "EXPLAIN", "EXEC", "EXECUTE", "CALL":
		return true
	case "INSERT", "UPDATE", "DELETE", "MERGE":
		for _, w := range words {
			if w == "RETURNING" || w == "OUTPUT" {
				return true
			}
		}
	}
	return false
}

// CanWrite asks the server what this login may do.
func (s *Session) CanWrite(ctx context.Context) (bool, error) {
	if s.f.CanWrite == "" {
		return false, nil
	}
	var n int64
	err := s.reading(ctx, func(tx *sql.Tx) error { return tx.QueryRowContext(ctx, s.f.CanWrite).Scan(&n) })
	return n > 0, err
}
