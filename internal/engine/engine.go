// Package engine is the contract every database follows. A new database is
// a new package here that passes the battery in enginetest; nothing outside
// this folder names a database.
package engine

import (
	"context"
	"crypto/tls"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"os"

	"github.com/stanleygomes/sinai/internal/domain"
)

// Dial opens a network connection, directly or through SSH.
type Dial func(ctx context.Context, network, address string) (net.Conn, error)

// Target is where and as whom to connect.
type Target struct {
	Connection domain.Connection
	User       string
	Password   domain.Secret
	// ReadOnly: nothing sent through this session may write.
	ReadOnly bool
	Dial     Dial
	// TLS is nil when the connection has TLS off.
	TLS *tls.Config
}

// Spec presents an engine.
type Spec struct {
	Kind  domain.Kind
	Label string
	// Port is the usual one; zero for a file.
	Port int
	// File: the database is a file, and there is no server or user.
	File bool
	// Guarded: the server does not refuse writes in a read, so a database
	// user that can only read is the real guarantee.
	Guarded bool
	// PlainLogin: without TLS, whoever answers on the port gets the password.
	PlainLogin bool
	// Schemes are the URL schemes it answers to.
	Schemes []string
	// Example is a statement that reads, for the documentation.
	Example string
}

// Engine is one database.
type Engine interface {
	Spec() Spec
	// Classify splits a text into statements and tells what each one does.
	Classify(text string) []domain.Statement
	// Open logs in.
	Open(ctx context.Context, t Target) (Session, error)
}

// Session is a logged-in connection. It may be used by several calls at once.
type Session interface {
	// Read runs one statement without letting it change anything.
	Read(ctx context.Context, statement string, sink domain.Sink) error
	// Write runs the statements in one transaction: all stay or none does.
	Write(ctx context.Context, statements []string, limit int) ([]domain.Result, error)
	// Objects lists what has rows.
	Objects(ctx context.Context) ([]domain.Object, error)
	// Describe tells how one object is made.
	Describe(ctx context.Context, name string) (domain.Table, error)
	// Everything is the statement that reads a whole object.
	Everything(ctx context.Context, name string) (string, error)
	// CanWrite tells whether this login could change data, whatever Sinai does.
	CanWrite(ctx context.Context) (bool, error)
	// Close logs out.
	Close() error
}

// OnlyReads refuses a statement that is not one single read. Every session
// checks it again, even though the policy already did.
func OnlyReads(statements []domain.Statement) error {
	if worst := domain.Worst(statements); worst.Class != domain.ClassRead {
		return domain.Errorf(domain.Denied, "not a read (%s)", worst.Class)
	}
	if len(statements) != 1 {
		return domain.Errorf(domain.Invalid, "one statement at a time when reading")
	}
	return nil
}

// Unconfirmed is for a change that was sent and whose answer was lost: only
// the server knows whether it was saved, and to repeat it could do it twice.
func Unconfirmed(err error) error {
	if code := domain.CodeOf(err); err != nil && (code == domain.Unreachable || code == domain.Timeout) {
		return domain.Errorf(code, "%s; the change may have been saved or not: look at the data before you send it again", err.Error())
	}
	return err
}

// Failure turns an error of a driver into one that can be shown.
func Failure(err error) error {
	var known *domain.Error
	var network net.Error
	var op *net.OpError
	switch {
	case err == nil, errors.As(err, &known):
		return err
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return domain.Errorf(domain.Timeout, "the statement took too long and was stopped")
	case errors.Is(err, context.Canceled):
		return domain.Errorf(domain.Timeout, "the statement was cancelled")
	case errors.As(err, &op), errors.As(err, &network), errors.Is(err, driver.ErrBadConn),
		errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return domain.Errorf(domain.Unreachable, "the database server did not answer")
	}
	return domain.Errorf(domain.Database, "%s", err.Error())
}
