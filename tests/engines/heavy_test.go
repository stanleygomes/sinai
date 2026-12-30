package engines

import (
	"bytes"
	dbsql "database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite" // the file of the SQLite test is made by hand

	"github.com/stanleygomes/sinai/internal/engine/oracle"
	"github.com/stanleygomes/sinai/internal/engine/sqlserver"
	"github.com/stanleygomes/sinai/tests/harness"
)

func openRaw(t *testing.T, path string) *dbsql.DB {
	t.Helper()
	db, err := dbsql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// SQL Server and Oracle take 2 GB each: they run alone, one after the other.

func TestSQLServer(t *testing.T) {
	c := harness.Start(t, "mcr.microsoft.com/mssql/server:2022-latest", 1433, []string{"ACCEPT_EULA=Y", "MSSQL_SA_PASSWORD=Root-pw-1234", "MSSQL_MEMORY_LIMIT_MB=1500"}, nil)
	sqlcmd := []string{"/opt/mssql-tools18/bin/sqlcmd", "-C", "-b", "-S", "localhost", "-U", "sa", "-P", "Root-pw-1234", "-f", "65001"}
	c.Ready(2*time.Minute, "select 1", sqlcmd...)
	c.Must(`create database shop
go
use shop
go
create table customers (id int primary key, name nvarchar(40) not null, city nvarchar(40), balance decimal(12,2) not null);
create table orders (id int primary key, customer_id int not null, total decimal(12,2), constraint orders_customer foreign key (customer_id) references customers (id));
insert into customers values (1, N'Ana', N'Lisbon', 1234.50), (2, N'Jos' + nchar(233), N'Faro', 0.10), (3, N'Zo' + nchar(235), null, -7);
insert into orders values (1, 1, 10), (2, 1, 20), (3, 2, 30);`+accounts+`
go
create view rich as select * from customers where balance > 1000
go
create procedure sneaky as insert into customers values (99, 'x', 'x', 0)
go
create procedure halfway as begin update accounts set amount = 0; select 1; insert into accounts (id, amount) values (1, 0); end
go
create procedure undoes as begin update accounts set amount = 0; select 1; rollback; end
go
create procedure undoes_quietly as begin set nocount on; update accounts set amount = 0; rollback; end
go
create login reader with password = '`+readerPassword+`'; create login writer with password = '`+writerPassword+`';
create user reader for login reader; create user writer for login writer;
alter role db_datareader add member reader; alter role db_owner add member writer;
go
`, sqlcmd...)
	f := sql("sqlserver", c.Port)
	f.engine = sqlserver.Engine{}
	f.slow = "select count_big(*) from sys.all_objects a, sys.all_objects b, sys.all_objects c, sys.all_objects d"
	f.kinds = "select cast('12:03:04.5' as time), cast('2024-02-29 23:59:59 +03:00' as datetimeoffset), cast('2024-02-29 10:00:00' as datetime2), cast('2024-02-29' as date), cast(12.3456 as money)"
	f.kindRows = `[["12:03:04.5","2024-02-29T23:59:59+03:00","2024-02-29T10:00:00","2024-02-29","12.3456"]]`
	f.admin = func(q string) string { return c.Must(q, append(sqlcmd, "-h", "-1", "-W")...) }
	f.running = "set nocount on; select count(*) from sys.dm_exec_requests r join sys.dm_exec_sessions s on s.session_id = r.session_id where s.login_name = 'reader' and r.status in ('running', 'runnable', 'suspended')"
	f.attacks = []string{
		"exec sneaky", "sneaky", "select 1 exec sneaky", "select 1 drop table orders", "select * into copy from customers",
		"select 1; commit; delete from orders", "exec xp_cmdshell 'id'", "waitfor delay '0:0:1'", "shutdown",
		"select * from openrowset('x', 'y', 'z')", "with x as (select * from orders) delete from x",
	}
	ask := func(q string) string {
		return c.Must("set nocount on; "+q, append(sqlcmd, "-h", "-1", "-W", "-d", "shop")...)
	}
	const ours = " from sys.dm_exec_sessions s where s.login_name in ('reader', 'writer')"
	f.ledger = ledger{
		ask: ask, nap: "waitfor delay '0:0:2'",
		open: func() string { return ask("select count(*)" + ours + " and s.open_transaction_count > 0") },
		cut: func() {
			ask("declare @k varchar(max) = ''; select @k += 'kill ' + cast(s.session_id as varchar) + ';'" + ours + "; exec(@k)")
		},
		hold:  "begin tran; update accounts set amount = 1 where id = 1; waitfor delay '0:0:3'; rollback",
		dirty: "select amount from accounts with (nolock) order by id",
		level: "select transaction_isolation_level from sys.dm_exec_sessions where session_id = @@spid", wantLevel: "[[2]]", // read committed
		commits: func(b []byte) bool { // a transaction manager request, of type 7
			return len(b) > 32 && b[0] == 14 && b[30] == 7
		},
		hidden: []string{"exec halfway", "exec undoes", "exec undoes_quietly"},
	}
	run(t, f)
}

func TestOracle(t *testing.T) {
	c := harness.Start(t, "gvenzl/oracle-free:slim", 1521, []string{"ORACLE_PASSWORD=rootpw", "APP_USER=writer", "APP_USER_PASSWORD=" + writerPassword}, nil)
	c.Ready(9*time.Minute, "", "healthcheck.sh")
	c.Must(`whenever sqlerror exit 1
alter session set container = FREEPDB1;
grant create view, create procedure to writer;
create user reader identified by "`+readerPassword+`";
grant create session to reader;
alter session set current_schema = writer;
create table customers (id number(9) primary key, name varchar2(40) not null, city varchar2(40), balance number(12,2) not null);
create table orders (id number(9) primary key, customer_id number(9) not null, total number(12,2), constraint orders_customer foreign key (customer_id) references customers (id));
insert into customers values (1, 'Ana', 'Lisbon', 1234.50);
insert into customers values (2, 'Jos' || unistr('\00e9'), 'Faro', 0.10);
insert into customers values (3, 'Zo' || unistr('\00eb'), null, -7);
insert into orders values (1, 1, 10);
insert into orders values (2, 2, 20);
create view rich as select * from customers where balance > 1000;
create function sneaky return number as begin insert into customers values (99, 'x', 'x', 0); return 1; end;
/
create table accounts (id number(9) primary key, amount number(9) not null, note varchar2(9));
insert into accounts (id, amount) values (1, 100);
insert into accounts (id, amount) values (2, 100);
create table promises (id number(9) unique deferrable initially deferred);
create function nap return number as begin dbms_session.sleep(2); return 1; end;
/
create public synonym accounts for writer.accounts;
grant select on accounts to reader;
grant select on customers to reader;
grant select on orders to reader;
commit;
`, "sqlplus", "-s", "/", "as", "sysdba")
	time.Sleep(5 * time.Second) // a new table is not seen by a read-only transaction at once (ORA-01466)
	f := sql("oracle", c.Port)
	f.engine, f.conn.Database, f.table = oracle.Engine{}, "FREEPDB1", "writer.customers"
	f.all = "select id, name, city, balance from writer.customers order by id"
	f.one = "select city from writer.customers where id = 2"
	f.rows = `[["1","Ana","Lisbon","1234.5"],["2","José","Faro","0.1"],["3","Zoë",null,"-7"]]`
	f.bad = "select nothing from writer.customers"
	f.insert = "insert into writer.customers (id, name, city, balance) values (9, 'New', 'Braga', 5)"
	f.update, f.drop = "update writer.customers set city = 'Porto' where id = 2", "drop table writer.orders"
	f.slow = "select count(*) from all_objects a, all_objects b, all_objects c"
	f.kinds = "select interval '1 02:03:04' day to second, timestamp '2024-02-29 23:59:59 +03:00', timestamp '2024-02-29 10:00:00', date '2024-02-29' from dual"
	f.kindRows = `[["(an interval: read it with TO_CHAR)","2024-02-29T23:59:59+03:00","2024-02-29T10:00:00","2024-02-29"]]`
	f.admin = func(q string) string {
		return c.Must("set heading off feedback off pagesize 0\n"+q+";\n", "sqlplus", "-s", "/", "as", "sysdba")
	}
	f.running = "select count(*) from v$session where username = 'READER' and status = 'ACTIVE'"
	f.attacks = []string{
		"select sneaky() from dual", "begin delete from orders; end;", "select 1 from dual; delete from orders",
		"select * from orders for update", "with function f return number as begin return sneaky(); end; select f from dual",
		"select utl_http.request('http://localhost') from dual", "lock table orders in exclusive mode",
	}
	ask := func(q string) string {
		return c.Must("whenever sqlerror exit 1\nset heading off feedback off pagesize 0\nalter session set container = FREEPDB1;\nalter session set current_schema = writer;\n"+q+";\ncommit;\n", "sqlplus", "-s", "/", "as", "sysdba")
	}
	f.ledger = ledger{
		ask: ask, nap: "select nap() from dual", ddlCommits: true, late: "insert into promises select 1 from dual union all select 1 from dual",
		open: func() string {
			return ask("select count(*) from v$transaction t join v$session s on s.taddr = t.addr where s.username in ('READER', 'WRITER')")
		},
		cut: func() {
			ask("begin for s in (select sid, serial# n from v$session where username = 'WRITER') loop begin execute immediate 'alter system kill session ''' || s.sid || ',' || s.n || ''' immediate'; exception when others then null; end; end loop; end;\n/\nselect 1 from dual")
		},
		hold:    "update accounts set amount = 1 where id = 1;\nexec dbms_session.sleep(3)\nrollback",
		commits: func(b []byte) bool { return len(b) < 40 && bytes.Contains(b, []byte{3, 14}) },
	}
	run(t, f)
}
