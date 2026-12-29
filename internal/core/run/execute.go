package run

import (
	"context"
	"slices"

	"github.com/stanleygomes/sinai/internal/core"
	"github.com/stanleygomes/sinai/internal/core/approval"
	"github.com/stanleygomes/sinai/internal/core/policy"
	"github.com/stanleygomes/sinai/internal/domain"
)

// Execution is what came of a change: its results, or a request that waits.
type Execution struct {
	Results []domain.Result
	Request *approval.Request
}

// Execute changes data, or puts the change in line for a person.
func (s *Service) Execute(ctx context.Context, who core.Caller, connection, statement string) (Execution, error) {
	c, err := s.begin(who, "execute", connection, statement)
	if err != nil {
		return Execution{}, err
	}
	statements, worst, decision, err := c.judge()
	if err != nil {
		return Execution{}, c.refuse(err)
	}
	switch decision {
	case policy.Run:
		results, err := s.change(ctx, c, statements)
		return Execution{Results: results}, err
	case policy.Ask:
		return s.ask(c, worst)
	}
	if worst.Class == domain.ClassForbidden {
		return Execution{}, c.refuse(notRead(worst))
	}
	return Execution{}, c.refuse(domain.Errorf(domain.Denied, "you can only read on %q", connection))
}

func (s *Service) ask(c *call, worst domain.Statement) (Execution, error) {
	e := c.event
	r, err := s.Book.Add(approval.Request{
		UID: e.UID, User: e.User, Program: e.Program, Via: e.Via, Connection: e.Connection, Version: c.conn.Version,
		Environment: c.conn.Environment, Statement: e.Statement, Class: e.Class, Reason: worst.Reason,
	})
	if err != nil {
		return Execution{}, c.refuse(err)
	}
	c.event.Request = r.ID
	return Execution{Request: &r}, c.log(core.Pending)
}

// change runs statements that are already allowed. They are in the log
// before they run, so that a crash cannot hide them.
func (s *Service) change(ctx context.Context, c *call, statements []domain.Statement) ([]domain.Result, error) {
	turn, cancelTurn := context.WithTimeout(ctx, s.Limits.Time)
	defer cancelTurn()
	leave, err := s.enter(turn, c.event.UID)
	if err != nil {
		return nil, c.refuse(err)
	}
	defer leave()
	if err := c.log(core.Started); err != nil {
		return nil, err
	}
	limit := s.Limits.Time
	if c.event.Request != 0 {
		limit = s.Limits.LongTime
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	texts := make([]string, len(statements))
	for i, st := range statements {
		texts[i] = st.Text
	}
	session, err := s.Databases.Session(ctx, c.conn.Connection, true)
	if err != nil {
		return nil, c.end(err)
	}
	results, err := session.Write(ctx, texts, s.Limits.Rows)
	total := int64(0)
	for _, r := range results {
		if r.Affected != nil {
			total += *r.Affected
		} else if r.Rows != nil {
			total += int64(len(r.Rows.Rows))
		}
	}
	c.count(total)
	return results, c.end(err)
}

// Requests lists the requests of a user, the newest first.
func (s *Service) Requests(who core.Caller) []approval.Request {
	return s.Book.List(func(r approval.Request) bool { return r.UID == who.UID })
}

// Request gives one request of a user. That of another is not there.
func (s *Service) Request(who core.Caller, id int) (approval.Request, error) {
	r, err := s.Book.Get(id)
	if err == nil && r.UID != who.UID {
		return approval.Request{}, domain.Errorf(domain.NotFound, "no request %d", id)
	}
	return r, err
}

// Waiting lists every request that waits, for the administrator.
func (s *Service) Waiting() []approval.Request {
	return s.Book.List(func(r approval.Request) bool { return r.Status == approval.Pending })
}

// Approve runs a request, once. The permission and the policy are checked
// again: they may have changed since it was made. seen is the statement the
// person read; another one does not run.
func (s *Service) Approve(ctx context.Context, admin core.Caller, id int, seen string) (approval.Request, error) {
	r, err := s.Book.Get(id)
	if err != nil {
		return r, err
	}
	c := &call{s: s, start: s.Now(), event: core.Event{Caller: admin, Action: "approve", Connection: r.Connection, Statement: r.Statement, Request: id, Detail: "for " + r.User}}
	if seen != r.Statement {
		return r, c.refuse(domain.Errorf(domain.Conflict, "the statement approved is not the one of request %d", id))
	}
	conn, err := s.Catalog.Access(r.UID, r.Connection)
	if err != nil || conn.Version != r.Version {
		if _, err := s.Book.Reject(id, "sinai"); err != nil {
			return r, c.refuse(err)
		}
		return r, c.refuse(domain.Errorf(domain.Conflict, "the connection or the permission changed since request %d: it must be made again", id))
	}
	c.conn, c.event.Environment = conn, string(conn.Environment)
	statements, _, decision, err := c.judge()
	if err != nil {
		return r, c.refuse(err)
	}
	if !slices.Contains([]policy.Decision{policy.Ask, policy.Run}, decision) {
		return r, c.refuse(domain.Errorf(domain.Denied, "%s can no longer do this on %q", r.User, r.Connection))
	}
	if r, err = s.Book.Take(id, admin.User); err != nil {
		return r, c.refuse(err)
	}
	results, failure := s.change(context.WithoutCancel(ctx), c, statements)
	return s.Book.Finish(id, results, failure)
}

// Reject says no to a request.
func (s *Service) Reject(admin core.Caller, id int) (approval.Request, error) {
	r, err := s.Book.Reject(id, admin.User)
	if err != nil {
		return r, err
	}
	c := &call{s: s, start: s.Now(), event: core.Event{Caller: admin, Action: "reject", Connection: r.Connection, Statement: r.Statement, Request: id, Detail: "for " + r.User}}
	return r, c.end(nil)
}
