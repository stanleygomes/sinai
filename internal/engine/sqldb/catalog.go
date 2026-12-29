package sqldb

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/stanleygomes/sinai/internal/domain"
)

// Catalog holds the queries that read the structure. Those about one table
// take its schema and its name, in this order.
type Catalog struct {
	// Home gives the schema of a name that has none.
	Home string
	// Objects gives schema, name and type (table, view).
	Objects string
	// Columns gives name, type, nullable (0/1) and primary key (0/1).
	Columns string
	// Indexes gives index, unique (0/1) and column, in order.
	Indexes string
	// ForeignKeys gives key, column, referenced table and column, in order.
	ForeignKeys string
	// Definition writes the CREATE statement; nil when the server does not.
	Definition func(ctx context.Context, q Querier, schema, name string) (string, error)
}

// Objects lists tables and views.
func (s *Session) Objects(ctx context.Context) ([]domain.Object, error) {
	var out []domain.Object
	err := s.reading(ctx, func(tx *sql.Tx) error {
		return each(ctx, tx, s.f.Catalog.Objects, nil, func(r []string) {
			out = append(out, domain.Object{Schema: r[0], Name: r[1], Type: r[2]})
		})
	})
	return out, err
}

// Describe reads the structure of a table or view.
func (s *Session) Describe(ctx context.Context, name string) (domain.Table, error) {
	var t domain.Table
	err := s.reading(ctx, func(tx *sql.Tx) error {
		schema, table, err := s.place(ctx, tx, name)
		if err != nil {
			return err
		}
		t.Object = domain.Object{Schema: schema, Name: table, Type: "table"}
		if err := s.columns(ctx, tx, &t); err != nil {
			return err
		}
		if len(t.Columns) == 0 {
			return domain.Errorf(domain.NotFound, "no table or view called %s", name)
		}
		if err := s.links(ctx, tx, &t); err != nil {
			return err
		}
		if s.f.Catalog.Definition != nil {
			t.Definition, err = s.f.Catalog.Definition(ctx, tx, schema, table)
		}
		return err
	})
	return t, err
}

func (s *Session) columns(ctx context.Context, q Querier, t *domain.Table) error {
	return each(ctx, q, s.f.Catalog.Columns, []any{t.Schema, t.Name}, func(r []string) {
		t.Columns = append(t.Columns, domain.Column{Name: r[0], Type: r[1], Nullable: r[2] == "1", PrimaryKey: r[3] == "1"})
	})
}

func (s *Session) links(ctx context.Context, q Querier, t *domain.Table) error {
	args := []any{t.Schema, t.Name}
	err := each(ctx, q, s.f.Catalog.Indexes, args, func(r []string) {
		last := len(t.Indexes) - 1
		if last < 0 || t.Indexes[last].Name != r[0] {
			t.Indexes = append(t.Indexes, domain.Index{Name: r[0], Unique: r[1] == "1"})
			last++
		}
		t.Indexes[last].Columns = append(t.Indexes[last].Columns, r[2])
	})
	if err != nil {
		return err
	}
	return each(ctx, q, s.f.Catalog.ForeignKeys, args, func(r []string) {
		last := len(t.ForeignKeys) - 1
		if last < 0 || t.ForeignKeys[last].Name != r[0] {
			t.ForeignKeys = append(t.ForeignKeys, domain.ForeignKey{Name: r[0], Table: r[2]})
			last++
		}
		key := &t.ForeignKeys[last]
		key.Columns, key.References = append(key.Columns, r[1]), append(key.References, r[3])
	})
}

// place splits "schema.table", with or without quotes. Without a schema it
// is the one of the login.
func (s *Session) place(ctx context.Context, q Querier, name string) (schema, table string, err error) {
	parts, err := s.path(name)
	if err != nil {
		return "", "", err
	}
	if len(parts) == 2 {
		return parts[0], parts[1], nil
	}
	err = each(ctx, q, s.f.Catalog.Home, nil, func(r []string) { schema = r[0] })
	return schema, parts[0], err
}

func (s *Session) path(name string) ([]string, error) {
	var parts []string
	rest := strings.TrimSpace(name)
	for rest != "" {
		part, after, err := s.part(rest)
		if err != nil {
			return nil, err
		}
		parts = append(parts, part)
		if after != "" && after[0] != '.' {
			return nil, domain.Errorf(domain.Invalid, "invalid table name %q", name)
		}
		rest = strings.TrimPrefix(after, ".")
	}
	if len(parts) == 0 || len(parts) > 2 {
		return nil, domain.Errorf(domain.Invalid, "invalid table name %q: use table or schema.table", name)
	}
	return parts, nil
}

func (s *Session) part(rest string) (part, after string, err error) {
	closing, quoted := map[byte]string{'"': `"`, '`': "`", '[': "]"}[rest[0]]
	if quoted {
		end := strings.Index(rest[1:], closing)
		if end < 0 {
			return "", "", domain.Errorf(domain.Invalid, "a quote never ends in %q", rest)
		}
		return rest[1 : end+1], rest[end+2:], nil
	}
	end := strings.IndexByte(rest, '.')
	if end < 0 {
		end = len(rest)
	}
	part = rest[:end]
	if s.f.Fold != nil && part == strings.ToLower(part) {
		part = s.f.Fold(part)
	}
	return part, rest[end:], nil
}

// Everything selects a whole table.
func (s *Session) Everything(_ context.Context, name string) (string, error) {
	parts, err := s.path(name)
	if err != nil {
		return "", err
	}
	for i, p := range parts {
		parts[i] = s.f.Quote(p)
	}
	return "SELECT * FROM " + strings.Join(parts, "."), nil
}

// each runs a catalog query and gives every row as text.
func each(ctx context.Context, q Querier, query string, args []any, use func([]string)) error {
	if query == "" {
		return nil
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	names, err := rows.Columns()
	if err != nil {
		return err
	}
	for rows.Next() {
		cells, targets := make([]any, len(names)), make([]any, len(names))
		for i := range cells {
			targets[i] = &cells[i]
		}
		if err := rows.Scan(targets...); err != nil {
			return err
		}
		row := make([]string, len(cells))
		for i, c := range cells {
			row[i] = plainText(c)
		}
		use(row)
	}
	return rows.Err()
}

func plainText(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case []byte:
		return string(v)
	case bool:
		if v {
			return "1"
		}
		return "0"
	}
	return fmt.Sprint(v)
}
