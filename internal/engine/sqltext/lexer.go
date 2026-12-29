// Package sqltext reads just enough SQL to split it into statements and to
// tell what each one does. It follows the quoting rules of each dialect,
// because text one server skips as a comment another one runs.
package sqltext

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Dialect is how a server reads quotes and comments, and what it adds to
// the common rules.
type Dialect struct {
	// Backslash: '\'' is one string (MySQL).
	Backslash bool
	// Hash: # starts a comment (MySQL).
	Hash bool
	// DashNeedsSpace: "--x" is not a comment (MySQL).
	DashNeedsSpace bool
	// Nested: comments nest (Postgres, SQL Server).
	Nested bool
	// Dollar: $tag$ quotes, E'' strings take a backslash (Postgres).
	Dollar bool
	// Brackets: [name] quotes (SQL Server, SQLite).
	Brackets bool
	// QQuote: q'[...]' quotes (Oracle).
	QQuote bool
	// Batch: statements need no ';' between them (SQL Server).
	Batch bool
	// Blocks: BEGIN opens a block of code, not a transaction (Oracle).
	Blocks bool
	// Risky words turn a read into an unknown (functions that reach files,
	// other servers or sessions). In capitals; a final '*' takes any ending.
	Risky []string
	// ReadPragmas are the PRAGMAs that only read (SQLite).
	ReadPragmas []string
}

type kind int

const (
	word kind = iota
	quoted
	punct
)

type token struct {
	kind       kind
	text       string // words in capitals, punctuation; empty when quoted
	start, end int
}

type lexer struct {
	d   Dialect
	src string
	pos int
	out []token
	// broken: a quote or comment never ends, or hides code.
	broken string
}

func lex(d Dialect, src string) *lexer {
	l := &lexer{d: d, src: src}
	for l.pos < len(l.src) {
		l.step()
	}
	return l
}

func (l *lexer) has(prefix string) bool { return strings.HasPrefix(l.src[l.pos:], prefix) }

func (l *lexer) at(i int) byte {
	if i < len(l.src) {
		return l.src[i]
	}
	return 0
}

func (l *lexer) step() {
	c := l.src[l.pos]
	switch {
	case l.lineComment():
		l.until("\n", false)
	case l.has("/*"):
		l.block()
	case c == '\'':
		l.quote('\'', l.d.Backslash || l.escapeString())
	case c == '"' || c == '`':
		l.quote(c, l.d.Backslash && c == '"')
	case c == '[' && l.d.Brackets:
		l.quote(']', false)
	case c == '$' && l.d.Dollar && l.dollar():
	case isWord(l.src[l.pos:]):
		l.word()
	case c <= ' ':
		l.pos++
	default:
		l.emit(punct, l.pos, l.pos+1)
	}
}

func (l *lexer) emit(k kind, start, end int) {
	t := token{kind: k, start: start, end: end}
	if k != quoted {
		t.text = strings.ToUpper(l.src[start:end])
	}
	l.out = append(l.out, t)
	l.pos = end
}

func (l *lexer) lineComment() bool {
	if l.d.Hash && l.has("#") {
		return true
	}
	return l.has("--") && (!l.d.DashNeedsSpace || l.pos+2 >= len(l.src) || l.src[l.pos+2] <= ' ')
}

// until moves past the next end; a missing one breaks the text if must.
func (l *lexer) until(end string, must bool) {
	i := strings.Index(l.src[l.pos:], end)
	if i < 0 {
		l.pos = len(l.src)
		if must {
			l.broken = "unterminated quote"
		}
		return
	}
	l.pos += i + len(end)
}

func (l *lexer) block() {
	if l.has("/*!") || l.has("/*M!") {
		l.broken = "a comment that the server may run"
	}
	depth := 0
	for l.pos < len(l.src) {
		switch {
		case l.has("/*") && (depth == 0 || l.d.Nested):
			depth++
			l.pos += 2
		case l.has("*/"):
			depth--
			l.pos += 2
			if depth == 0 {
				return
			}
		default:
			l.pos++
		}
	}
	l.broken = "unterminated comment"
}

// escapeString: the quote at pos follows the E of an E” string.
func (l *lexer) escapeString() bool {
	if !l.d.Dollar || len(l.out) == 0 {
		return false
	}
	last := l.out[len(l.out)-1]
	return last.kind == word && last.text == "E" && last.end == l.pos
}

func (l *lexer) quote(closing byte, backslash bool) {
	start := l.pos
	for i := l.pos + 1; i < len(l.src); i++ {
		switch {
		case backslash && l.src[i] == '\\':
			i++
		case l.src[i] == closing && l.at(i+1) == closing:
			i++
		case l.src[i] == closing:
			l.emit(quoted, start, i+1)
			return
		}
	}
	l.broken = "unterminated quote"
	l.emit(quoted, start, len(l.src))
}

func (l *lexer) dollar() bool {
	i := l.pos + 1
	for i < len(l.src) && (l.src[i] == '_' || l.src[i] >= 0x80 || isAlnum(l.src[i])) {
		if i == l.pos+1 && l.src[i] >= '0' && l.src[i] <= '9' {
			return false
		}
		i++
	}
	if l.at(i) != '$' {
		return false
	}
	start, tag := l.pos, l.src[l.pos:i+1]
	l.pos = i + 1
	l.until(tag, true)
	l.emit(quoted, start, l.pos)
	return true
}

func (l *lexer) word() {
	end := l.pos
	for end < len(l.src) {
		r, size := utf8.DecodeRuneInString(l.src[end:])
		inWord := unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$' || r == '#' && l.d.Batch
		if !inWord {
			break
		}
		end += size
	}
	start := l.pos
	l.emit(word, start, end)
	if l.d.QQuote && l.at(end) == '\'' {
		if w := l.out[len(l.out)-1].text; w == "Q" || w == "NQ" {
			l.qquote(start, end)
		}
	}
}

// qquote reads Oracle's q'[ ... ]'.
func (l *lexer) qquote(start, quote int) {
	pairs := map[byte]string{'[': "]'", '(': ")'", '{': "}'", '<': ">'"}
	open := l.at(quote + 1)
	end, ok := pairs[open]
	if !ok {
		end = string(open) + "'"
	}
	l.out = l.out[:len(l.out)-1]
	l.pos = min(quote+2, len(l.src))
	l.until(end, true)
	l.emit(quoted, start, l.pos)
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isWord(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}
