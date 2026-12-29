package mongodb

import (
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/stanleygomes/sinai/internal/domain"
)

// call is one method with its arguments.
type call struct {
	method string
	args   []any
}

// command is a statement: db.<collection>.<method>(...).<modifier>(...), or
// db.<method>(...) without a collection.
type command struct {
	text       string
	collection string
	call
	modifiers []call
}

// parse reads every statement of a text; ';' separates them.
func parse(src string) ([]command, error) {
	r := &reader{src: src}
	var out []command
	for {
		for r.take(';') {
		}
		if r.peek() == 0 {
			return out, nil
		}
		start := r.pos
		c, err := r.command()
		if err != nil {
			return nil, err
		}
		c.text = src[start:r.pos]
		out = append(out, c)
		if r.peek() != 0 && r.peek() != ';' {
			return nil, bad("expected ';' between statements")
		}
	}
}

func (r *reader) command() (command, error) {
	switch first := r.word(); first {
	case "show":
		if what := r.word(); what == "collections" || what == "tables" {
			return command{call: call{method: "getCollectionNames"}}, nil
		}
		return command{}, bad("use show collections")
	case "db":
	default:
		return command{}, bad("a statement starts with db. or show, as in db.customers.find({})")
	}
	path, last, err := r.path()
	if err != nil {
		return command{}, err
	}
	c := command{collection: path, call: last}
	for r.take('.') {
		next, err := r.method(r.word())
		if err != nil {
			return command{}, err
		}
		c.modifiers = append(c.modifiers, next)
	}
	return c, nil
}

// path reads the collection, which may have dots, up to the first call.
func (r *reader) path() (string, call, error) {
	var parts []string
	for {
		if r.take('[') {
			name, err := r.value(0)
			text, ok := name.(string)
			if err != nil || !ok || !r.take(']') {
				return "", call{}, bad(`expected db["collection"]`)
			}
			parts = append(parts, text)
			continue
		}
		if !r.take('.') {
			return "", call{}, bad("expected a method, as in db.customers.find({})")
		}
		name := r.word()
		if r.peek() != '(' {
			if name == "" {
				return "", call{}, bad("expected a collection or a method after '.'")
			}
			parts = append(parts, name)
			continue
		}
		c, err := r.method(name)
		if err != nil {
			return "", call{}, err
		}
		if name == "getCollection" && len(parts) == 0 && len(c.args) == 1 {
			if text, ok := c.args[0].(string); ok {
				parts = append(parts, text)
				continue
			}
		}
		return strings.Join(parts, "."), c, nil
	}
}

func (r *reader) method(name string) (call, error) {
	if name == "" || !r.take('(') {
		return call{}, bad("expected a method call")
	}
	c := call{method: name}
	for !r.take(')') {
		v, err := r.value(0)
		if err != nil {
			return call{}, err
		}
		c.args = append(c.args, v)
		if !r.take(',') && r.peek() != ')' {
			return call{}, bad("expected ',' or ')' in %s(", name)
		}
	}
	return c, nil
}

var reads = map[string]bool{
	"find": true, "findOne": true, "aggregate": true, "countDocuments": true, "count": true,
	"estimatedDocumentCount": true, "distinct": true, "getIndexes": true,
}

// dangerous operators, wherever they appear: some write, the others run code.
var dangerous = map[string]string{
	"$out": "$out writes a collection", "$merge": "$merge writes a collection",
	"$where": "$where runs code", "$function": "$function runs code", "$accumulator": "$accumulator runs code",
}

func operator(v any) string {
	switch v := v.(type) {
	case bson.D:
		for _, e := range v {
			if why := dangerous[e.Key]; why != "" {
				return why
			}
			if why := operator(e.Value); why != "" {
				return why
			}
		}
	case bson.A:
		for _, item := range v {
			if why := operator(item); why != "" {
				return why
			}
		}
	}
	return ""
}

func (c command) classify() (domain.Class, string) {
	for _, one := range append([]call{c.call}, c.modifiers...) {
		for _, arg := range one.args {
			if why := operator(arg); why != "" {
				return domain.ClassUnknown, why
			}
		}
	}
	if c.collection == "" {
		switch c.method {
		case "getCollectionNames", "stats", "version":
			return domain.ClassRead, ""
		case "createCollection":
			return domain.ClassSchema, ""
		case "dropDatabase":
			return domain.ClassDestructive, ""
		}
		return domain.ClassUnknown, "not a method Sinai knows"
	}
	switch c.method {
	case "insertOne", "insertMany":
		return domain.ClassInsert, ""
	case "updateOne", "replaceOne", "deleteOne":
		return domain.ClassChange, ""
	case "updateMany", "deleteMany":
		if filter, ok := c.arg(0).(bson.D); ok && len(filter) > 0 {
			return domain.ClassChange, ""
		}
		return domain.ClassDestructive, "an empty filter takes every document"
	case "createIndex":
		return domain.ClassSchema, ""
	case "drop", "dropIndex", "renameCollection":
		return domain.ClassDestructive, ""
	}
	if reads[c.method] {
		return domain.ClassRead, ""
	}
	return domain.ClassUnknown, "not a method Sinai knows"
}

func (c call) arg(i int) any {
	if i < len(c.args) {
		return c.args[i]
	}
	return nil
}

// filter is argument i as a document; a missing one is empty.
func (c call) filter(i int) (any, error) {
	switch v := c.arg(i).(type) {
	case nil:
		return bson.D{}, nil
	case bson.D:
		return v, nil
	}
	return nil, bad("%s: argument %d must be a document", c.method, i+1)
}

func classify(src string) []domain.Statement {
	commands, err := parse(src)
	if err != nil {
		return []domain.Statement{{Text: strings.TrimSpace(src), Class: domain.ClassForbidden, Reason: err.Error()}}
	}
	out := make([]domain.Statement, len(commands))
	for i, c := range commands {
		class, reason := c.classify()
		out[i] = domain.Statement{Text: c.text, Class: class, Reason: reason}
	}
	return out
}
