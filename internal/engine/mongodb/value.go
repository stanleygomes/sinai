package mongodb

import (
	"encoding/hex"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/stanleygomes/sinai/internal/domain"
)

// reader reads values as people type them in the Mongo shell: keys without
// quotes, single quotes, trailing commas, ObjectId("...") and the like.
type reader struct {
	src string
	pos int
}

func bad(format string, args ...any) error { return domain.Errorf(domain.Invalid, format, args...) }

func (r *reader) space() {
	for r.pos < len(r.src) {
		rest := r.src[r.pos:]
		switch {
		case rest[0] <= ' ':
			r.pos++
		case strings.HasPrefix(rest, "//"):
			r.skip(rest, "\n")
		case strings.HasPrefix(rest, "/*"):
			r.skip(rest, "*/")
		default:
			return
		}
	}
}

func (r *reader) skip(rest, end string) {
	if i := strings.Index(rest, end); i >= 0 {
		r.pos += i + len(end)
		return
	}
	r.pos = len(r.src)
}

func (r *reader) peek() byte {
	r.space()
	if r.pos < len(r.src) {
		return r.src[r.pos]
	}
	return 0
}

func (r *reader) take(c byte) bool {
	if r.peek() == c {
		r.pos++
		return true
	}
	return false
}

func (r *reader) word() string {
	r.space()
	start := r.pos
	for r.pos < len(r.src) {
		c := r.src[r.pos]
		inWord := c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
		if !inWord {
			break
		}
		r.pos++
	}
	return r.src[start:r.pos]
}

const maxDepth = 100

func (r *reader) value(depth int) (any, error) {
	if depth > maxDepth {
		return nil, bad("the document is nested too deep")
	}
	switch c := r.peek(); {
	case c == '{':
		return r.object(depth)
	case c == '[':
		return r.array(depth)
	case c == '"' || c == '\'':
		return r.text()
	case c == '/':
		return r.regex()
	case c == '-' || c == '+' || c == '.' || c >= '0' && c <= '9':
		return r.number()
	}
	return r.named(depth)
}

func (r *reader) object(depth int) (any, error) {
	r.pos++
	out := bson.D{}
	for !r.take('}') {
		var key string
		var err error
		if c := r.peek(); c == '"' || c == '\'' {
			key, err = r.text()
		} else {
			key = r.word()
		}
		if err != nil {
			return nil, err
		}
		if key == "" || !r.take(':') {
			return nil, bad("expected a field name and ':' in the document")
		}
		v, err := r.value(depth + 1)
		if err != nil {
			return nil, err
		}
		out = append(out, bson.E{Key: key, Value: v})
		if !r.take(',') && r.peek() != '}' {
			return nil, bad("expected ',' or '}' after field %q", key)
		}
	}
	return extended(out)
}

// extended turns {"$oid": "..."} and its family into their value.
func extended(d bson.D) (any, error) {
	if len(d) != 1 {
		return d, nil
	}
	s, isText := d[0].Value.(string)
	if !isText {
		return d, nil
	}
	helper := map[string]string{
		"$oid": "ObjectId", "$date": "ISODate", "$numberLong": "NumberLong",
		"$numberInt": "NumberInt", "$numberDecimal": "NumberDecimal", "$uuid": "UUID",
	}[d[0].Key]
	if helper == "" {
		return d, nil
	}
	return build(helper, s)
}

func (r *reader) array(depth int) (any, error) {
	r.pos++
	out := bson.A{}
	for !r.take(']') {
		v, err := r.value(depth + 1)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		if !r.take(',') && r.peek() != ']' {
			return nil, bad("expected ',' or ']' in the list")
		}
	}
	return out, nil
}

func (r *reader) text() (string, error) {
	quote := r.src[r.pos]
	r.pos++
	var b strings.Builder
	for r.pos < len(r.src) {
		c := r.src[r.pos]
		r.pos++
		switch c {
		case quote:
			return b.String(), nil
		case '\\':
			if err := r.escape(&b); err != nil {
				return "", err
			}
		default:
			b.WriteByte(c)
		}
	}
	return "", bad("a quote never ends")
}

