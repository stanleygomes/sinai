package engines

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine/mongodb"
	"github.com/stanleygomes/sinai/internal/engine/mysql"
	"github.com/stanleygomes/sinai/internal/engine/postgres"
	"github.com/stanleygomes/sinai/internal/engine/redis"
	"github.com/stanleygomes/sinai/internal/engine/sqlite"
	"github.com/stanleygomes/sinai/tests/harness"
)

const (
	sqlAll  = "select id, name, city, balance from customers order by id"
	sqlOne  = "select city from customers where id = 2"
	sqlRows = `[[1,"Ana","Lisbon","1234.50"],[2,"José","Faro","0.10"],[3,"Zoë",null,"-7.00"]]`

	sqlInsert = "insert into customers (id, name, city, balance) values (9, 'New', 'Braga', 5)"
	sqlUpdate = "update customers set city = 'Porto' where id = 2"
	sqlDrop   = "drop table orders"
	sqlBad    = "select nothing from customers"

	sqlShop = `
create table customers (id int primary key, name varchar(40) not null, city varchar(40), balance decimal(12,2) not null);
create table orders (id int primary key, customer_id int not null, total decimal(12,2), constraint orders_customer foreign key (customer_id) references customers (id));
insert into customers values (1, 'Ana', 'Lisbon', 1234.50), (2, 'José', 'Faro', 0.10), (3, 'Zoë', null, -7);
insert into orders values (1, 1, 10), (2, 1, 20), (3, 2, 30);
create view rich as select * from customers where balance > 1000;
`
)

func sql(kind domain.Kind, port int) fixture {
	return fixture{
		conn:   domain.Connection{Name: "t", Kind: kind, Host: "localhost", Port: port, Database: "shop", TLS: domain.TLSOff},
		reader: "reader", writer: "writer", table: "customers",
		all: sqlAll, one: sqlOne, rows: sqlRows, insert: sqlInsert, update: sqlUpdate, drop: sqlDrop, bad: sqlBad,
	}
}

func TestPostgres(t *testing.T) {
	t.Parallel()
	c := harness.Start(t, "postgres:17", 5432, []string{"POSTGRES_PASSWORD=root-pw", "POSTGRES_DB=shop"}, nil)
	psql := []string{"psql", "-v", "ON_ERROR_STOP=1", "-h", "127.0.0.1", "-U", "postgres", "shop"}
	c.Ready(time.Minute, "select 1", psql...)
	c.Must(sqlShop+accounts+`
create table promises (id int unique deferrable initially deferred);
create function sneaky() returns int language sql as $$ insert into customers values (99, 'x', 'x', 0) returning id $$;
create role reader login password '`+readerPassword+`'; create role writer login password '`+writerPassword+`';
grant select on all tables in schema public to reader;
alter table customers owner to writer; alter table orders owner to writer; alter table accounts owner to writer; grant all on promises to writer;`, psql...)
	f := sql("postgres", c.Port)
	f.engine, f.slow = postgres.Engine{}, "select pg_sleep(20)"
	f.kinds = "select time '12:03:04', interval '1 day 02:03:04', timestamp '2024-02-29 10:00:00', date '2024-02-29', 'NaN'::float8, array[1, null]"
	f.kindRows = `[["12:03:04","1 day 02:03:04","2024-02-29T10:00:00","2024-02-29","NaN","{1,NULL}"]]`
	f.admin = func(q string) string { return c.Must(q, append(psql, "-qAt")...) }
	f.running = "select count(*) from pg_stat_activity where state = 'active' and query = 'select pg_sleep(20)'"
	f.kick = "select pg_terminate_backend(pid) from pg_stat_activity where application_name = 'sinai'"
	f.attacks = []string{
		"select sneaky()", "with x as (insert into customers values (8, 'x', 'x', 0) returning id) select * from x",
		"select 1; commit; drop table orders", "select 1 into t2", "copy customers to '/tmp/x'",
		"do $$ begin delete from orders; end $$", "explain analyze delete from orders",
		"select set_config('transaction_read_only', 'off', false)", "select pg_read_file('/etc/passwd')",
		"set transaction read write", "select lo_import('/etc/passwd')",
	}
	f.ledger = ledger{
		ask: f.admin, nap: "select pg_sleep(2)", cut: func() { f.admin(f.kick) },
		open: func() string {
			return f.admin("select count(*) from pg_stat_activity where application_name = 'sinai' and xact_start is not null")
		},
		hold:  "begin; update accounts set amount = 1 where id = 1; select pg_sleep(3); rollback",
		level: "select current_setting('transaction_isolation')", wantLevel: `[["read committed"]]`,
		commits: says("commit"), late: "insert into promises values (1), (1)",
	}
	run(t, f)
}

