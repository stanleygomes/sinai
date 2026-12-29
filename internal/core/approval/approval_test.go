package approval

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stanleygomes/sinai/internal/domain"
)

type memory struct{ all []Request }

func (m *memory) LoadRequests() ([]Request, error) { return m.all, nil }
func (m *memory) SaveRequests(a []Request) error   { m.all = a; return nil }

func open(t *testing.T, m *memory, now *time.Time) *Book {
	t.Helper()
	b, err := Open(m, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRunsOnlyOnce(t *testing.T) {
	now := time.Now()
	b := open(t, &memory{}, &now)
	r, err := b.Add(Request{UID: 1, Statement: "x"})
	if err != nil || r.ID != 1 {
		t.Fatal(r, err)
	}
	var wins sync.Map
	var group sync.WaitGroup
	for i := range 20 {
		group.Go(func() {
			if _, err := b.Take(r.ID, "root"); err == nil {
				wins.Store(i, true)
			}
		})
	}
	group.Wait()
	n := 0
	wins.Range(func(any, any) bool { n++; return true })
	if n != 1 {
		t.Fatalf("taken %d times", n)
	}
	if _, err := b.Finish(r.ID, nil, errors.New("boom")); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.Get(r.ID); got.Status != Failed || got.Error != "boom" {
		t.Errorf("%+v", got)
	}
	if _, err := b.Take(r.ID, "root"); err == nil {
		t.Error("ran again after its end")
	}
}

func TestExpiresAndLimits(t *testing.T) {
	now := time.Now()
	b := open(t, &memory{}, &now)
	for range PerUser {
		if _, err := b.Add(Request{UID: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Add(Request{UID: 1}); domain.CodeOf(err) != domain.Busy {
		t.Errorf("limit: %v", err)
	}
	if _, err := b.Add(Request{UID: 2}); err != nil {
		t.Errorf("another user: %v", err)
	}
	now = now.Add(Life)
	if _, err := b.Take(1, "root"); err == nil {
		t.Error("ran after expiring")
	}
	if _, err := b.Add(Request{UID: 1}); err != nil {
		t.Errorf("expired ones still count: %v", err)
	}
}

func TestRestartDoesNotRunAgain(t *testing.T) {
	now := time.Now()
	m := &memory{}
	b := open(t, m, &now)
	r, _ := b.Add(Request{UID: 1})
	if _, err := b.Take(r.ID, "root"); err != nil {
		t.Fatal(err)
	}
	b = open(t, m, &now)
	if got, _ := b.Get(r.ID); got.Status != Failed {
		t.Errorf("got %s", got.Status)
	}
}
