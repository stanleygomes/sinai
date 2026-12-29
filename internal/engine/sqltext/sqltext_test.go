package sqltext

import (
	"strings"
	"testing"

	"github.com/stanleygomes/sinai/internal/domain"
)

var (
	plain  = Dialect{}
	pg     = Dialect{Dollar: true, Nested: true, Risky: []string{"DBLINK*", "PG_READ_FILE"}}
	mysql  = Dialect{Backslash: true, Hash: true, DashNeedsSpace: true}
	mssql  = Dialect{Brackets: true, Nested: true, Batch: true, Risky: []string{"OPENROWSET"}}
	oracle = Dialect{QQuote: true, Blocks: true}
	lite   = Dialect{Brackets: true, ReadPragmas: []string{"TABLE_INFO"}}
)

type cases map[string]domain.Class

func check(t *testing.T, name string, d Dialect, all cases) {
	t.Helper()
	for sql, want := range all {
		if got := domain.Worst(d.Classify(sql)); got.Class != want {
			t.Errorf("%s: %q: got %s (%s), want %s", name, sql, got.Class, got.Reason, want)
		}
	}
}

const (
	read, insert, change = domain.ClassRead, domain.ClassInsert, domain.ClassChange
	schemaClass, destroy = domain.ClassSchema, domain.ClassDestructive
	unknown, forbidden   = domain.ClassUnknown, domain.ClassForbidden
)

func TestEveryDialect(t *testing.T) {
	all := cases{
		"select * from t": read, "  (SELECT 1)": read, "with x as (select 1) select * from x": read,
		"show tables": read, "explain select 1": read, "describe t": read, "values (1)": read,
		"select 'drop table x'": read, `select "delete" from t`: read, "select 1 -- drop table x": read,
		"select replace(a, 'x', 'y') from t": read, "select a from t where b = 'update'": read,

		"insert into t values (1)": insert, "insert into t (a) values ('update'), ('delete')": insert,
		"insert into t select * from s": insert, "insert into t values (1) on conflict do nothing": insert,

		"insert into t values (1) on conflict (id) do update set a = 1": change,
		"insert or replace into t values (1)":                           change, "replace into t values (1)": change,
		"update t set a = 1 where id = 2": change, "delete from t where id = 1": change,
		"select * from t for update": change,

		"create table t (id int)": schemaClass, "ALTER TABLE t ADD c int": schemaClass, "create index i on t (a)": schemaClass,
		"alter table t drop column c": destroy, "drop table t": destroy, "truncate table t": destroy,
		"delete from t": destroy, "update t set a = 1": destroy, "update t set a = 'where'": destroy,
		"select 1; drop table t": destroy, "with x as (select 1) delete from t": destroy,

		"grant select on t to x": unknown, "create user x": unknown, "call p()": unknown, "vacuum": unknown,
		"select * into novo from t": unknown, "whatever this is": unknown, "copy t to '/tmp/x'": unknown,
		"create function f() returns int as 'x'; select 1": unknown,

		"": forbidden, "-- nothing": forbidden, "commit": forbidden, "rollback; drop table t": forbidden,
		"set x = 1": forbidden, "start transaction": forbidden, "select 'open": forbidden, "select 1 /* open": forbidden,
		"select 1; commit; delete from t": forbidden,
	}
	for name, d := range map[string]Dialect{"plain": plain, "pg": pg, "mysql": mysql, "mssql": mssql, "oracle": oracle, "sqlite": lite} {
		got := all
		if name == "mssql" { // no ';' needed: these may be two statements
			got = cases{}
			for sql, want := range all {
				got[sql] = want
			}
			got["with x as (select 1) delete from t"] = unknown
			got["insert into t values (1) on conflict (id) do update set a = 1"] = unknown
			got["alter table t drop column c"] = unknown
			got["select * from t for update"] = unknown
		}
		check(t, name, d, got)
	}
}

func TestDisguises(t *testing.T) {
	check(t, "pg", pg, cases{
		"with d as (delete from t where id = 1 returning *) select * from d":             change,
		"with d as (delete from t returning *) select * from d where a = 1":              destroy,
		"with d as (update t set a = (select 1 where true) returning *) select * from d": destroy,
		"explain analyze delete from t":                                                  destroy, "explain (analyze, verbose) insert into t values (1)": insert,
		"/* a /* b */ drop table t; */ select 1": read, "select $$ drop table t; $$": read, "select $1 from t": read,
		`select E'\'; drop table t; --'`: read, `select '\'; drop table t; --'`: destroy,
		"select dblink_exec('x', 'y')": unknown, "select pg_read_file('/etc/passwd')": unknown,
		"select 'dblink'": read,
	})
	check(t, "mysql", mysql, cases{
		"select 1 --1 into outfile '/tmp/x'": unknown, "select 1 # drop table t": read,
		"select 1 /*! into outfile '/tmp/x' */": forbidden, "select 1 /*M! into outfile 'x' */": forbidden,
		`select '\'; drop table t; -- '`: read, "/* a /* b */ drop table t": destroy,
	})
	check(t, "mssql", mssql, cases{
		"select 1 drop table t": unknown, "select 1 exec sp_who": unknown, "select 1\ncommit": forbidden,
		"insert into t exec p": unknown, "update t set a = 1 where b = 2": change, "select [drop] from t": read,
		"update t set a = 1 where b = 2 delete from t": unknown, "select 1 set nocount on": unknown,
		"select * from openrowset('x', 'y', 'z')": unknown, "exec sp_who": unknown,
		"insert into t values (1) drop table t": unknown, "select 1 begin tran": forbidden,
	})
	check(t, "oracle", oracle, cases{
		"select q'[it's; drop table t]' from dual": read, "begin delete from t; end;": unknown,
		"declare x int; begin null; end;": unknown, "explain plan for select 1 from dual": insert,
		"/* a /* b */ drop table t": destroy,
	})
	check(t, "sqlite", lite, cases{
		"pragma table_info(t)": read, "pragma main.table_info(t)": read, "pragma query_only = off": forbidden,
		"pragma journal_mode(delete)": forbidden, "attach 'x' as y": forbidden, "select [a;drop table t] from t": read,
	})
}

func TestStatementsKeepTheirText(t *testing.T) {
	got := pg.Classify("select ';' ;\n -- c\n update t set a = 1 where b = 2 ; ")
	if len(got) != 2 || got[0].Text != "select ';'" || got[1].Text != "update t set a = 1 where b = 2" {
		t.Errorf("%+v", got)
	}
}

// Whatever comes in, it never panics, and a DROP put after it never counts
// as a read: either it is seen or the text is refused.
func FuzzNothingHidesADrop(f *testing.F) {
	for _, s := range []string{"select 1", "select '", "/*", "--", "$a$", "q'[", "[", "E'\\'", "#", "`"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, d := range []Dialect{plain, pg, mysql, mssql, oracle, lite} {
			for _, st := range d.Classify(s) {
				if st.Text == "" || !strings.Contains(s, st.Text) {
					t.Fatalf("%q gave %q", s, st.Text)
				}
			}
			if len(lex(d, s).out) > 0 && lex(d, s).broken == "" {
				if got := domain.Worst(d.Classify(s + "\n;drop table t")); got.Class < domain.ClassDestructive {
					t.Fatalf("%q hides a DROP: %s", s, got.Class)
				}
			}
		}
	})
}