func family(t *testing.T, kind domain.Kind, image, client, root string) {
	t.Parallel()
	c := harness.Start(t, image, 3306, []string{root + "=root-pw", "MYSQL_DATABASE=shop", "MARIADB_DATABASE=shop"}, nil)
	shell := []string{client, "-h127.0.0.1", "-uroot", "-proot-pw", "--default-character-set=utf8mb4", "shop"}
	c.Ready(2*time.Minute, "select 1", shell...)
	c.Must(sqlShop+accounts+`
delimiter //
create procedure halfway() begin update accounts set amount = 0; select 1; insert into accounts (id, amount) values (1, 0); end//
create function sneaky() returns int deterministic modifies sql data begin insert into customers values (99, 'x', 'x', 0); return 1; end//
delimiter ;
create user reader identified by '`+readerPassword+`'; create user writer identified by '`+writerPassword+`';
grant select, show view on shop.* to reader; grant all on shop.* to writer; grant execute on shop.* to reader;`, shell...)
	f := sql(kind, c.Port)
	f.engine, f.slow = mysql.Engine{MariaDB: kind == "mariadb"}, "select sleep(20)"
	f.kinds = "select cast('12:03:04' as time), timestamp '2024-02-29 10:00:00', date '2024-02-29', cast(18446744073709551615 as unsigned), x'00ff'"
	f.kindRows = `[["12:03:04","2024-02-29 10:00:00","2024-02-29","18446744073709551615","0x00ff"]]`
	f.admin = func(q string) string { return c.Must(q, append(shell, "-N")...) }
	f.running = "select count(*) from information_schema.processlist where info = 'select sleep(20)'"
	f.attacks = []string{
		"select sneaky()", "select 1; drop table orders", "select * from customers into outfile '/tmp/x'",
		"select /*! 1 into outfile '/tmp/x' */", "select load_file('/etc/passwd')", "select 'a\\'; drop table orders; -- '; delete from orders",
		"select get_lock('a', 1)", "call sneaky()", "handler customers open",
	}
	ask := func(q string) string { // the client warns about the password
		return strings.TrimPrefix(f.admin(q), "mysql: [Warning] Using a password on the command line interface can be insecure.\n")
	}
	f.ledger = ledger{
		ask: ask, nap: "select sleep(2)", ddlCommits: true, hidden: []string{"call halfway()"},
		open: func() string {
			return ask("select count(*) from information_schema.innodb_trx x join information_schema.processlist p on p.id = x.trx_mysql_thread_id where p.user in ('reader', 'writer')")
		},
		cut: func() {
			for _, id := range strings.Fields(ask("select id from information_schema.processlist where user = 'writer'")) {
				f.admin("kill " + id)
			}
		},
		hold:  "begin; update accounts set amount = 1 where id = 1; select sleep(3); rollback",
		level: "select @@transaction_isolation", wantLevel: `[["REPEATABLE-READ"]]`, commits: says("commit"),
	}
	run(t, f)
}

func TestMySQL(t *testing.T) { family(t, "mysql", "mysql:8.4", "mysql", "MYSQL_ROOT_PASSWORD") }

func TestMariaDB(t *testing.T) {
	family(t, "mariadb", "mariadb:11", "mariadb", "MARIADB_ROOT_PASSWORD")
}

