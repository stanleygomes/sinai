// Package run is what a user does with a database: look, read, change,
// export. Every call goes through the permission, the policy and the audit
// log, whatever interface it came from.
package run

import (
	"cmp"
	"context"
	"sync"
	"time"

	"github.com/stanleygomes/sinai/internal/core"
	"github.com/stanleygomes/sinai/internal/core/approval"
	"github.com/stanleygomes/sinai/internal/core/catalog"
	"github.com/stanleygomes/sinai/internal/core/policy"
	"github.com/stanleygomes/sinai/internal/domain"
)

// Session is a logged-in database.
type Session interface {
	Read(ctx context.Context, statement string, sink domain.Sink) error
	Write(ctx context.Context, statements []string, limit int) ([]domain.Result, error)
	Objects(ctx context.Context) ([]domain.Object, error)
	Describe(ctx context.Context, name string) (domain.Table, error)
	Everything(ctx context.Context, name string) (string, error)
}

// Databases reaches the engines.
type Databases interface {
	Classify(kind domain.Kind, text string) ([]domain.Statement, error)
	// Session logs in, or reuses a login. The errors it gives are clean.
	Session(ctx context.Context, c domain.Connection, write bool) (Session, error)
}

// Limits are the ceilings of one call.
type Limits struct {
	Rows, MaxRows int
	Bytes         int
	Statement     int
	Time          time.Duration
	LongTime      time.Duration
	AtOnce        int // calls of one user that run
	InLine        int // and that wait for their turn
}

// Usual are the limits of the service.
func Usual() Limits {
	return Limits{Rows: 100, MaxRows: 1000, Bytes: 1 << 20, Statement: 256 << 10, Time: 30 * time.Second, LongTime: 10 * time.Minute, AtOnce: 4, InLine: 32}
}

// Service runs what the policy lets run.
type Service struct {
	Catalog   *catalog.Catalog
	Book      *approval.Book
	Databases Databases
	Audit     core.Auditor
	Limits    Limits
	Now       func() time.Time

	mu    sync.Mutex
	lines map[uint32]*line
}

// line is where the calls of one user wait for their turn.
type line struct {
	places  chan struct{}
	waiting int
}

// enter waits for one of the places of a user; leave gives it back. An agent
// asks for many things at once, and they run a few at a time.
func (s *Service) enter(ctx context.Context, uid uint32) (leave func(), err error) {
	s.mu.Lock()
	if s.lines == nil {
		s.lines = map[uint32]*line{}
	}
	l := s.lines[uid]
	if l == nil {
		l = &line{places: make(chan struct{}, s.Limits.AtOnce)}
		s.lines[uid] = l
	}
	if l.waiting >= s.Limits.InLine {
		s.mu.Unlock()
		return nil, domain.Errorf(domain.Busy, "%d calls already wait for this user: wait for one to end", s.Limits.InLine)
	}
	l.waiting++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		l.waiting--
		s.mu.Unlock()
	}()
	select {
	case l.places <- struct{}{}:
		return func() { <-l.places }, nil
	case <-ctx.Done():
		return nil, domain.Errorf(domain.Busy, "%d calls already run for this user, and none ended in time", s.Limits.AtOnce)
	}
}

// call is one thing being done, and its line in the log.
type call struct {
	s     *Service
	start time.Time
	event core.Event
	conn  catalog.Visible
}

// begin checks the permission. When it refuses, the refusal is in the log.
func (s *Service) begin(who core.Caller, action, connection, statement string) (*call, error) {
	c := &call{s: s, start: s.Now(), event: core.Event{Caller: who, Action: action, Connection: connection, Statement: statement}}
	if len(statement) > s.Limits.Statement {
		c.event.Statement = statement[:1000]
		return nil, c.refuse(domain.Errorf(domain.Invalid, "the statement is too long (limit %d bytes)", s.Limits.Statement))
	}
	conn, err := s.Catalog.Access(who.UID, connection)
	if err != nil {
		return nil, c.refuse(err)
	}
	c.conn, c.event.Environment = conn, string(conn.Environment)
	return c, nil
}

// log writes the line of the call. A log that fails stops everything: what
// cannot be audited is not handed over.
func (c *call) log(outcome string) error {
	c.event.Outcome, c.event.Time = outcome, c.s.Now()
	c.event.Millis = c.event.Time.Sub(c.start).Milliseconds()
	if err := c.s.Audit.Record(c.event); err != nil {
		return domain.Errorf(domain.Internal, "the audit log cannot be written, so nothing runs")
	}
	return nil
}

func (c *call) refuse(why error) error {
	c.event.Error = why.Error()
	if err := c.log(core.Denied); err != nil {
		return err
	}
	return why
}

// end closes the call as done or failed.
func (c *call) end(failure error) error {
	outcome := core.Done
	if failure != nil {
		outcome, c.event.Error = core.Failed, failure.Error()
	}
	if err := c.log(outcome); err != nil {
		return err
	}
	return failure
}

