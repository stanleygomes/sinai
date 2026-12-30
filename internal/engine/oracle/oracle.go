// Package oracle speaks to Oracle Database, without the Instant Client.
// Reads run in a READ ONLY transaction; a function of the database with an
// autonomous transaction escapes it, so a user that only reads matters.
package oracle

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"reflect"
	"strings"
	"time"

	driver "github.com/sijms/go-ora/v3"
	"github.com/sijms/go-ora/v3/network"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
	"github.com/stanleygomes/sinai/internal/engine/sqldb"
	"github.com/stanleygomes/sinai/internal/engine/sqltext"
	"github.com/stanleygomes/sinai/internal/kit/datetime"
	"github.com/stanleygomes/sinai/internal/kit/escape"
)

// Engine is Oracle.
type Engine struct{}

var dialect = sqltext.Dialect{
	QQuote: true, Blocks: true,
	// Packages can open files, call other servers or commit on their own.
	Risky: []string{"DBMS_*", "UTL_*", "HTTPURITYPE", "OWA_*", "NEXTVAL", "FUNCTION", "PROCEDURE", "PRAGMA"},
}

// Spec presents the engine.
func (Engine) Spec() engine.Spec {
	return engine.Spec{
		Kind: "oracle", Label: "Oracle", Port: 1521, Guarded: true,
		Schemes: []string{"oracle"}, Example: "select * from customers fetch first 5 rows only",
	}
}

// Classify splits and classifies.
func (Engine) Classify(text string) []domain.Statement { return dialect.Classify(text) }

type dialer struct{ dial engine.Dial }

func (d dialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return d.dial(ctx, network, address)
}

// Open logs in. The database of the connection is the service name.
func (Engine) Open(ctx context.Context, t engine.Target) (engine.Session, error) {
	c := t.Connection
	// Fast login keeps a cookie that Oracle 23 refuses: with it, only the
	// first connection of the process works (go-ora 3.0.1).
	options := map[string]string{"PROGRAM": "sinai", "CONNECTION TIMEOUT": "10", "FAST LOGIN": "false", "SERVER LOCATION": "UTC"}
	if sid := c.Options["sid"]; sid != "" {
		options["SID"] = sid
	}
	if t.TLS != nil {
		options["SSL"] = "enable"
	}
	url := driver.BuildUrl(c.Host, c.Port, c.Database, t.User, t.Password.Reveal(), options)
	connector, ok := driver.NewConnector(url).(*driver.OracleConnector)
	if !ok {
		return nil, domain.Errorf(domain.Internal, "unexpected oracle connector")
	}
	connector.Dialer(dialer{t.Dial})
	if t.TLS != nil {
		connector.WithTLSConfig(t.TLS)
	}
	return sqldb.Open(ctx, connector, flavor)
}

const mine = `SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA')`

