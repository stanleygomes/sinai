// Package approval keeps the changes that wait for a person. A request runs
// at most once, exactly as it was written, and only while the connection
// and the permission are the ones it was made for.
package approval

import (
	"slices"
	"sync"
	"time"

	"github.com/stanleygomes/sinai/internal/domain"
)

// Status is where a request stands.
type Status string

// The statuses.
const (
	Pending  Status = "pending"
	Running  Status = "running"
	Done     Status = "done"
	Failed   Status = "failed"
	Rejected Status = "rejected"
	Expired  Status = "expired"
)

const (
	// Life is how long a request waits.
	Life = 15 * time.Minute
	// PerUser is how many may wait at once: a person drowned in questions
	// stops reading them.
	PerUser = 10
	kept    = 500
)

// Request is a change that waits, or its end.
type Request struct {
	ID          int                `json:"id"`
	UID         uint32             `json:"uid"`
	User        string             `json:"user"`
	Program     string             `json:"program,omitempty"`
	Via         string             `json:"via,omitempty"`
	Connection  string             `json:"connection"`
	Version     int64              `json:"version"`
	Environment domain.Environment `json:"environment"`
	Statement   string             `json:"statement"`
	Class       string             `json:"class"`
	Reason      string             `json:"reason,omitempty"`
	Status      Status             `json:"status"`
	Created     time.Time          `json:"created"`
	Expires     time.Time          `json:"expires"`
	DecidedBy   string             `json:"decided_by,omitempty"`
	Results     []domain.Result    `json:"results,omitempty"`
	Error       string             `json:"error,omitempty"`
}

// Store keeps the requests between runs.
type Store interface {
	LoadRequests() ([]Request, error)
	SaveRequests(all []Request) error
}

// Book holds the requests.
type Book struct {
	mu    sync.Mutex
	all   []Request
	store Store
	now   func() time.Time
}

// Open reads what is stored. A request that was running when the service
// stopped has an unknown end, and never runs again.
func Open(store Store, now func() time.Time) (*Book, error) {
	all, err := store.LoadRequests()
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].Status == Running {
			all[i].Status, all[i].Error = Failed, "the service stopped while it ran: check the database before trying again"
		}
	}
	return &Book{all: all, store: store, now: now}, nil
}

// change edits a copy and keeps it only when it was saved.
func (b *Book) change(edit func(all []Request) ([]Request, error)) error {
	next := slices.Clone(b.all)
	b.expire(next)
	next, err := edit(next)
	if err != nil {
		return err
	}
	if len(next) > kept {
		next = next[len(next)-kept:]
	}
	if err := b.store.SaveRequests(next); err != nil {
		return err
	}
	b.all = next
	return nil
}

func (b *Book) expire(all []Request) {
	for i := range all {
		if all[i].Status == Pending && !b.now().Before(all[i].Expires) {
			all[i].Status = Expired
		}
	}
}

// Add puts a request in line and gives it a number.
func (b *Book) Add(r Request) (Request, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	err := b.change(func(all []Request) ([]Request, error) {
		waiting := 0
		for _, o := range all {
			if o.UID == r.UID && o.Status == Pending {
				waiting++
			}
			r.ID = max(r.ID, o.ID)
		}
		if waiting >= PerUser {
			return nil, domain.Errorf(domain.Busy, "%d requests already wait for approval: wait for an answer first", waiting)
		}
		r.ID++
		r.Status, r.Created, r.Expires = Pending, b.now(), b.now().Add(Life)
		return append(all, r), nil
	})
	return r, err
}

func find(all []Request, id int) (int, error) {
	i := slices.IndexFunc(all, func(r Request) bool { return r.ID == id })
	if i < 0 {
		return 0, domain.Errorf(domain.NotFound, "no request %d", id)
	}
	return i, nil
}

// Get gives one request.
func (b *Book) Get(id int) (Request, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.expire(b.all)
	i, err := find(b.all, id)
	if err != nil {
		return Request{}, err
	}
	return b.all[i], nil
}

// List gives the requests that match, the newest first.
func (b *Book) List(match func(Request) bool) []Request {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.expire(b.all)
	var out []Request
	for _, r := range slices.Backward(b.all) {
		if match(r) {
			out = append(out, r)
		}
	}
	return out
}

func (b *Book) decide(id int, who string, status Status) (Request, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out Request
	err := b.change(func(all []Request) ([]Request, error) {
		i, err := find(all, id)
		if err != nil {
			return nil, err
		}
		if all[i].Status != Pending {
			return nil, domain.Errorf(domain.Conflict, "request %d is %s, it no longer waits", id, all[i].Status)
		}
		all[i].Status, all[i].DecidedBy = status, who
		out = all[i]
		return all, nil
	})
	return out, err
}

// Take marks a waiting request as running. Only one call gets it.
func (b *Book) Take(id int, who string) (Request, error) { return b.decide(id, who, Running) }

// Reject says no.
func (b *Book) Reject(id int, who string) (Request, error) { return b.decide(id, who, Rejected) }

// Finish records how a running request ended.
func (b *Book) Finish(id int, results []domain.Result, failure error) (Request, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out Request
	err := b.change(func(all []Request) ([]Request, error) {
		i, err := find(all, id)
		if err != nil {
			return nil, err
		}
		all[i].Status, all[i].Results = Done, results
		if failure != nil {
			all[i].Status, all[i].Error = Failed, failure.Error()
		}
		out = all[i]
		return all, nil
	})
	return out, err
}