func (c *call) count(n int64) { c.event.Rows = &n }

// List gives the connections a user may use.
func (s *Service) List(who core.Caller) ([]catalog.Visible, error) {
	c := &call{s: s, start: s.Now(), event: core.Event{Caller: who, Action: "connections"}}
	all := s.Catalog.For(who.UID)
	c.count(int64(len(all)))
	return all, c.end(nil)
}

// session enters the line and logs in to read.
func (s *Service) session(ctx context.Context, c *call, use func(Session) error) error {
	leave, err := s.enter(ctx, c.event.UID)
	if err != nil {
		return c.refuse(err)
	}
	defer leave()
	session, err := s.Databases.Session(ctx, c.conn.Connection, false)
	if err == nil {
		err = use(session)
	}
	return c.end(err)
}

// Objects lists the tables of a connection.
func (s *Service) Objects(ctx context.Context, who core.Caller, connection string) ([]domain.Object, error) {
	c, err := s.begin(who, "tables", connection, "")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, s.Limits.Time)
	defer cancel()
	var out []domain.Object
	err = s.session(ctx, c, func(db Session) error {
		out, err = db.Objects(ctx)
		c.count(int64(len(out)))
		return err
	})
	return out, err
}

// Describe tells how a table is made.
func (s *Service) Describe(ctx context.Context, who core.Caller, connection, name string) (domain.Table, error) {
	c, err := s.begin(who, "describe", connection, "")
	if err != nil {
		return domain.Table{}, err
	}
	c.event.Detail = name
	ctx, cancel := context.WithTimeout(ctx, s.Limits.Time)
	defer cancel()
	var out domain.Table
	err = s.session(ctx, c, func(db Session) error {
		out, err = db.Describe(ctx, name)
		return err
	})
	return out, err
}

// judge classifies a text and applies the policy.
func (c *call) judge() ([]domain.Statement, domain.Statement, policy.Decision, error) {
	statements, err := c.s.Databases.Classify(c.conn.Kind, c.event.Statement)
	if err != nil {
		return nil, domain.Statement{}, policy.Deny, err
	}
	worst := domain.Worst(statements)
	c.event.Class = worst.Class.String()
	return statements, worst, policy.Decide(c.conn.Level, c.conn.Environment, worst.Class), nil
}

// Query reads. It never changes anything, whatever the level.
func (s *Service) Query(ctx context.Context, who core.Caller, connection, statement string, limit int) (domain.Rows, error) {
	c, err := s.begin(who, "query", connection, statement)
	if err != nil {
		return domain.Rows{}, err
	}
	if limit < 0 {
		return domain.Rows{}, c.refuse(domain.Errorf(domain.Invalid, "the limit of rows is a number above zero"))
	}
	if limit == 0 {
		limit = s.Limits.Rows
	}
	keep := &keeper{limit: min(limit, s.Limits.MaxRows), bytes: s.Limits.Bytes}
	ctx, cancel := context.WithTimeout(ctx, s.Limits.Time)
	defer cancel()
	err = s.read(ctx, c, keep)
	return keep.rows, err
}

// Export hands every row to sink, without the limit of rows of a query.
func (s *Service) Export(ctx context.Context, who core.Caller, connection, statement, table string, sink domain.Sink) error {
	c, err := s.begin(who, "export", connection, statement)
	if err != nil {
		return err
	}
	c.event.Detail = table
	ctx, cancel := context.WithTimeout(ctx, s.Limits.LongTime)
	defer cancel()
	if table == "" {
		return s.read(ctx, c, &counter{sink: sink})
	}
	count := &counter{sink: sink}
	return s.session(ctx, c, func(db Session) error {
		text, err := db.Everything(ctx, table)
		if err != nil {
			return err
		}
		c.event.Statement = text
		defer func() { c.count(count.n) }()
		return db.Read(ctx, text, count)
	})
}

type counted interface {
	domain.Sink
	total() int64
}

func (s *Service) read(ctx context.Context, c *call, sink counted) error {
	statements, worst, _, err := c.judge()
	if err != nil {
		return c.refuse(err)
	}
	if worst.Class != domain.ClassRead {
		return c.refuse(notRead(worst))
	}
	if len(statements) != 1 {
		return c.refuse(domain.Errorf(domain.Invalid, "query takes one statement at a time"))
	}
	return s.session(ctx, c, func(db Session) error {
		defer func() { c.count(sink.total()) }()
		return db.Read(ctx, statements[0].Text, sink)
	})
}

func notRead(worst domain.Statement) error {
	if worst.Class == domain.ClassForbidden {
		return domain.Errorf(domain.Denied, "refused: %s", cmp.Or(worst.Reason, "Sinai never runs this"))
	}
	why := worst.Class.String()
	if worst.Reason != "" {
		why += ", " + worst.Reason
	}
	return domain.Errorf(domain.Denied, "query only reads, and this does more (%s); to change data, use execute", why)
}
