package app

import (
	"context"
	"time"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
)

// borrowed is a login in use. Its errors come out clean, and a login whose
// server is gone is dropped, so that the next call logs in again.
type borrowed struct {
	l    *login
	drop func()
}

func (b *borrowed) use(do func(engine.Session) error) error {
	b.l.mu.Lock()
	if b.l.closed && b.l.inUse == 0 {
		b.l.mu.Unlock()
		return domain.Errorf(domain.Unreachable, "the connection was just closed: try again")
	}
	b.l.inUse++
	b.l.mu.Unlock()
	err := do(b.l.session)
	b.l.mu.Lock()
	b.l.inUse--
	b.l.last = time.Now()
	last := b.l.closed && b.l.inUse == 0
	b.l.mu.Unlock()
	if last {
		b.l.close()
	}
	err = b.l.clean(err)
	if domain.CodeOf(err) == domain.Unreachable && err != nil {
		b.drop()
	}
	return err
}

func (b *borrowed) Read(ctx context.Context, statement string, sink domain.Sink) error {
	return b.use(func(s engine.Session) error { return s.Read(ctx, statement, sink) })
}

func (b *borrowed) Write(ctx context.Context, statements []string, limit int) (out []domain.Result, err error) {
	err = b.use(func(s engine.Session) error { out, err = s.Write(ctx, statements, limit); return err })
	return out, err
}

func (b *borrowed) Objects(ctx context.Context) (out []domain.Object, err error) {
	err = b.use(func(s engine.Session) error { out, err = s.Objects(ctx); return err })
	return out, err
}

func (b *borrowed) Describe(ctx context.Context, name string) (out domain.Table, err error) {
	err = b.use(func(s engine.Session) error { out, err = s.Describe(ctx, name); return err })
	return out, err
}

func (b *borrowed) Everything(ctx context.Context, name string) (out string, err error) {
	err = b.use(func(s engine.Session) error { out, err = s.Everything(ctx, name); return err })
	return out, err
}
