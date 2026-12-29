package run

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stanleygomes/sinai/internal/core"
	"github.com/stanleygomes/sinai/internal/core/approval"
	"github.com/stanleygomes/sinai/internal/core/catalog"
	"github.com/stanleygomes/sinai/internal/domain"
)

// memory is a store that forgets.
type memory struct {
	data     catalog.Data
	requests []approval.Request
}

func (m *memory) Load() (catalog.Data, error)               { return m.data, nil }
func (m *memory) Save(d catalog.Data) error                 { m.data = d; return nil }
func (m *memory) LoadRequests() ([]approval.Request, error) { return m.requests, nil }
func (m *memory) SaveRequests(all []approval.Request) error { m.requests = all; return nil }

// fake is a database where the first word of a statement is its class.
type fake struct {
	ran  []string
	fail error
}

func (f *fake) Classify(_ domain.Kind, text string) ([]domain.Statement, error) {
	classes := map[string]domain.Class{
		"read": domain.ClassRead, "insert": domain.ClassInsert, "change": domain.ClassChange, "schema": domain.ClassSchema,
		"destroy": domain.ClassDestructive, "forbidden": domain.ClassForbidden,
	}
	var out []domain.Statement
	for part := range strings.SplitSeq(text, ";") {
		class, ok := classes[strings.Fields(part)[0]]
		if !ok {
			class = domain.ClassUnknown
		}
		out = append(out, domain.Statement{Text: strings.TrimSpace(part), Class: class})
	}
	return out, nil
}

func (f *fake) Session(context.Context, domain.Connection, bool) (Session, error) { return f, nil }

func (f *fake) Read(_ context.Context, statement string, sink domain.Sink) error {
	f.ran = append(f.ran, "R:"+statement)
	if err := sink.Columns([]domain.Column{{Name: "n"}}); err != nil {
		return err
	}
	for i := range int64(5000) {
		if err := sink.Row([]any{i}); err != nil {
			if errors.Is(err, domain.ErrEnough) {
				return nil
			}
			return err
		}
	}
	return f.fail
}

func (f *fake) Write(_ context.Context, statements []string, _ int) ([]domain.Result, error) {
	f.ran = append(f.ran, "W:"+strings.Join(statements, "|"))
	n := int64(1)
	return []domain.Result{{Affected: &n}}, f.fail
}
func (f *fake) Objects(context.Context) ([]domain.Object, error) { return nil, f.fail }
func (f *fake) Describe(context.Context, string) (domain.Table, error) {
	return domain.Table{}, f.fail
}
func (f *fake) Everything(_ context.Context, name string) (string, error) { return "read " + name, nil }

type diary struct {
	events []core.Event
	broken bool
}

func (d *diary) Record(e core.Event) error {
	if d.broken {
		return errors.New("disk full")
	}
	d.events = append(d.events, e)
	return nil
}

func (d *diary) outcomes() string {
	var out []string
	for _, e := range d.events {
		out = append(out, e.Outcome)
	}
	d.events = nil
	return strings.Join(out, " ")
}

var agent, other, root = core.Caller{UID: 1000, User: "ana"}, core.Caller{UID: 1001, User: "bob"}, core.Caller{User: "root"}

