// Package redis speaks to Redis, in the language of redis-cli. The server
// has no read-only mode: a read is one of a list of commands. An ACL user
// limited to +@read is the real guarantee.
package redis

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	driver "github.com/redis/go-redis/v9"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
)

// Engine is Redis.
type Engine struct{}

// Spec presents the engine.
func (Engine) Spec() engine.Spec {
	return engine.Spec{
		Kind: "redis", Label: "Redis", Port: 6379, Guarded: true, PlainLogin: true,
		Schemes: []string{"redis", "rediss"}, Example: "HGETALL customer:1",
	}
}

// Classify splits and classifies.
func (Engine) Classify(text string) []domain.Statement { return classify(text) }

type silent struct{}

func (silent) Printf(context.Context, string, ...any) {}

// Open logs in. The database of the connection is its number.
func (Engine) Open(ctx context.Context, t engine.Target) (engine.Session, error) {
	driver.SetLogger(silent{})
	number := 0
	if t.Connection.Database != "" {
		n, err := strconv.Atoi(t.Connection.Database)
		if err != nil || n < 0 {
			return nil, bad("the database of a Redis connection is a number")
		}
		number = n
	}
	client := driver.NewClient(&driver.Options{
		Addr:     net.JoinHostPort(t.Connection.Host, strconv.Itoa(t.Connection.Port)),
		Username: t.User, Password: t.Password.Reveal(), DB: number,
		Dialer: t.Dial, TLSConfig: t.TLS, Protocol: 2, DisableIdentity: true, PoolSize: 4, MaxRetries: -1,
		ContextTimeoutEnabled: true,
	})
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, failure(err)
	}
	return &session{client: client}, nil
}

func failure(err error) error {
	var server driver.Error
	if err == nil || errors.Is(err, driver.Nil) || !errors.As(err, &server) {
		return engine.Failure(err)
	}
	if text := server.Error(); strings.HasPrefix(text, "WRONGPASS") || strings.HasPrefix(text, "NOAUTH") || strings.Contains(text, "invalid password") {
		return domain.Errorf(domain.Unreachable, "the server refused the login")
	}
	return domain.Errorf(domain.Database, "%s", server.Error())
}

type session struct{ client *driver.Client }

func (s *session) Close() error { return s.client.Close() }

func arguments(line string) ([]any, error) {
	args, err := split(line)
	if err != nil {
		return nil, err
	}
	out := make([]any, len(args))
	for i, a := range args {
		out[i] = a
	}
	return out, nil
}

func (s *session) Read(ctx context.Context, statement string, sink domain.Sink) error {
	if err := engine.OnlyReads(classify(statement)); err != nil {
		return err
	}
	args, err := arguments(statement)
	if err != nil {
		return err
	}
	reply, err := s.client.Do(ctx, args...).Result()
	if err != nil && !errors.Is(err, driver.Nil) {
		return failure(err)
	}
	err = pour(fmt.Sprint(args[0]), reply, sink)
	if errors.Is(err, domain.ErrEnough) {
		return nil
	}
	return err
}

// pour: HGETALL gives field and value; any other list, one item per row.
func pour(command string, reply any, sink domain.Sink) error {
	list, isList := reply.([]any)
	if !isList {
		if err := sink.Columns([]domain.Column{{Name: "value"}}); err != nil {
			return err
		}
		return sink.Row([]any{plain(reply)})
	}
	if strings.EqualFold(command, "HGETALL") {
		if err := sink.Columns([]domain.Column{{Name: "field"}, {Name: "value"}}); err != nil {
			return err
		}
		for i := 0; i+1 < len(list); i += 2 {
			if err := sink.Row([]any{plain(list[i]), plain(list[i+1])}); err != nil {
				return err
			}
		}
		return nil
	}
	if err := sink.Columns([]domain.Column{{Name: "value"}}); err != nil {
		return err
	}
	for _, item := range list {
		if err := sink.Row([]any{plain(item)}); err != nil {
			return err
		}
	}
	return nil
}

func plain(v any) any {
	switch v := v.(type) {
	case nil, int64, bool, float64:
		return v
	case string:
		if utf8.ValidString(v) {
			return v
		}
		return fmt.Sprintf("0x%x", v)
	case []any:
		items := make([]any, len(v))
		for i, item := range v {
			items[i] = plain(item)
		}
		out, err := json.Marshal(items)
		if err == nil {
			return json.RawMessage(out)
		}
	}
	return fmt.Sprint(v)
}

