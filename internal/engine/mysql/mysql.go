// Package mysql speaks to MySQL and MariaDB. Reads run in a READ ONLY
// transaction, and the driver sends one statement per message.
package mysql

import (
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"net"
	"strconv"
	"time"

	driver "github.com/go-sql-driver/mysql"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
	"github.com/stanleygomes/sinai/internal/engine/sqldb"
	"github.com/stanleygomes/sinai/internal/engine/sqltext"
	"github.com/stanleygomes/sinai/internal/kit/escape"
)

// Engine is MySQL, or MariaDB.
type Engine struct{ MariaDB bool }

var dialect = sqltext.Dialect{
	Backslash: true, Hash: true, DashNeedsSpace: true,
	Risky: []string{"LOAD_FILE", "GET_LOCK", "RELEASE_LOCK", "RELEASE_ALL_LOCKS", "SYS_EXEC", "SYS_EVAL", "OUTFILE", "DUMPFILE", "NEXTVAL", "SETVAL"},
}

// Spec presents the engine.
func (e Engine) Spec() engine.Spec {
	s := engine.Spec{
		Kind: "mysql", Label: "MySQL", Port: 3306, PlainLogin: true,
		Schemes: []string{"mysql"}, Example: "select * from customers limit 5",
	}
	if e.MariaDB {
		s.Kind, s.Label, s.Schemes = "mariadb", "MariaDB", []string{"mariadb"}
	}
	return s
}

// Classify splits and classifies.
func (Engine) Classify(text string) []domain.Statement { return dialect.Classify(text) }

// Open logs in.
func (e Engine) Open(ctx context.Context, t engine.Target) (engine.Session, error) {
	c := driver.NewConfig()
	c.User, c.Passwd, c.DBName = t.User, t.Password.Reveal(), t.Connection.Database
	c.Net, c.Addr = "tcp", net.JoinHostPort(t.Connection.Host, strconv.Itoa(t.Connection.Port))
	c.DialFunc, c.TLS, c.Timeout = t.Dial, t.TLS, 10*time.Second
	c.Logger = silent{}
	// The classifier reads quotes in one way, so the server must too.
	c.Params = map[string]string{"sql_mode": "REPLACE(REPLACE(@@sql_mode,'NO_BACKSLASH_ESCAPES',''),'ANSI_QUOTES','')"}
	if t.ReadOnly && !e.MariaDB {
		c.Params["max_execution_time"] = "600000"
	}
	connector, err := driver.NewConnector(c)
	if err != nil {
		return nil, engine.Failure(err)
	}
	return sqldb.Open(ctx, connector, flavor)
}

// silent: the driver would write to standard error on its own.
type silent struct{}

func (silent) Print(...any) {}

const writes = `('INSERT', 'UPDATE', 'DELETE', 'DROP', 'ALTER', 'CREATE')`

var flavor = sqldb.Flavor{
	ReadOnlyTx: true,
	Commits:    dialect.Commits,
	Classify:   dialect.Classify,
	Quote:      func(s string) string { return escape.Quote(s, "`", "`") },
	Error:      explain,
	Self:       `SELECT CONNECTION_ID()`,
	Kill:       func(id int64) string { return "KILL " + strconv.FormatInt(id, 10) },
	CanWrite: `SELECT (SELECT COUNT(*) FROM information_schema.user_privileges WHERE privilege_type IN ` + writes + `)
		+ (SELECT COUNT(*) FROM information_schema.schema_privileges WHERE privilege_type IN ` + writes + `)
		+ (SELECT COUNT(*) FROM information_schema.table_privileges WHERE privilege_type IN ` + writes + `)`,
	Catalog: sqldb.Catalog{
		Home: `SELECT DATABASE()`,
		Objects: `SELECT table_schema, table_name, CASE WHEN table_type LIKE '%VIEW' THEN 'view' ELSE 'table' END
			FROM information_schema.tables WHERE table_schema NOT IN ('mysql', 'information_schema', 'performance_schema', 'sys')
			ORDER BY 1, 2`,
		Columns: `SELECT column_name, column_type, CASE WHEN is_nullable = 'YES' THEN 1 ELSE 0 END,
			CASE WHEN column_key = 'PRI' THEN 1 ELSE 0 END
			FROM information_schema.columns WHERE table_schema = ? AND table_name = ? ORDER BY ordinal_position`,
		Indexes: `SELECT index_name, CASE WHEN non_unique = 0 THEN 1 ELSE 0 END, COALESCE(column_name, '(expression)')
			FROM information_schema.statistics WHERE table_schema = ? AND table_name = ? ORDER BY index_name, seq_in_index`,
		ForeignKeys: `SELECT constraint_name, column_name, CONCAT(referenced_table_schema, '.', referenced_table_name), referenced_column_name
			FROM information_schema.key_column_usage WHERE table_schema = ? AND table_name = ?
			AND referenced_table_name IS NOT NULL ORDER BY constraint_name, ordinal_position`,
		Definition: definition,
	},
}

func definition(ctx context.Context, q sqldb.Querier, schema, name string) (string, error) {
	rows, err := q.QueryContext(ctx, "SHOW CREATE TABLE "+escape.Quote(schema, "`", "`")+"."+escape.Quote(name, "`", "`"))
	if err != nil {
		return "", nil // without the permission, the rest of the structure still helps
	}
	defer func() { _ = rows.Close() }()
	names, err := rows.Columns()
	if err != nil || !rows.Next() {
		return "", err
	}
	cells, targets := make([]sql.NullString, len(names)), make([]any, len(names))
	for i := range cells {
		targets[i] = &cells[i]
	}
	if err := rows.Scan(targets...); err != nil || len(cells) < 2 {
		return "", err
	}
	return cells[1].String, rows.Err()
}

func explain(err error) error {
	var server *driver.MySQLError
	if errors.Is(err, driver.ErrInvalidConn) {
		return sqldriver.ErrBadConn // the server closed it
	}
	if !errors.As(err, &server) {
		return nil
	}
	switch server.Number {
	case 1044, 1045, 1698, 1130, 1129:
		return domain.Errorf(domain.Unreachable, "the server refused the login (%d)", server.Number)
	case 3024, 1969:
		return context.DeadlineExceeded
	}
	return domain.Errorf(domain.Database, "%s (%d)", server.Message, server.Number)
}