func (r *reader) escape(b *strings.Builder) error {
	if r.pos >= len(r.src) {
		return bad("a quote never ends")
	}
	c := r.src[r.pos]
	r.pos++
	if plain, ok := map[byte]byte{'n': '\n', 't': '\t', 'r': '\r', 'b': '\b', 'f': '\f', '0': 0}[c]; ok {
		b.WriteByte(plain)
		return nil
	}
	size := map[byte]int{'u': 4, 'x': 2}[c]
	if size == 0 {
		b.WriteByte(c)
		return nil
	}
	if r.pos+size > len(r.src) {
		return bad("invalid escape in a text")
	}
	n, err := strconv.ParseUint(r.src[r.pos:r.pos+size], 16, 16)
	if err != nil {
		return bad("invalid escape in a text")
	}
	r.pos += size
	b.WriteRune(rune(uint16(n)))
	return nil
}

func (r *reader) regex() (any, error) {
	r.pos++
	start := r.pos
	for r.pos < len(r.src) && r.src[r.pos] != '/' {
		if r.src[r.pos] == '\\' {
			r.pos++
		}
		r.pos++
	}
	if r.pos >= len(r.src) {
		return nil, bad("a regular expression never ends")
	}
	pattern := r.src[start:r.pos]
	r.pos++
	return bson.Regex{Pattern: pattern, Options: r.word()}, nil
}

func (r *reader) number() (any, error) {
	start := r.pos
	for r.pos < len(r.src) && strings.IndexByte("+-.0123456789eExXabcdefABCDEF", r.src[r.pos]) >= 0 {
		r.pos++
	}
	text := r.src[start:r.pos]
	if n, err := strconv.ParseInt(text, 0, 64); err == nil {
		if n >= math.MinInt32 && n <= math.MaxInt32 {
			return int32(n), nil
		}
		return n, nil
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, bad("invalid number %q", text)
	}
	return f, nil
}

// named reads true, null, ObjectId("...") and the other shell helpers.
func (r *reader) named(depth int) (any, error) {
	name := r.word()
	if name == "new" {
		name = r.word()
	}
	switch name {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null", "undefined":
		return nil, nil
	case "":
		return nil, bad("expected a value, found %q", next(r.src[r.pos:]))
	}
	if !r.take('(') {
		return nil, bad("unknown word %q: texts go between quotes", name)
	}
	var arg any
	var err error
	if r.peek() != ')' {
		if arg, err = r.value(depth + 1); err != nil {
			return nil, err
		}
	}
	if !r.take(')') {
		return nil, bad("expected ')' after %s(", name)
	}
	return build(name, arg)
}

func next(s string) string {
	_, size := utf8.DecodeRuneInString(s)
	return s[:size]
}

func build(helper string, arg any) (any, error) {
	text, isText := arg.(string)
	if !isText {
		switch n := arg.(type) {
		case int32:
			text = strconv.FormatInt(int64(n), 10)
		case int64:
			text = strconv.FormatInt(n, 10)
		}
	}
	var out any
	var err error
	switch helper {
	case "ObjectId":
		if arg == nil {
			return bson.NewObjectID(), nil
		}
		out, err = bson.ObjectIDFromHex(text)
	case "ISODate", "Date":
		if arg == nil {
			return time.Now().UTC(), nil
		}
		out, err = date(text)
	case "NumberLong", "Long":
		out, err = strconv.ParseInt(text, 10, 64)
	case "NumberInt", "Int32":
		var n int64
		n, err = strconv.ParseInt(text, 10, 32)
		out = int32(n)
	case "NumberDecimal", "Decimal128":
		out, err = bson.ParseDecimal128(text)
	case "UUID":
		var raw []byte
		raw, err = hex.DecodeString(strings.ReplaceAll(text, "-", ""))
		out = bson.Binary{Subtype: bson.TypeBinaryUUID, Data: raw}
	default:
		return nil, bad("unknown function %s()", helper)
	}
	if err != nil {
		return nil, bad("invalid value %q for %s", text, helper)
	}
	return out, nil
}

func date(text string) (time.Time, error) {
	if ms, err := strconv.ParseInt(text, 10, 64); err == nil {
		return time.UnixMilli(ms).UTC(), nil
	}
	var last error
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", time.DateOnly} {
		t, err := time.Parse(layout, text)
		if err == nil {
			return t, nil
		}
		last = err
	}
	return time.Time{}, last
}