// Write runs one command, or several inside MULTI. A malformed one stops
// all, but Redis does not undo: when one fails while it runs, the others stay.
func (s *session) Write(ctx context.Context, statements []string, limit int) ([]domain.Result, error) {
	pipe := s.client.TxPipeline()
	var done []*driver.Cmd
	var names []string
	for _, line := range statements {
		args, err := arguments(line)
		if err != nil {
			return nil, err
		}
		names = append(names, fmt.Sprint(args[0]))
		done = append(done, pipe.Do(ctx, args...))
	}
	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, driver.Nil) {
		return nil, engine.Unconfirmed(partial(failure(err), done))
	}
	out := make([]domain.Result, len(done))
	for i, cmd := range done {
		if n, ok := cmd.Val().(int64); ok {
			out[i].Affected = &n
			continue
		}
		keep := &engine.Keeper{Limit: limit}
		_ = pour(names[i], cmd.Val(), keep)
		out[i].Rows = &keep.Rows
	}
	return out, nil
}

// partial tells which commands stayed. One that was only queued has neither
// a value nor an error.
func partial(err error, done []*driver.Cmd) error {
	saved, failed := 0, 0
	for i, cmd := range done {
		switch {
		case errors.Is(cmd.Err(), driver.Nil), cmd.Err() == nil && cmd.Val() != nil:
			saved++
		case cmd.Err() != nil && failed == 0:
			failed = i + 1
		}
	}
	if saved == 0 || domain.CodeOf(err) != domain.Database {
		return err
	}
	return domain.Errorf(domain.Database, "command %d failed: %s. Redis does not undo: the other %d were saved", failed, err.Error(), saved)
}

const listed = 1000

// Objects lists up to 1000 keys.
func (s *session) Objects(ctx context.Context) ([]domain.Object, error) {
	var keys []string
	for cursor := uint64(0); ; {
		page, next, err := s.client.Scan(ctx, cursor, "*", 500).Result()
		if err != nil {
			return nil, failure(err)
		}
		keys = append(keys, page...)
		if cursor = next; cursor == 0 || len(keys) >= listed {
			break
		}
	}
	sort.Strings(keys)
	keys = keys[:min(len(keys), listed)]
	pipe := s.client.Pipeline()
	types := make([]*driver.StatusCmd, len(keys))
	for i, k := range keys {
		types[i] = pipe.Type(ctx, k)
	}
	if _, err := pipe.Exec(ctx); err != nil && len(keys) > 0 {
		return nil, failure(err)
	}
	out := make([]domain.Object, len(keys))
	for i, k := range keys {
		out[i] = domain.Object{Name: k, Type: types[i].Val()}
	}
	return out, nil
}

// Describe tells the type and the time to live of a key.
func (s *session) Describe(ctx context.Context, name string) (domain.Table, error) {
	kind, err := s.client.Type(ctx, name).Result()
	if err != nil {
		return domain.Table{}, failure(err)
	}
	if kind == "none" {
		return domain.Table{}, domain.Errorf(domain.NotFound, "no key called %s", name)
	}
	t := domain.Table{Object: domain.Object{Name: name, Type: kind}, Columns: []domain.Column{{Name: "value", Type: kind}}, Note: "it never expires"}
	if kind == "hash" {
		t.Columns = []domain.Column{{Name: "field", Type: "string"}, {Name: "value", Type: "string"}}
	}
	if ttl, err := s.client.TTL(ctx, name).Result(); err == nil && ttl > 0 {
		t.Note = "it expires in " + ttl.String()
	}
	return t, nil
}

// Everything picks the command that reads a whole key of that type.
func (s *session) Everything(ctx context.Context, name string) (string, error) {
	t, err := s.Describe(ctx, name)
	if err != nil {
		return "", err
	}
	form := map[string]string{
		"string": "GET %s", "hash": "HGETALL %s", "list": "LRANGE %s 0 -1", "set": "SMEMBERS %s",
		"zset": "ZRANGE %s 0 -1 WITHSCORES", "stream": "XRANGE %s - +",
	}[t.Type]
	if form == "" {
		return "", bad("a key of type %s cannot be exported", t.Type)
	}
	return fmt.Sprintf(form, quote(name)), nil
}

// CanWrite sends two writes that change nothing, since no key has that name.
// Only a server that refuses the commands themselves keeps this login out.
func (s *session) CanWrite(ctx context.Context) (bool, error) {
	key := "sinai:probe:" + rand.Text()
	for _, probe := range [][]any{{"DEL", key}, {"SET", key, "1", "XX"}} {
		err := s.client.Do(ctx, probe...).Err()
		if err == nil || errors.Is(err, driver.Nil) || !strings.Contains(err.Error(), "permissions to run") {
			return true, nil
		}
	}
	return false, nil
}