func service(t *testing.T, level domain.Level, env domain.Environment) (*Service, *fake, *diary) {
	t.Helper()
	m := &memory{}
	c, err := catalog.Open(m)
	if err != nil {
		t.Fatal(err)
	}
	conn := domain.Connection{Name: "shop", Kind: "x", Host: "localhost", TLS: domain.TLSOff, Environment: env}
	if err := c.Put(conn, true); err != nil {
		t.Fatal(err)
	}
	if err := c.Allow(domain.Grant{UID: 1000, User: "ana", Connection: "shop", Level: level}); err != nil {
		t.Fatal(err)
	}
	book, err := approval.Open(m, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	db, d := &fake{}, &diary{}
	return &Service{Catalog: c, Book: book, Databases: db, Audit: d, Limits: Usual(), Now: time.Now}, db, d
}

func TestQueryNeverWrites(t *testing.T) {
	s, db, d := service(t, domain.Write, domain.Development)
	for _, text := range []string{"insert x", "change x", "destroy x", "schema x", "strange x", "forbidden x", "read a; change b", "read a; read b"} {
		if _, err := s.Query(context.Background(), agent, "shop", text, 0); err == nil {
			t.Errorf("query took %q", text)
		}
	}
	if len(db.ran) != 0 {
		t.Errorf("it reached the database: %v", db.ran)
	}
	if got := d.outcomes(); strings.ReplaceAll(strings.ReplaceAll(got, "denied", ""), " ", "") != "" {
		t.Errorf("log: %s", got)
	}
	rows, err := s.Query(context.Background(), agent, "shop", "read a", 50000)
	if err != nil || len(rows.Rows) != 1000 || !rows.Truncated {
		t.Errorf("%d rows, truncated %v, %v", len(rows.Rows), rows.Truncated, err)
	}
}

func TestHiddenIsMissing(t *testing.T) {
	s, _, d := service(t, domain.Read, domain.Production)
	_, hidden := s.Query(context.Background(), other, "shop", "read a", 0)
	_, missing := s.Query(context.Background(), other, "nope", "read a", 0)
	if domain.CodeOf(hidden) != domain.NotFound || strings.ReplaceAll(hidden.Error(), "shop", "nope") != missing.Error() {
		t.Errorf("hidden says %q, missing says %q", hidden, missing)
	}
	if got := d.outcomes(); got != "denied denied" {
		t.Errorf("log: %s", got)
	}
}

func TestApproval(t *testing.T) {
	ctx := context.Background()
	s, db, d := service(t, domain.Approval, domain.Production)
	done, err := s.Execute(ctx, agent, "shop", "change x")
	if err != nil || done.Request == nil || len(db.ran) != 0 {
		t.Fatalf("%+v %v %v", done, err, db.ran)
	}
	id := done.Request.ID
	if _, err := s.Request(other, id); domain.CodeOf(err) != domain.NotFound {
		t.Errorf("another user sees the request: %v", err)
	}
	if _, err := s.Approve(ctx, root, id, "change y"); err == nil {
		t.Error("approved a statement that is not the one")
	}
	r, err := s.Approve(ctx, root, id, "change x")
	if err != nil || r.Status != approval.Done || !slices.Equal(db.ran, []string{"W:change x"}) {
		t.Errorf("%+v %v %v", r, err, db.ran)
	}
	if _, err := s.Approve(ctx, root, id, "change x"); err == nil {
		t.Error("it ran twice")
	}
	if got := d.outcomes(); got != "pending denied started done denied" {
		t.Errorf("log: %s", got)
	}
}

func TestApprovalDiesWithThePermission(t *testing.T) {
	ctx := context.Background()
	for name, change := range map[string]func(*Service) error{
		"revoked": func(s *Service) error { return s.Catalog.Revoke(1000, "shop") },
		"lowered": func(s *Service) error {
			return s.Catalog.Allow(domain.Grant{UID: 1000, User: "ana", Connection: "shop", Level: domain.Read})
		},
		"moved": func(s *Service) error {
			c, err := s.Catalog.Connection("shop")
			c.Port = 99
			return errors.Join(err, s.Catalog.Put(c, false))
		},
	} {
		s, db, _ := service(t, domain.Approval, domain.Production)
		done, err := s.Execute(ctx, agent, "shop", "change x")
		if err != nil {
			t.Fatal(err)
		}
		if err := change(s); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Approve(ctx, root, done.Request.ID, "change x"); err == nil || len(db.ran) != 0 {
			t.Errorf("%s: it still ran: %v", name, db.ran)
		}
	}
}

func TestNothingRunsWithoutALog(t *testing.T) {
	s, db, d := service(t, domain.Write, domain.Development)
	d.broken = true
	if _, err := s.Execute(context.Background(), agent, "shop", "change x"); err == nil || len(db.ran) != 0 {
		t.Errorf("it ran without a log: %v", db.ran)
	}
	rows, err := s.Query(context.Background(), agent, "shop", "read x", 0)
	if err == nil {
		t.Errorf("rows were handed over without a log: %v", len(rows.Rows))
	}
}

func TestAtOnce(t *testing.T) {
	s, _, _ := service(t, domain.Read, domain.Production)
	s.Limits.Time = 50 * time.Millisecond
	var leave func()
	for range s.Limits.AtOnce {
		var err error
		if leave, err = s.enter(context.Background(), 1000); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Query(context.Background(), agent, "shop", "read a", 0); domain.CodeOf(err) != domain.Busy {
		t.Errorf("no limit: %v", err)
	}
	time.AfterFunc(10*time.Millisecond, leave)
	if _, err := s.Query(context.Background(), agent, "shop", "read a", 0); err != nil {
		t.Errorf("it did not wait for its turn: %v", err)
	}
	s.Limits.InLine = 0
	if _, err := s.enter(context.Background(), 1000); domain.CodeOf(err) != domain.Busy {
		t.Errorf("the line has no end: %v", err)
	}
}

func TestLimitOfRows(t *testing.T) {
	s, _, _ := service(t, domain.Read, domain.Production)
	if _, err := s.Query(context.Background(), agent, "shop", "read a", -5); domain.CodeOf(err) != domain.Invalid {
		t.Errorf("a negative limit: %v", err)
	}
}