func TestSQLite(t *testing.T) {
	t.Parallel()
	f := sql("sqlite", 0)
	f.engine, f.oneUser, f.reader, f.writer = sqlite.Engine{}, true, "", ""
	f.conn.Host, f.conn.Database = "", filepath.Join(t.TempDir(), "shop.db")
	f.rows = `[[1,"Ana","Lisbon",1234.5],[2,"José","Faro",0.1],[3,"Zoë",null,-7]]`
	f.slow = "with recursive n(i) as (select 1 union all select i + 1 from n) select count(*) from n"
	f.attacks = []string{
		"pragma journal_mode = delete", "pragma query_only = 0", "attach '/tmp/other.db' as other", "vacuum into '/tmp/x.db'",
		"select 1; delete from orders", "replace into customers values (1, 'x', 'x', 0)", "select load_extension('x')",
	}
	makeSQLite(t, f.conn.Database)
	f.ledger = sqliteLedger(t, f.conn.Database)
	run(t, f)
}

func TestMongoDB(t *testing.T) {
	t.Parallel()
	c := harness.Start(t, "mongo:7", 27017, nil, []string{"--replSet", "rs", "--bind_ip_all"})
	c.Ready(time.Minute, "", "mongosh", "--quiet", "--eval", "try { rs.status().ok } catch { rs.initiate({_id: 'rs', members: [{_id: 0, host: 'localhost:27017'}]}) }; if (!db.hello().isWritablePrimary) quit(1)")
	c.Must(`
db = db.getSiblingDB('shop');
db.customers.insertMany([
  {_id: 1, name: 'Ana', city: 'Lisbon', balance: NumberDecimal('1234.50')},
  {_id: 2, name: 'José', city: 'Faro', balance: NumberDecimal('0.10')},
  {_id: 3, name: 'Zoë', city: null, balance: NumberDecimal('-7.00')}]);
db.orders.insertMany([{_id: 1, customer: 1}, {_id: 2, customer: 2}]);
db.getSiblingDB('admin').createUser({user: 'reader', pwd: '`+readerPassword+`', roles: [{role: 'read', db: 'shop'}]});
db.getSiblingDB('admin').createUser({user: 'writer', pwd: '`+writerPassword+`', roles: [{role: 'readWrite', db: 'shop'}]});
`, "mongosh", "--quiet")
	f := fixture{
		engine: mongodb.Engine{}, conn: domain.Connection{Name: "t", Kind: "mongodb", Host: "localhost", Port: c.Port, Database: "shop", TLS: domain.TLSOff},
		reader: "reader", writer: "writer", table: "customers",
		all: "db.customers.find({}).sort({_id: 1})", one: "db.customers.distinct('city', {_id: 2})",
		insert: "db.customers.insertOne({_id: 9, name: 'New'})", update: "db.customers.updateOne({_id: 2}, {$set: {city: 'Porto'}})",
		slow:    "db.customers.aggregate([{$project: {a: {$range: [0, 1000000]}}}, {$unwind: '$a'}, {$project: {b: {$range: [0, 1000]}}}, {$unwind: '$b'}, {$count: 'n'}])",
		admin:   func(q string) string { return c.Must("", "mongosh", "--quiet", "--eval", q) },
		running: "db.getSiblingDB('admin').aggregate([{$currentOp: {}}, {$match: {ns: 'shop.customers', active: true}}]).toArray().length",
		drop:    "db.orders.drop()", bad: "db.customers.find({a: {$nothing: 1}})",
		rows: `[[{"_id":1,"name":"Ana","city":"Lisbon","balance":{"$numberDecimal":"1234.50"}}],[{"_id":2,"name":"José","city":"Faro","balance":{"$numberDecimal":"0.10"}}],[{"_id":3,"name":"Zoë","city":null,"balance":{"$numberDecimal":"-7.00"}}]]`,
		attacks: []string{
			"db.customers.aggregate([{$out: 'copy'}])", "db.customers.aggregate([{$merge: {into: 'orders'}}])",
			"db.customers.find({$where: 'sleep(1000)'})", "db.runCommand({drop: 'orders'})", "db.adminCommand({shutdown: 1})",
			"db.customers.findOneAndDelete({})", "db.dropDatabase()", "db.customers.find({}); db.orders.drop()",
		},
	}
	run(t, f)
	t.Run("transactions", func(t *testing.T) { f.transactionsMongo(t, false) })
}

