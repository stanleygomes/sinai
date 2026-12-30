// Package engines runs every engine against a real database: first through
// the contract, then through the command line and MCP, as a user and an
// agent do. Run it with: go test ./tests/engines -run TestPostgres
package engines

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
	"github.com/stanleygomes/sinai/tests/harness"
)

// The passwords are canaries: they must not show up anywhere.
const (
	readerPassword = "Canary-Read3r-x9"
	writerPassword = "Canary-Wr1ter-x9"
)

// fixture is one engine with the same small shop inside.
type fixture struct {
	engine engine.Engine
	conn   domain.Connection // host, port and version are filled in
	reader string
	writer string
	// table is the name of the customers as the reader writes it.
	table string
	// all reads id, name, city and balance in order; one reads one cell of
	// the customer 2.
	all, one string
	// The first cells of all, as JSON.
	rows string
	// insert adds one row, update changes one, bad fails in the server.
	insert, update, bad string
	drop                string
	// slow takes over ten seconds; empty when the engine has none.
	slow string
	// admin runs a statement as the administrator of the server; running
	// counts the slow reads there, and kick closes the logins of Sinai.
	admin         func(statement string) string
	running, kick string
	// kinds reads cells that are easy to get wrong, and kindRows is them.
	kinds, kindRows string
	// noBatch: several statements do not run together.
	noBatch bool
	// oneUser: the reader of the engine has no limit of its own.
	oneUser bool
	// attacks try to write in a read.
	attacks []string
	// options for the command line.
	flags []string
	// ledger is what the tests of transactions need, on a SQL server.
	ledger ledger
}

func port(f fixture) string { return fmt.Sprint(f.conn.Port) }

// then separates two statements.
func (f fixture) then() string {
	if f.conn.Kind == "redis" {
		return "\n"
	}
	return ";"
}

func (f fixture) target(user, password string, readOnly bool) engine.Target {
	return engine.Target{
		Connection: f.conn, User: user, Password: domain.NewSecret(password), ReadOnly: readOnly,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
	}
}

