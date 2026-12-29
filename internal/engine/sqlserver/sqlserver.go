// Package sqlserver speaks to Microsoft SQL Server. The server has no
// read-only transaction: a read is one that the classifier recognizes, in a
// transaction that is always undone. A database user that can only read is
// the real guarantee.
package sqlserver

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"net"
	"time"

	driver "github.com/microsoft/go-mssqldb"
	"github.com/microsoft/go-mssqldb/msdsn"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
	"github.com/stanleygomes/sinai/internal/engine/sqldb"
	"github.com/stanleygomes/sinai/internal/engine/sqltext"
	"github.com/stanleygomes/sinai/internal/kit/escape"
)

// Engine is SQL Server.
type Engine struct{}

var dialect = sqltext.Dialect{
	Brackets: true, Nested: true, Batch: true,
	Risky: []string{"OPENROWSET", "OPENQUERY", "OPENDATASOURCE", "OPENXML", "XP_*", "SP_*", "NEXT", "FN_GET_AUDIT_FILE", "FN_XE_FILE_TARGET_READ_FILE", "FN_TRACE_GETTABLE"},
}

// Spec presents the engine.
func (Engine) Spec() engine.Spec {
	return engine.Spec{
		Kind: "sqlserver", Label: "SQL Server", Port: 1433, Guarded: true, PlainLogin: true,
		Schemes: []string{"sqlserver", "mssql"}, Example: "select top 5 * from customers",
	}
}

// Classify splits and classifies.
func (Engine) Classify(text string) []domain.Statement { return dialect.Classify(text) }

// Open logs in.
func (Engine) Open(ctx context.Context, t engine.Target) (engine.Session, error) {
	c, err := msdsn.Parse("sqlserver://localhost?encrypt=true")
	if err != nil {
		return nil, engine.Failure(err)
	}
	c.Host, c.Port, c.Database = t.Connection.Host, uint64(t.Connection.Port), t.Connection.Database //nolint:gosec // Connection.Check limits the port
	c.User, c.Password, c.AppName = t.User, t.Password.Reveal(), "sinai"
	c.HostInCertificateProvided = true
	if t.TLS != nil {
		c.TLSConfig = t.TLS.Clone()
		c.Encryption = msdsn.EncryptionRequired
	} else {
		// The login still travels encrypted, only without checking the server.
		c.TLSConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // only for this machine or through SSH (domain.Connection.Check)
		c.Encryption = msdsn.EncryptionOff
	}
	c.TLSConfig.DynamicRecordSizingDisabled = true
	connector := driver.NewConnectorConfig(c)
	connector.Dialer = dialer{t}
	return sqldb.Open(ctx, connector, flavor)
}

// dialer also resolves the name on the other side of the tunnel.
type dialer struct{ t engine.Target }

func (d dialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return d.t.Dial(ctx, network, address)
}

func (d dialer) HostName() string { return d.t.Connection.Host }

var flavor = sqldb.Flavor{
	Classify: dialect.Classify,
	Quote:    func(s string) string { return escape.Quote(s, "[", "]") },
	Error:    explain,
	Cell:     cell,
	CanWrite: `SELECT CASE WHEN HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', 'INSERT') = 1
		OR HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', 'UPDATE') = 1 OR HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', 'DELETE') = 1
		OR EXISTS (SELECT 1 FROM sys.tables t WHERE HAS_PERMS_BY_NAME(QUOTENAME(SCHEMA_NAME(t.schema_id)) + '.' + QUOTENAME(t.name), 'OBJECT', 'INSERT') = 1)
		THEN 1 ELSE 0 END`,
	Catalog: sqldb.Catalog{
		Home: `SELECT SCHEMA_NAME()`,
		Objects: `SELECT TABLE_SCHEMA, TABLE_NAME, CASE WHEN TABLE_TYPE = 'VIEW' THEN 'view' ELSE 'table' END
			FROM INFORMATION_SCHEMA.TABLES ORDER BY 1, 2`,
		Columns: `SELECT c.name, TYPE_NAME(c.user_type_id) + CASE
				WHEN TYPE_NAME(c.system_type_id) IN ('varchar', 'char', 'varbinary', 'binary') THEN '(' + IIF(c.max_length = -1, 'max', CAST(c.max_length AS varchar)) + ')'
				WHEN TYPE_NAME(c.system_type_id) IN ('nvarchar', 'nchar') THEN '(' + IIF(c.max_length = -1, 'max', CAST(c.max_length / 2 AS varchar)) + ')'
				WHEN TYPE_NAME(c.system_type_id) IN ('decimal', 'numeric') THEN '(' + CAST(c.precision AS varchar) + ',' + CAST(c.scale AS varchar) + ')'
				ELSE '' END, c.is_nullable,
			CASE WHEN EXISTS (SELECT 1 FROM sys.indexes i JOIN sys.index_columns k ON k.object_id = i.object_id AND k.index_id = i.index_id
				WHERE i.object_id = c.object_id AND i.is_primary_key = 1 AND k.column_id = c.column_id) THEN 1 ELSE 0 END
			FROM sys.columns c JOIN sys.objects o ON o.object_id = c.object_id
			WHERE SCHEMA_NAME(o.schema_id) = @p1 AND o.name = @p2 ORDER BY c.column_id`,
		Indexes: `SELECT i.name, i.is_unique, c.name FROM sys.indexes i
			JOIN sys.index_columns k ON k.object_id = i.object_id AND k.index_id = i.index_id AND k.is_included_column = 0
			JOIN sys.columns c ON c.object_id = k.object_id AND c.column_id = k.column_id
			JOIN sys.objects o ON o.object_id = i.object_id
			WHERE SCHEMA_NAME(o.schema_id) = @p1 AND o.name = @p2 AND i.name IS NOT NULL ORDER BY i.name, k.key_ordinal`,
		ForeignKeys: `SELECT f.name, c.name, SCHEMA_NAME(r.schema_id) + '.' + r.name, rc.name FROM sys.foreign_keys f
			JOIN sys.foreign_key_columns k ON k.constraint_object_id = f.object_id
			JOIN sys.columns c ON c.object_id = k.parent_object_id AND c.column_id = k.parent_column_id
			JOIN sys.columns rc ON rc.object_id = k.referenced_object_id AND rc.column_id = k.referenced_column_id
			JOIN sys.objects r ON r.object_id = f.referenced_object_id JOIN sys.objects o ON o.object_id = f.parent_object_id
			WHERE SCHEMA_NAME(o.schema_id) = @p1 AND o.name = @p2 ORDER BY f.name, k.constraint_column_id`,
	},
}

func cell(column *sql.ColumnType, v any) (any, bool) {
	typeName := column.DatabaseTypeName()
	if at, ok := v.(time.Time); ok && typeName == "TIME" {
		return at.Format("15:04:05.9999999"), true
	}
	if raw, ok := v.([]byte); ok && typeName == "UNIQUEIDENTIFIER" {
		var id driver.UniqueIdentifier
		if err := id.Scan(raw); err == nil {
			return id.String(), true
		}
	}
	return nil, false
}

func explain(err error) error {
	var server driver.Error
	if !errors.As(err, &server) {
		return nil
	}
	if server.Number == 18456 || server.Number == 4060 {
		return domain.Errorf(domain.Unreachable, "the server refused the login (%d)", server.Number)
	}
	return domain.Errorf(domain.Database, "%s (%d)", server.Message, server.Number)
}
