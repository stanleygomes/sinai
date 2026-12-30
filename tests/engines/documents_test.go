package engines

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stanleygomes/sinai/internal/domain"
)

// MongoDB and Redis have no SQL, and their transactions have other limits.
// Here too, every check looks through the client of the database itself.

const (
	mongoTake = "db.accounts.updateOne({_id: 1}, {$inc: {amount: -30}})"
	mongoGive = "db.accounts.updateOne({_id: 2}, {$inc: {amount: 30}})"
	mongoTwin = "db.accounts.insertOne({_id: 1})"
	mongoNap  = "db.customers.aggregate([{$project: {a: {$range: [0, 1000000]}}}, {$unwind: '$a'}, {$count: 'n'}])"
)

// transactionsMongo: alone means a server that is not a replica set.
func (f fixture) transactionsMongo(t *testing.T, alone bool) {
	shop := func(q string) string { return strings.TrimSpace(f.admin("db = db.getSiblingDB('shop'); " + q)) }
	l := ledger{ask: func(string) string {
		return shop("db.accounts.find().sort({_id: 1}).toArray().map(a => a.amount).join(' ')")
	}}
	reset := func(third string) {
		shop("db.accounts.deleteMany({}); db.accounts.insertMany([{_id: 1, amount: 100}, {_id: 2, amount: 100}" + third + "]); 0")
	}
	ctx, w := context.Background(), f.open(t, f.writer, writerPassword, false)
	fails := func(name, amounts string, batch ...string) error {
		t.Helper()
		_, err := w.Write(ctx, batch, 10)
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		l.want(t, name, amounts)
		t.Logf("said: %v", err)
		return err
	}
	reset("")
	if _, err := w.Write(ctx, []string{mongoTake}, 10); err != nil {
		t.Fatal(err)
	}
	l.want(t, "one statement is saved at once", "70 100")
	if alone {
		reset("")
		_ = fails("two statements are refused before anything runs", "100 100", mongoTake, mongoGive)
		err := fails("insertMany that breaks", "100 100 5", "db.accounts.insertMany([{_id: 3, amount: 5}, {_id: 1}, {_id: 4, amount: 5}])")
		if !strings.Contains(err.Error(), "was saved") {
			t.Errorf("it does not tell that a part stayed: %v", err)
		}
		return
	}
	if _, err := w.Write(ctx, []string{mongoGive, mongoTake, mongoGive}, 10); err != nil {
		t.Fatal(err)
	}
	l.want(t, "statements are saved together", "40 160")

	reset("")
	_ = fails("the last breaks a key: nothing stays", "100 100", mongoTake, mongoGive, mongoTwin)
	_ = fails("insertMany that breaks: nothing stays", "100 100", "db.accounts.insertMany([{_id: 3, amount: 5}, {_id: 1}, {_id: 4, amount: 5}])")
	reset(", {_id: 3, amount: 'text'}")
	_ = fails("updateMany that breaks: nothing stays", "100 100 text", "db.accounts.updateMany({}, {$inc: {amount: 1}})")

	reset("")
	r := f.open(t, f.reader, readerPassword, true)
	ended := make(chan error, 1)
	go func() {
		_, err := w.Write(ctx, []string{mongoTake, mongoNap, mongoGive}, 10)
		ended <- err
	}()
	time.Sleep(250 * time.Millisecond)
	if got := asJSON(t, read(t, r, "db.accounts.distinct('amount', {_id: 1})", 1).Rows); got != "[[100]]" {
		t.Errorf("a read half way saw %s", got)
	}
	select {
	case <-ended:
		t.Error("the batch ended too soon to prove anything")
	default:
	}
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	l.want(t, "at the end, everything appears", "70 130")

	reset("")
	short, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	if _, err := w.Write(short, []string{mongoTake, f.slow, mongoGive}, 10); domain.CodeOf(err) != domain.Timeout {
		t.Errorf("a batch out of time gave %v", err)
	}
	time.Sleep(time.Second)
	l.want(t, "out of time half way: nothing stays", "100 100")
	if got := f.admin("db.serverStatus().transactions.currentOpen.toString()"); strings.TrimSpace(got) != "0" {
		t.Errorf("transactions left open: %s", got)
	}

	w, lost := f.deafWriter(t, func(b []byte) bool { return !strings.Contains(string(b), "hello") && says("committransaction")(b) })
	short, cancel = context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := w.Write(short, []string{mongoTake, mongoGive}, 10)
	if !lost.Load() || err == nil || !strings.Contains(err.Error(), "may have been saved") {
		t.Errorf("the answer to the commit was lost (%v), and the error is: %v", lost.Load(), err)
	}
	l.want(t, "the answer to the commit was lost, but it is saved", "70 130")
}

func (f fixture) transactionsRedis(t *testing.T) {
	l := ledger{ask: func(string) string { return f.admin("MGET a b") }}
	reset := func() { f.admin("MSET a 100 b 100 word text") }
	ctx, w := context.Background(), f.open(t, f.writer, writerPassword, false)
	reset()
	if _, err := w.Write(ctx, []string{"DECRBY a 30"}, 10); err != nil {
		t.Fatal(err)
	}
	l.want(t, "one command is saved at once", "70 100")
	reset()
	if _, err := w.Write(ctx, []string{"DECRBY a 30", "INCRBY b 30"}, 10); err != nil {
		t.Fatal(err)
	}
	l.want(t, "two commands are saved together", "70 130")
	reset()
	_, err := w.Write(ctx, []string{"DECRBY a 30", "INCRBY b", "INCRBY b 30"}, 10)
	l.want(t, "a malformed command: nothing stays", "100 100")
	if err == nil || strings.Contains(err.Error(), "saved") {
		t.Errorf("a malformed command gave %v", err)
	}
	_, err = w.Write(ctx, []string{"DECRBY a 30", "INCRBY word 1", "INCRBY b 30"}, 10)
	l.want(t, "a command that fails while running: the others stay", "70 130")
	if err == nil || !strings.Contains(err.Error(), "the other 2 were saved") {
		t.Errorf("Redis does not undo, and the error is: %v", err)
	}
	t.Logf("said: %v", err)
	reset()
	w, lost := f.deafWriter(t, says("exec"))
	_, err = w.Write(ctx, []string{"DECRBY a 30", "INCRBY b 30"}, 10)
	if !lost.Load() || err == nil || !strings.Contains(err.Error(), "may have been saved") {
		t.Errorf("the answer to EXEC was lost (%v), and the error is: %v", lost.Load(), err)
	}
	l.want(t, "the answer to EXEC was lost, but it is saved", "70 130")
}