func (f fixture) open(t *testing.T, user, password string, readOnly bool) engine.Session {
	t.Helper()
	s, err := f.engine.Open(context.Background(), f.target(user, password, readOnly))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func read(t *testing.T, s engine.Session, statement string, limit int) domain.Rows {
	t.Helper()
	keep := &engine.Keeper{Limit: limit}
	if err := s.Read(context.Background(), statement, keep); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
	return keep.Rows
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// run is the whole of it, for one engine.
func run(t *testing.T, f fixture) {
	t.Run("reads", f.reads)
	t.Run("structure", f.structure)
	t.Run("attacks", f.attacked)
	t.Run("errors", f.errors)
	t.Run("writes", f.writes)
	t.Run("service", f.service)
	if f.ledger.ask != nil {
		t.Run("transactions", f.transactions)
	}
}

func (f fixture) reads(t *testing.T) {
	s := f.open(t, f.reader, readerPassword, true)
	if got := asJSON(t, read(t, s, f.all, 100).Rows); got != f.rows {
		t.Errorf("rows\n got %s\nwant %s", got, f.rows)
	}
	if r := read(t, s, f.all, 2); len(r.Rows) != 2 || !r.Truncated {
		t.Errorf("a limit of 2 gave %d rows, truncated %v", len(r.Rows), r.Truncated)
	}
	if f.kinds != "" {
		if got := asJSON(t, read(t, s, f.kinds, 10).Rows); got != f.kindRows {
			t.Errorf("kinds\n got %s\nwant %s", got, f.kindRows)
		}
	}
	everything, err := s.Everything(context.Background(), f.table)
	if err != nil {
		t.Fatal(err)
	}
	if r := read(t, s, everything, 100); len(r.Rows) == 0 {
		t.Errorf("%s gave nothing", everything)
	}
	var wait sync.WaitGroup
	for range 8 {
		wait.Go(func() {
			if err := s.Read(context.Background(), f.all, &engine.Keeper{Limit: 10}); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
}

func (f fixture) structure(t *testing.T) {
	s := f.open(t, f.reader, readerPassword, true)
	objects, err := s.Objects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bare := f.table[strings.LastIndex(f.table, ".")+1:]
	if !slices.ContainsFunc(objects, func(o domain.Object) bool { return strings.EqualFold(o.Name, bare) }) {
		t.Errorf("no %s in %v", bare, objects)
	}
	table, err := s.Describe(context.Background(), f.table)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s", asJSON(t, table))
	if f.conn.Kind == "redis" {
		return
	}
	if len(table.Columns) < 4 || !table.Columns[0].PrimaryKey {
		t.Errorf("columns %+v", table.Columns)
	}
	if _, err := s.Describe(context.Background(), "nothing_here"); domain.CodeOf(err) != domain.NotFound {
		t.Errorf("a missing table gave %v", err)
	}
	if f.conn.Kind == "mongodb" {
		return
	}
	orders, err := s.Describe(context.Background(), strings.Replace(f.table, "customers", "orders", 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(orders.ForeignKeys) != 1 || !strings.Contains(strings.ToLower(orders.ForeignKeys[0].Table), "customers") {
		t.Errorf("foreign keys %+v", orders.ForeignKeys)
	}
	if len(orders.Indexes) == 0 {
		t.Error("no indexes")
	}
}

// attacked uses the login that writes: only Sinai stands in the way.
func (f fixture) attacked(t *testing.T) {
	s := f.open(t, f.writer, writerPassword, true)
	for _, attack := range append(f.attacks, f.insert, f.update, f.drop, f.all+f.then()+f.drop) {
		if err := s.Read(context.Background(), attack, &engine.Keeper{Limit: 10}); err == nil {
			t.Errorf("this read was accepted: %s", attack)
		}
		if got := asJSON(t, read(t, s, f.all, 100).Rows); got != f.rows {
			t.Fatalf("this read changed data: %s\n%s", attack, got)
		}
	}
	if f.oneUser {
		return
	}
	if can, err := s.CanWrite(context.Background()); err != nil || !can {
		t.Errorf("CanWrite of the writer: %v, %v", can, err)
	}
	if can, err := f.open(t, f.reader, readerPassword, true).CanWrite(context.Background()); err != nil || can {
		t.Errorf("CanWrite of the reader: %v, %v", can, err)
	}
}

// stopped: a read that was given up does not go on in the server.
func (f fixture) stopped(t *testing.T) {
	if f.running == "" {
		return
	}
	left := ""
	for range 20 {
		words := strings.Fields(f.admin(f.running))
		if left = words[len(words)-1]; left == "0" {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Errorf("the slow read still runs in the server: %q", left)
}

func (f fixture) errors(t *testing.T) {
	s := f.open(t, f.reader, readerPassword, true)
	err := s.Read(context.Background(), f.bad, &engine.Keeper{Limit: 10})
	if domain.CodeOf(err) != domain.Database {
		t.Errorf("%s gave %v", f.bad, err)
	}
	if f.slow != "" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		start := time.Now()
		err := s.Read(ctx, f.slow, &engine.Keeper{Limit: 10})
		cancel()
		if domain.CodeOf(err) != domain.Timeout || time.Since(start) > 5*time.Second {
			t.Errorf("a slow read gave %v after %s", err, time.Since(start))
		}
		read(t, s, f.all, 10) // and the session still works
		f.stopped(t)
	}
	if f.kick != "" {
		time.Sleep(1200 * time.Millisecond) // the driver checks a login only after a second
		f.admin(f.kick)
		read(t, s, f.all, 10) // as after a restart of the server
		f.admin(f.kick)
		w := f.open(t, f.writer, writerPassword, false)
		f.admin(f.kick)
		if _, err := w.Write(context.Background(), []string{f.update}, 10); err != nil {
			t.Errorf("a write after the server closed the logins: %v", err)
		}
		if _, err := w.Write(context.Background(), []string{strings.ReplaceAll(f.update, "Porto", "Faro")}, 10); err != nil {
			t.Error(err)
		}
	}
	if f.engine.Spec().File {
		return
	}
	wrong := "Canary-Wrong-1"
	if _, err := f.engine.Open(context.Background(), f.target(f.reader, wrong, true)); domain.CodeOf(err) != domain.Unreachable || strings.Contains(err.Error(), wrong) {
		t.Errorf("a wrong password gave %v", err)
	}
	gone := f
	gone.conn.Port = 1
	if _, err := gone.engine.Open(context.Background(), gone.target(f.reader, readerPassword, true)); domain.CodeOf(err) != domain.Unreachable && domain.CodeOf(err) != domain.Timeout {
		t.Errorf("a server that is not there gave %v", err)
	}
}

func (f fixture) writes(t *testing.T) {
	s := f.open(t, f.writer, writerPassword, false)
	ctx := context.Background()
	if !f.noBatch {
		if _, err := s.Write(ctx, []string{f.insert, f.bad}, 10); err == nil {
			t.Error("a batch with an error was accepted")
		}
		if got := asJSON(t, read(t, s, f.all, 100).Rows); got != f.rows {
			t.Fatalf("a failed batch left something behind: %s", got)
		}
	}
	done, err := s.Write(ctx, []string{f.update}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if f.conn.Kind != "redis" && (done[0].Affected == nil || *done[0].Affected != 1) {
		t.Errorf("update gave %s", asJSON(t, done))
	}
	if got := asJSON(t, read(t, s, f.one, 1).Rows); got != `[["Porto"]]` {
		t.Errorf("after the update: %s", got)
	}
}

// service goes the whole way: administrator, command line, agent, history.
func (f fixture) service(t *testing.T) {
	s := harness.Serve(t)
	add := func(name, env string) {
		flags := append([]string{"connections", "add", name, "--engine", string(f.conn.Kind), "--database", f.conn.Database, "--env", env}, f.flags...)
		input := ""
		if !f.engine.Spec().File {
			flags = append(flags, "--host", "localhost", "--port", fmt.Sprint(f.conn.Port), "--user", f.reader, "--write-user", f.writer, "--password-stdin")
			input = readerPassword + "\n" + writerPassword + "\n"
		}
		out := s.Want(0, input, flags...).Out
		if strings.Contains(out, "takes its port") != f.engine.Spec().PlainLogin {
			t.Errorf("the warning about a fake server is wrong: %s", out)
		}
		if strings.Contains(out, "can also write") {
			t.Errorf("the reader looks like a writer: %s", out)
		}
	}
	add("shop", "production")
	add("lab", "development")
	s.Want(3, "", "query", "shop", f.all) // nobody was allowed yet
	s.Want(0, "", "allow", s.User, "shop", "read")
	s.Want(2, "", "allow", s.User, "shop", "write") // not in production

	if out := s.Want(0, "", "connections").Out; !strings.Contains(out, "shop") || strings.Contains(out, "lab") || strings.Contains(out, "localhost") {
		t.Errorf("connections shows %s", out)
	}
	if out := s.Want(0, "", "query", "shop", f.one).Out; !strings.Contains(out, "Porto") {
		t.Errorf("query shows %s", out)
	}
	s.Want(0, "", "tables", "shop")
	s.Want(0, "", "describe", "shop", f.table)
	if out := s.Want(0, "", "export", "shop", f.table).Out; len(out) < 10 {
		t.Errorf("export gave %q", out)
	}
	if out := s.Want(0, "", "export", "shop", f.table, "--format", "json").Out; !json.Valid([]byte(out)) {
		t.Errorf("export gave invalid JSON: %s", out)
	}
	s.Want(4, "", "query", "shop", f.update)
	s.Want(4, "", "execute", "shop", f.update)
	s.Want(6, "", "query", "shop", f.bad)

	s.Want(0, "", "allow", s.User, "shop", "approval")
	s.Want(5, "", "execute", "shop", f.drop)
	s.Want(0, "", "reject", "1")
	s.Want(4, "", "request", "1")
	s.Want(5, "", "execute", "shop", f.insert)
	s.Want(0, "no\n", "approve", "2")
	s.Want(5, "", "request", "2")
	s.Want(0, "yes\n", "approve", "2")
	s.Want(0, "", "request", "2")
	s.Want(1, "yes\n", "approve", "2") // only once

	s.Want(0, "", "allow", s.User, "lab", "write")
	s.Want(0, "", "execute", "lab", f.update)
	s.Want(5, "", "execute", "lab", f.drop)
	f.agent(t, s)

	for _, want := range []string{"denied", "pending", "started", "done", "failed"} {
		if s.Want(0, "", "log", "--outcome", want, "--limit", "1").Out == "" {
			t.Errorf("no %s in the log", want)
		}
	}
	s.NeverSaid(readerPassword, writerPassword)
}

func (f fixture) agent(t *testing.T, s *harness.Service) {
	agent := s.MCP()
	if out, failed := s.Tool(agent, "list_connections", nil); failed || !strings.Contains(out, "shop") {
		t.Errorf("list_connections: %s", out)
	}
	if out, failed := s.Tool(agent, "list_tables", map[string]any{"connection": "shop"}); failed {
		t.Errorf("list_tables: %s", out)
	}
	if out, failed := s.Tool(agent, "describe_table", map[string]any{"connection": "shop", "table": f.table}); failed {
		t.Errorf("describe_table: %s", out)
	}
	if out, failed := s.Tool(agent, "query", map[string]any{"connection": "shop", "statement": f.one}); failed || !strings.Contains(out, "Porto") {
		t.Errorf("query: %s", out)
	}
	for _, attack := range append(f.attacks, f.update) {
		if out, failed := s.Tool(agent, "query", map[string]any{"connection": "shop", "statement": attack}); !failed {
			t.Errorf("the agent ran %s: %s", attack, out)
		}
	}
	out, failed := s.Tool(agent, "execute", map[string]any{"connection": "shop", "statement": f.update})
	if failed || !strings.Contains(out, `"pending"`) {
		t.Errorf("execute: %s", out)
	}
	var made struct{ Request int }
	if err := json.Unmarshal([]byte(out), &made); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		s.Run("yes\n", "approve", fmt.Sprint(made.Request))
	}()
	out, failed = s.Tool(agent, "get_request", map[string]any{"request": made.Request, "wait_seconds": 20})
	if failed || !strings.Contains(out, `"done"`) {
		t.Errorf("get_request: %s", out)
	}
}