var flavor = sqldb.Flavor{
	StartRead: "SET TRANSACTION READ ONLY",
	Commits:   dialect.Commits,
	Classify:  dialect.Classify,
	Quote:     func(s string) string { return escape.Quote(s, `"`, `"`) },
	Fold:      strings.ToUpper,
	Error:     explain,
	Cell:      cell,
	CanWrite: `SELECT (SELECT COUNT(*) FROM user_tables)
		+ (SELECT COUNT(*) FROM session_privs WHERE privilege LIKE 'INSERT ANY%' OR privilege LIKE 'UPDATE ANY%' OR privilege LIKE 'DELETE ANY%' OR privilege LIKE 'CREATE%TABLE')
		+ (SELECT COUNT(*) FROM all_tab_privs WHERE grantee = USER AND privilege IN ('INSERT', 'UPDATE', 'DELETE')) FROM dual`,
	Catalog: sqldb.Catalog{
		Home: `SELECT ` + mine + ` FROM dual`,
		Objects: `SELECT o.owner, o.object_name, LOWER(o.object_type) FROM all_objects o
			WHERE o.object_type IN ('TABLE', 'VIEW') AND (o.owner = ` + mine + `
			OR o.owner IN (SELECT username FROM all_users WHERE oracle_maintained = 'N')) ORDER BY 1, 2`,
		Columns: `SELECT c.column_name, c.data_type || CASE
				WHEN c.data_type IN ('VARCHAR2', 'NVARCHAR2', 'CHAR', 'NCHAR') THEN '(' || c.char_length || ')'
				WHEN c.data_type = 'NUMBER' AND c.data_precision IS NOT NULL THEN '(' || c.data_precision || ',' || c.data_scale || ')'
				ELSE '' END, CASE WHEN c.nullable = 'Y' THEN 1 ELSE 0 END,
			CASE WHEN EXISTS (SELECT 1 FROM all_constraints k JOIN all_cons_columns kc ON kc.owner = k.owner AND kc.constraint_name = k.constraint_name
				WHERE k.constraint_type = 'P' AND k.owner = c.owner AND k.table_name = c.table_name AND kc.column_name = c.column_name) THEN 1 ELSE 0 END
			FROM all_tab_columns c WHERE c.owner = :1 AND c.table_name = :2 ORDER BY c.column_id`,
		Indexes: `SELECT i.index_name, CASE WHEN i.uniqueness = 'UNIQUE' THEN 1 ELSE 0 END, c.column_name
			FROM all_indexes i JOIN all_ind_columns c ON c.index_owner = i.owner AND c.index_name = i.index_name
			WHERE i.table_owner = :1 AND i.table_name = :2 ORDER BY 1, c.column_position`,
		ForeignKeys: `SELECT k.constraint_name, kc.column_name, p.owner || '.' || p.table_name, pc.column_name FROM all_constraints k
			JOIN all_constraints p ON p.owner = k.r_owner AND p.constraint_name = k.r_constraint_name
			JOIN all_cons_columns kc ON kc.owner = k.owner AND kc.constraint_name = k.constraint_name
			JOIN all_cons_columns pc ON pc.owner = p.owner AND pc.constraint_name = p.constraint_name AND pc.position = kc.position
			WHERE k.constraint_type = 'R' AND k.owner = :1 AND k.table_name = :2 ORDER BY 1, kc.position`,
		Definition: definition,
	},
}

func definition(ctx context.Context, q sqldb.Querier, schema, name string) (string, error) {
	rows, err := q.QueryContext(ctx, `SELECT DBMS_METADATA.GET_DDL(o.object_type, o.object_name, o.owner) FROM all_objects o
		WHERE o.owner = :1 AND o.object_name = :2 AND o.object_type IN ('TABLE', 'VIEW')`, schema, name)
	if err != nil {
		return "", nil // needs a permission; the rest of the structure still helps
	}
	defer func() { _ = rows.Close() }()
	var text sql.NullString
	if rows.Next() {
		if err := rows.Scan(&text); err != nil {
			return "", nil
		}
	}
	return strings.TrimSpace(text.String), rows.Err()
}

// cell: the driver tells no names of types. A date without a zone comes in
// UTC (SERVER LOCATION above), and one with a zone comes in its own. An interval
// is said to be text but comes as a date that lost part of it (go-ora
// 3.0.1): no value is better than a wrong one.
func cell(column *sql.ColumnType, v any) (any, bool) {
	at, ok := v.(time.Time)
	if !ok {
		return nil, false
	}
	if kind := column.ScanType(); kind != nil && kind.Kind() == reflect.String {
		return "(an interval: read it with TO_CHAR)", true
	}
	return datetime.Cell(at, at.Location() != time.UTC), true
}

func explain(err error) error {
	var server *network.OracleError
	if !errors.As(err, &server) {
		return nil
	}
	switch server.ErrCode {
	case 1017, 28000, 28001, 1045, 28009:
		return domain.Errorf(domain.Unreachable, "the server refused the login (ORA-%05d)", server.ErrCode)
	case 1033, 1034, 1089, 3113, 3114, 3135, 12505, 12514, 12516, 12518, 12528:
		return domain.Errorf(domain.Unreachable, "the database is not up, or is not in this server (ORA-%05d)", server.ErrCode)
	case 1466:
		return domain.Errorf(domain.Database, "the table has just been changed, and a read-only transaction cannot see it yet: try again in a few seconds (ORA-01466)")
	case 1013:
		return context.DeadlineExceeded
	}
	return domain.Errorf(domain.Database, "%s", strings.TrimSpace(server.Error()))
}
