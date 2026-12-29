// Package sqlite opens SQLite files. A read opens the file read-only, so
// there is nothing to write to.
package sqlite

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"

	driver "modernc.org/sqlite"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
	"github.com/stanleygomes/sinai/internal/engine/sqldb"
	"github.com/stanleygomes/sinai/internal/engine/sqltext"
	"github.com/stanleygomes/sinai/internal/kit/escape"
)

// Engine is SQLite.
type Engine struct{}

var dialect = sqltext.Dialect{
	Brackets:    true,
	Risky:       []string{"LOAD_EXTENSION", "WRITEFILE", "READFILE", "EDIT"},
	ReadPragmas: []string{"TABLE_INFO", "TABLE_XINFO", "TABLE_LIST", "INDEX_LIST", "INDEX_INFO", "INDEX_XINFO", "FOREIGN_KEY_LIST", "DATABASE_LIST", "COLLATION_LIST"},
}

// Spec presents the engine.
func (Engine) Spec() engine.Spec {
	return engine.Spec{
		Kind: "sqlite", Label: "SQLite", File: true,
		Schemes: []string{"sqlite", "file"}, Example: "select * from customers limit 5",
	}
}

// Classify splits and classifies.
func (Engine) Classify(text string) []domain.Statement { return dialect.Classify(text) }

// Open opens the file, which must exist.
func (Engine) Open(ctx context.Context, t engine.Target) (engine.Session, error) {
	path := t.Connection.Database
	if !filepath.IsAbs(path) {
		return nil, domain.Errorf(domain.Invalid, "the file of a SQLite connection must be an absolute path")
	}
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return nil, domain.Errorf(domain.Unreachable, "the Sinai service cannot open the database file: it is missing, or its user has no access")
	}
	query := url.Values{"mode": {"rw"}, "_pragma": {"busy_timeout(5000)", "trusted_schema(0)"}}
	if t.ReadOnly {
		query["mode"] = []string{"ro"}
		query["_pragma"] = append(query["_pragma"], "query_only(1)")
	}
	connector, err := driver.NewConnector((&url.URL{Scheme: "file", Path: path, RawQuery: query.Encode()}).String())
	if err != nil {
		return nil, engine.Failure(err)
	}
	return sqldb.Open(ctx, connector, flavor)
}

var flavor = sqldb.Flavor{
	Classify: dialect.Classify,
	Quote:    func(s string) string { return escape.Quote(s, `"`, `"`) },
	Catalog: sqldb.Catalog{
		Home: `SELECT 'main'`,
		Objects: `SELECT 'main', name, type FROM sqlite_schema WHERE type IN ('table', 'view')
			AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY name`,
		Columns: `SELECT name, type, CASE WHEN "notnull" = 1 OR pk > 0 THEN 0 ELSE 1 END, CASE WHEN pk > 0 THEN 1 ELSE 0 END
			FROM pragma_table_info(?2, ?1) ORDER BY cid`,
		Indexes: `SELECT l.name, l."unique", COALESCE(i.name, '(expression)') FROM pragma_index_list(?2, ?1) l
			JOIN pragma_index_info(l.name) i ORDER BY l.name, i.seqno`,
		ForeignKeys: `SELECT 'fk' || id, "from", "table", COALESCE("to", 'rowid') FROM pragma_foreign_key_list(?2, ?1) ORDER BY id, seq`,
		Definition:  definition,
	},
}

func definition(ctx context.Context, q sqldb.Querier, _, name string) (string, error) {
	rows, err := q.QueryContext(ctx, `SELECT sql FROM sqlite_schema WHERE name = ? AND type IN ('table', 'view')`, name)
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	var text sql.NullString
	if rows.Next() {
		if err := rows.Scan(&text); err != nil {
			return "", err
		}
	}
	return text.String, rows.Err()
}
