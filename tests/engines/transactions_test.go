package engines

import (
	"bytes"
	"context"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
	"github.com/stanleygomes/sinai/tests/harness"
)

// ledger is what the tests of transactions need. Every check looks from
// outside: through the client of the database itself, never through Sinai.
type ledger struct {
	// ask runs statements in the client of the database, as administrator.
	ask func(statements string) string
	// nap takes about two seconds inside a transaction.
	nap string
	// open counts the transactions that the logins of Sinai have open.
	open func() string
	// cut closes the logins of Sinai in the server.
	cut func()
	// hold changes the account 1 to 1, waits three seconds and gives up.
	hold string
	// dirty reads what is not committed; empty when the server cannot.
	dirty string
	// level reads the isolation of the transaction it runs in, and wantLevel is it.
	level, wantLevel string
	// commits tells whether a message to the server is the COMMIT.
	commits func(message []byte) bool
	// late breaks a rule that is only checked in the COMMIT.
	late string
	// ddlCommits: the server commits when the structure changes.
	ddlCommits bool
	// hidden are procedures that fail, or end the transaction, after they
	// have already given an answer.
	hidden []string
}

const (
	accounts = `
create table accounts (id int primary key, amount int not null, note varchar(9));
insert into accounts (id, amount) values (1, 100);
insert into accounts (id, amount) values (2, 100);
`
	take = "update accounts set amount = amount - 30 where id = 1"
	give = "update accounts set amount = amount + 30 where id = 2"
	twin = "insert into accounts (id, amount) values (1, 0)"
)

func (l ledger) amounts() string {
	return strings.Join(strings.Fields(l.ask("select amount from accounts order by id")), " ")
}

func (l ledger) want(t *testing.T, when, amounts string) {
	t.Helper()
	got := l.amounts()
	if got != amounts {
		t.Errorf("%s: the accounts have %q, want %q", when, got, amounts)
		return
	}
	t.Logf("%-52s accounts: %s", when, got)
}

// closed: no transaction of Sinai stays open in the server.
func (l ledger) closed(t *testing.T) {
	t.Helper()
	var left string
	for range 40 {
		if left = strings.TrimSpace(l.open()); left == "0" {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Errorf("transactions of Sinai left open: %q", left)
}

func (l ledger) reset() { l.ask("update accounts set amount = 100") }

// transactions checks commit, rollback and isolation of a SQL server.
func (f fixture) transactions(t *testing.T) {
	for _, c := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"commit", f.commit}, {"rollback", f.rollback}, {"isolation", f.isolation}, {"interrupted", f.interrupted},
		{"structure", f.structureInside}, {"hidden", f.hiddenErrors}, {"unconfirmed", f.unconfirmed}, {"killed", f.killed},
	} {
		f.ledger.reset()
		t.Run(c.name, c.run)
		f.ledger.closed(t)
	}
}