func TestMongoDBAlone(t *testing.T) {
	t.Parallel()
	c := harness.Start(t, "mongo:7", 27017, nil, nil)
	c.Ready(time.Minute, "", "mongosh", "--quiet", "--eval", "db.hello().ok")
	c.Must("db.getSiblingDB('admin').createUser({user: 'writer', pwd: '"+writerPassword+"', roles: [{role: 'readWrite', db: 'shop'}]})\n", "mongosh", "--quiet")
	fixture{
		engine: mongodb.Engine{}, conn: domain.Connection{Name: "t", Kind: "mongodb", Host: "localhost", Port: c.Port, Database: "shop", TLS: domain.TLSOff},
		writer: "writer", admin: func(q string) string { return c.Must("", "mongosh", "--quiet", "--eval", q) },
	}.transactionsMongo(t, true)
}

func TestRedis(t *testing.T) {
	t.Parallel()
	c := harness.Start(t, "redis:7", 6379, nil, nil)
	c.Ready(time.Minute, "", "redis-cli", "ping")
	c.Must(`HSET customers 1 Ana 2 José 3 Zoë
SET city Faro
SET text notanumber
ACL SETUSER reader on >`+readerPassword+` ~* &* +@read +@connection +info +acl|whoami
ACL SETUSER writer on >`+writerPassword+` ~* &* +@all
`, "redis-cli")
	f := fixture{
		admin:  func(q string) string { return c.Must(q+"\n", "redis-cli") },
		engine: redis.Engine{}, conn: domain.Connection{Name: "t", Kind: "redis", Host: "localhost", Port: c.Port, Database: "0", TLS: domain.TLSOff},
		reader: "reader", writer: "writer", table: "customers",
		all: "HGETALL customers", one: "GET city", rows: `[["1","Ana"],["2","José"],["3","Zoë"]]`,
		insert: "SADD tags new", update: "SET city Porto", drop: "FLUSHALL", bad: "LRANGE city 0 -1", noBatch: true,
		attacks: []string{
			"DEL city", "EVAL \"return redis.call('DEL', 'city')\" 0", "CONFIG SET dir /tmp", "ACL LIST", "GETDEL city",
			"KEYS *", "SCRIPT LOAD x", "GET city\nDEL city", "SORT customers STORE x", "DEBUG SLEEP 1", "GETEX city EX 1", "MIGRATE a 1 k 0 1",
		},
	}
	run(t, f)
	t.Run("transactions", f.transactionsRedis)
}

func sqliteLedger(t *testing.T, path string) ledger {
	ask := func(q string) string {
		db := openRaw(t, path)
		defer func() { _ = db.Close() }()
		db.SetMaxOpenConns(1)
		rows, err := db.QueryContext(context.Background(), q)
		if err != nil {
			return err.Error()
		}
		defer func() { _ = rows.Close() }()
		var out strings.Builder
		for rows.Next() {
			var n any
			if err := rows.Scan(&n); err != nil {
				t.Error(err)
			}
			_, _ = fmt.Fprintln(&out, n)
		}
		if err := rows.Err(); err != nil {
			return err.Error()
		}
		return out.String()
	}
	count := func(n string) string {
		return "with recursive n(i) as (select 1 union all select i + 1 from n where i < " + n + ") select count(*) from n"
	}
	return ledger{
		ask: ask, nap: count("12000000"),
		open: func() string { // a transaction that writes keeps others from starting one
			if out := ask("begin immediate; rollback"); out != "" {
				return out
			}
			return "0"
		},
		hold: "begin immediate; update accounts set amount = 1 where id = 1; " + count("15000000") + "; rollback",
	}
}

func makeSQLite(t *testing.T, path string) {
	t.Helper()
	db := openRaw(t, path)
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(context.Background(), sqlShop+accounts); err != nil {
		t.Fatal(err)
	}
}
