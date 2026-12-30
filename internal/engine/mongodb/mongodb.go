// Package mongodb speaks to MongoDB, in the language of its shell. The
// server has no read-only mode: a read is one of a short list of methods. A
// database user with the read role is the real guarantee.
package mongodb

import (
	"context"
	"errors"
	"net"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
)

// Engine is MongoDB.
type Engine struct{}

// Spec presents the engine.
func (Engine) Spec() engine.Spec {
	return engine.Spec{
		Kind: "mongodb", Label: "MongoDB", Port: 27017, Guarded: true,
		Schemes: []string{"mongodb"}, Example: "db.customers.find({city: 'Lisbon'}).limit(5)",
	}
}

// Classify splits and classifies.
func (Engine) Classify(text string) []domain.Statement { return classify(text) }

type dialer struct{ dial engine.Dial }

func (d dialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return d.dial(ctx, network, address)
}

// Open logs in. Options: auth_source (admin) and replica_set.
func (Engine) Open(ctx context.Context, t engine.Target) (engine.Session, error) {
	c := t.Connection
	if c.Database == "" {
		return nil, domain.Errorf(domain.Invalid, "a MongoDB connection needs a database")
	}
	o := options.Client().
		SetHosts([]string{net.JoinHostPort(c.Host, strconv.Itoa(c.Port))}).
		SetDialer(dialer{t.Dial}).SetAppName("sinai").SetMaxPoolSize(4).
		SetServerSelectionTimeout(10 * time.Second).SetTLSConfig(t.TLS)
	if set := c.Options["replica_set"]; set != "" {
		o.SetReplicaSet(set)
	} else {
		o.SetDirect(true)
	}
	if t.User != "" {
		source := c.Options["auth_source"]
		if source == "" {
			source = "admin"
		}
		// Only the login that never sends the password.
		o.SetAuth(options.Credential{AuthMechanism: "SCRAM-SHA-256", AuthSource: source, Username: t.User, Password: t.Password.Reveal()})
		if c.Options["auth"] == "scram-sha-1" {
			o.Auth.AuthMechanism = "SCRAM-SHA-1"
		}
	}
	client, err := mongo.Connect(o)
	if err != nil {
		return nil, failure(err)
	}
	if err := client.Ping(ctx, nil); err != nil {
		_ = client.Disconnect(context.WithoutCancel(ctx))
		return nil, failure(err)
	}
	return &session{client: client, db: client.Database(c.Database)}, nil
}

func failure(err error) error {
	var command mongo.CommandError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &command) && command.Code != 0: // without a code, it is the network
		switch command.Code {
		case 18:
			return domain.Errorf(domain.Unreachable, "the server refused the login (18)")
		case noTransactions:
			return domain.Errorf(domain.Invalid, "this server has no transactions (it is not a replica set): send each statement alone")
		case 251, 290:
			return domain.Errorf(domain.Timeout, "the server gave up the transaction, usually for taking over a minute, and undid it: make the change in parts")
		case 50:
			return domain.Errorf(domain.Timeout, "the statement took too long and was stopped")
		}
		return domain.Errorf(domain.Database, "%s (%d)", command.Message, command.Code)
	case mongo.IsTimeout(err):
		return domain.Errorf(domain.Timeout, "the server took too long to answer")
	case mongo.IsNetworkError(err):
		return domain.Errorf(domain.Unreachable, "the database server did not answer")
	}
	return engine.Failure(err)
}