func (f fixture) commit(t *testing.T) {
	l, w := f.ledger, f.open(t, f.writer, writerPassword, false)
	ctx := context.Background()
	if _, err := w.Write(ctx, []string{take}, 10); err != nil {
		t.Fatal(err)
	}
	l.want(t, "one statement is saved at once", "70 100")
	l.closed(t)
	if _, err := w.Write(ctx, []string{give}, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(ctx, []string{take, give}, 10); err != nil {
		t.Fatal(err)
	}
	l.want(t, "two statements are saved together", "40 160")
	var wait sync.WaitGroup
	for range 20 {
		wait.Go(func() {
			if _, err := w.Write(ctx, []string{"update accounts set amount = amount - 1 where id = 1", "update accounts set amount = amount + 1 where id = 2"}, 10); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	l.want(t, "20 transfers at the same time lose nothing", "20 180")
}

func (f fixture) rollback(t *testing.T) {
	l, w := f.ledger, f.open(t, f.writer, writerPassword, false)
	batches := map[string][]string{
		"the last statement is wrong":  {take, give, f.bad},
		"the last breaks a key":        {take, give, twin},
		"the one in the middle breaks": {take, twin, give},
	}
	if l.late != "" {
		batches["a rule fails only in the COMMIT"] = []string{take, give, l.late}
	}
	for name, batch := range batches {
		if _, err := w.Write(context.Background(), batch, 10); domain.CodeOf(err) != domain.Database {
			t.Errorf("%s: gave %v", name, err)
		}
		l.want(t, name+": nothing stays", "100 100")
	}
	r := f.open(t, f.reader, readerPassword, true)
	read(t, r, "select amount from accounts", 1)
	l.closed(t)
}

func (f fixture) isolation(t *testing.T) {
	l, w := f.ledger, f.open(t, f.writer, writerPassword, false)
	r := f.open(t, f.reader, readerPassword, true)
	if l.level != "" {
		done, err := w.Write(context.Background(), []string{l.level}, 10)
		if err != nil {
			t.Fatal(err)
		}
		if got := asJSON(t, done[0].Rows.Rows); got != l.wantLevel {
			t.Errorf("isolation of a write: %s, want %s", got, l.wantLevel)
		}
		if got := asJSON(t, read(t, r, l.level, 1).Rows); got != l.wantLevel {
			t.Errorf("isolation of a read: %s, want %s", got, l.wantLevel)
		}
		t.Logf("isolation: %s", l.wantLevel)
	}
	const one = "select amount from accounts where id = 1"

	// Nobody sees half of a transaction of Sinai.
	ended := make(chan error, 1)
	go func() {
		_, err := w.Write(context.Background(), []string{take, l.nap, give}, 10)
		ended <- err
	}()
	time.Sleep(900 * time.Millisecond)
	if l.dirty != "" { // readers wait, so prove that the half is there
		if got := strings.Join(strings.Fields(l.ask(l.dirty)), " "); got != "70 100" {
			t.Errorf("without isolation, the half made is %q", got)
		}
	} else {
		l.want(t, "half way, others still see the old values", "100 100")
	}
	if got := asJSON(t, read(t, r, "select sum(amount) from accounts", 1).Rows); !strings.Contains(got, "200") {
		t.Errorf("a read half way saw %s", got)
	}
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	l.want(t, "at the end, everything appears", "70 130")

	// Sinai does not see what others have not committed.
	l.reset()
	wait := make(chan struct{})
	go func() { l.ask(l.hold); close(wait) }()
	time.Sleep(1200 * time.Millisecond)
	select {
	case <-wait:
		t.Error("the other transaction ended too soon to prove anything")
	default:
	}
	if got := asJSON(t, read(t, r, one, 1).Rows); !strings.Contains(got, "100") {
		t.Errorf("a read saw what was never committed: %s", got)
	}
	<-wait
}

func (f fixture) interrupted(t *testing.T) {
	l, w := f.ledger, f.open(t, f.writer, writerPassword, false)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := w.Write(ctx, []string{take, l.nap, give}, 10); domain.CodeOf(err) != domain.Timeout {
		t.Errorf("a batch out of time gave %v", err)
	}
	l.closed(t)
	time.Sleep(2 * time.Second)
	l.want(t, "out of time half way: nothing stays", "100 100")
	if l.cut == nil {
		return
	}
	ended := make(chan error, 1)
	go func() {
		_, err := w.Write(context.Background(), []string{take, l.nap, give}, 10)
		ended <- err
	}()
	time.Sleep(900 * time.Millisecond)
	l.cut()
	if err := <-ended; err == nil {
		t.Error("a batch cut by the server gave no error")
	} else {
		t.Logf("cut by the server: %v", err)
	}
	l.want(t, "connection cut half way: nothing stays", "100 100")
	if _, err := w.Write(context.Background(), []string{take, give}, 10); err != nil {
		t.Errorf("after the cut: %v", err)
	}
	l.want(t, "and the next call works, once", "70 130")
}

func (f fixture) structureInside(t *testing.T) {
	l, w := f.ledger, f.open(t, f.writer, writerPassword, false)
	for _, change := range []string{
		"create table extra (id int)", "alter table accounts drop column note", "/* tidy */ drop table orders", "-- tidy\ndrop table orders",
	} {
		_, err := w.Write(context.Background(), []string{take, change, twin}, 10)
		if want := map[bool]domain.Code{true: domain.Invalid, false: domain.Database}[l.ddlCommits]; domain.CodeOf(err) != want {
			t.Errorf("%s: gave %v", change, err)
		}
		l.want(t, "with "+strings.ReplaceAll(change, "\n", " ")+": nothing stays", "100 100")
	}
	l.ask("select note from accounts")
	l.ask("select id from orders")
}

func (f fixture) hiddenErrors(t *testing.T) {
	l, w := f.ledger, f.open(t, f.writer, writerPassword, false)
	for _, call := range l.hidden {
		for _, batch := range [][]string{{call}, {take, call, give}} {
			if _, err := w.Write(context.Background(), batch, 10); err == nil {
				t.Errorf("%v: the error was not told", batch)
			}
			l.want(t, strings.Join(batch, "; ")+": nothing stays", "100 100")
			l.reset()
		}
	}
}

// deaf loses the answer to the COMMIT: the server saved, and nobody knows.
type deaf struct {
	net.Conn
	commits func([]byte) bool
	lost    *atomic.Bool
}

func (d deaf) Read(b []byte) (int, error) {
	n, err := d.Conn.Read(b)
	if d.lost.Load() {
		return 0, io.EOF
	}
	return n, err
}

func (d deaf) Write(b []byte) (int, error) {
	commit := d.commits(b)
	if commit {
		d.lost.Store(true)
	}
	n, err := d.Conn.Write(b)
	if commit {
		time.Sleep(500 * time.Millisecond) // the server has the time to save
		_ = d.Close()
	}
	return n, err
}

func (f fixture) deafWriter(t *testing.T, commits func([]byte) bool) (engine.Session, *atomic.Bool) {
	t.Helper()
	target, lost := f.target(f.writer, writerPassword, false), new(atomic.Bool)
	dial := target.Dial
	target.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		c, err := dial(ctx, network, address)
		return deaf{c, commits, lost}, err
	}
	s, err := f.engine.Open(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, lost
}

func (f fixture) unconfirmed(t *testing.T) {
	if f.ledger.commits == nil {
		return
	}
	w, lost := f.deafWriter(t, f.ledger.commits)
	_, err := w.Write(context.Background(), []string{take, give}, 10)
	if !lost.Load() {
		t.Fatalf("the COMMIT was not seen on the wire (%v)", err)
	}
	if err == nil || !strings.Contains(err.Error(), "may have been saved") {
		t.Errorf("the answer to the COMMIT was lost, and the error is: %v", err)
	}
	t.Logf("said: %v", err)
	f.ledger.want(t, "the answer to the COMMIT was lost, but it is saved", "70 130")
}

// killed ends the service with no goodbye in the middle of a batch.
func (f fixture) killed(t *testing.T) {
	s := harness.Serve(t)
	flags := append([]string{"connections", "add", "lab", "--engine", string(f.conn.Kind), "--database", f.conn.Database, "--env", "development"}, f.flags...)
	input := ""
	if !f.engine.Spec().File {
		flags = append(flags, "--host", "localhost", "--port", port(f), "--user", f.reader, "--write-user", f.writer, "--password-stdin")
		input = readerPassword + "\n" + writerPassword + "\n"
	}
	s.Want(0, input, flags...)
	s.Want(0, "", "allow", s.User, "lab", "approval")
	s.Want(5, "", "execute", "lab", strings.Join([]string{take, f.ledger.nap, give}, ";"))
	ended := make(chan harness.Answer, 1)
	go func() { ended <- s.Run("yes\n", "approve", "1") }()
	time.Sleep(1200 * time.Millisecond)
	s.Kill()
	if a := <-ended; a.Code == 0 {
		t.Errorf("the service died, and approve says %s", a.Out)
	}
	f.ledger.closed(t)
	f.ledger.want(t, "service killed half way: nothing stays", "100 100")
	s.Start()
	if out := s.Want(0, "", "log", "--outcome", "started").Out; !strings.Contains(out, "amount - 30") {
		t.Errorf("the history does not have the batch: %s", out)
	}
	if out := s.Want(0, "", "log", "--outcome", "done").Out; strings.Contains(out, "amount - 30") {
		t.Errorf("the history says it was done: %s", out)
	}
}

func says(word string) func([]byte) bool {
	return func(b []byte) bool { return bytes.Contains(bytes.ToLower(b), []byte(word)) }
}
