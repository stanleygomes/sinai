// Package postgres speaks to PostgreSQL. Reads run in a READ ONLY
// transaction, one statement per message: the server itself refuses the rest.
package postgres

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
	"github.com/stanleygomes/sinai/internal/engine/sqldb"
	"github.com/stanleygomes/sinai/internal/engine/sqltext"
	"github.com/stanleygomes/sinai/internal/kit/escape"
)

// Engine is PostgreSQL.
type Engine struct{}

var dialect = sqltext.Dialect{
	Dollar: true, Nested: true,
	// They act outside the transaction, or read files of the server.
	Risky: []string{
		"DBLINK*", "PG_READ_*", "PG_LS_*", "PG_STAT_FILE", "LO_IMPORT", "LO_EXPORT", "PG_TERMINATE_BACKEND",
		"PG_CANCEL_BACKEND", "PG_RELOAD_CONF", "PG_ROTATE_LOGFILE", "PG_SWITCH_WAL", "PG_ADVISORY_*",
		"PG_TRY_ADVISORY_*", "SET_CONFIG", "PG_NOTIFY", "PG_PROMOTE", "PG_LOGICAL_*", "PG_CREATE_*", "PG_DROP_*",
		"QUERY_TO_XML*", "PG_FILE_*", "PG_SIGNAL_BACKEND",
	},
}

// Spec presents the engine.
func (Engine) Spec() engine.Spec {
	return engine.Spec{
		Kind: "postgres", Label: "PostgreSQL", Port: 5432,
		Schemes: []string{"postgres", "postgresql"}, Example: "select * from customers limit 5",
	}
}

// Classify splits and classifies.
func (Engine) Classify(text string) []domain.Statement { return dialect.Classify(text) }

// Open logs in.
func (Engine) Open(ctx context.Context, t engine.Target) (engine.Session, error) {
	c := t.Connection
	// Every field is set here: nothing comes from PG* variables or files.
	config, err := pgx.ParseConfig("host=localhost user=none sslmode=disable passfile=/dev/null servicefile=/dev/null")
	if err != nil {
		return nil, engine.Failure(err)
	}
	config.Host, config.Port, config.Database = c.Host, uint16(c.Port), c.Database //nolint:gosec // Connection.Check limits the port
	if config.Database == "" {
		config.Database = "postgres"
	}
	config.User, config.Password, config.TLSConfig = t.User, t.Password.Reveal(), t.TLS
	config.Fallbacks = nil
	config.DialFunc = pgconn.DialFunc(t.Dial)
	config.LookupFunc = func(_ context.Context, host string) ([]string, error) { return []string{host}, nil }
	if t.TLS == nil {
		config.RequireAuth = "!password" // never in the open
	}
	config.RuntimeParams = map[string]string{"application_name": "sinai", "standard_conforming_strings": "on"}
	return sqldb.Open(ctx, stdlib.GetConnector(*config), flavor)
}

var flavor = sqldb.Flavor{
	ReadOnlyTx: true,
	Classify:   dialect.Classify,
	Quote:      func(s string) string { return escape.Quote(s, `"`, `"`) },
	Error:      explain,
	CanWrite: `SELECT CASE WHEN (SELECT rolsuper FROM pg_roles WHERE rolname = current_user) OR EXISTS (
		SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p') AND n.nspname NOT IN ('pg_catalog', 'information_schema')
		AND has_table_privilege(c.oid, 'INSERT, UPDATE, DELETE, TRUNCATE')) THEN 1 ELSE 0 END`,
	Catalog: sqldb.Catalog{
		Home: `SELECT current_schema()`,
		Objects: `SELECT n.nspname, c.relname, CASE WHEN c.relkind IN ('v', 'm') THEN 'view' ELSE 'table' END
			FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f') AND n.nspname NOT IN ('pg_catalog', 'information_schema')
			AND n.nspname !~ '^pg_(toast|temp)' AND has_schema_privilege(n.oid, 'USAGE') ORDER BY 1, 2`,
		Columns: `SELECT a.attname, format_type(a.atttypid, a.atttypmod), CASE WHEN a.attnotnull THEN 0 ELSE 1 END,
			CASE WHEN EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = a.attrelid AND i.indisprimary
			AND a.attnum = ANY(i.indkey)) THEN 1 ELSE 0 END
			FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = $1 AND c.relname = $2 AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum`,
		Indexes: `SELECT ic.relname, CASE WHEN i.indisunique THEN 1 ELSE 0 END, pg_get_indexdef(i.indexrelid, k.n::int, true)
			FROM pg_index i JOIN pg_class ic ON ic.oid = i.indexrelid JOIN pg_class c ON c.oid = i.indrelid
			JOIN pg_namespace n ON n.oid = c.relnamespace CROSS JOIN LATERAL generate_series(1, i.indnkeyatts) AS k(n)
			WHERE n.nspname = $1 AND c.relname = $2 ORDER BY 1, k.n`,
		ForeignKeys: `SELECT k.conname, a.attname, k.confrelid::regclass::text, fa.attname
			FROM pg_constraint k JOIN pg_class c ON c.oid = k.conrelid JOIN pg_namespace n ON n.oid = c.relnamespace
			CROSS JOIN LATERAL unnest(k.conkey, k.confkey) WITH ORDINALITY AS u(here, there, n)
			JOIN pg_attribute a ON a.attrelid = k.conrelid AND a.attnum = u.here
			JOIN pg_attribute fa ON fa.attrelid = k.confrelid AND fa.attnum = u.there
			WHERE k.contype = 'f' AND n.nspname = $1 AND c.relname = $2 ORDER BY 1, u.n`,
	},
}

func explain(err error) error {
	var server *pgconn.PgError
	if !errors.As(err, &server) {
		var connecting *pgconn.ConnectError
		if errors.As(err, &connecting) && strings.Contains(err.Error(), "auth") {
			return domain.Errorf(domain.Unreachable, "the server asked for the password in the open, and Sinai refused")
		}
		return nil
	}
	if server.Code == "57014" {
		return context.DeadlineExceeded
	}
	if strings.HasPrefix(server.Code, "57P") {
		return fmt.Errorf("the server closed the connection (%s): %w", server.Code, driver.ErrBadConn)
	}
	message := server.Message + " (" + server.Code + ")"
	if server.Hint != "" {
		message += "; hint: " + server.Hint
	}
	if strings.HasPrefix(server.Code, "28") {
		return domain.Errorf(domain.Unreachable, "the server refused the login (%s)", server.Code)
	}
	return domain.Errorf(domain.Database, "%s", message)
}
