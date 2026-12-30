package sqltext

import (
	"slices"
	"strings"

	"github.com/stanleygomes/sinai/internal/domain"
)

// Classify splits src into statements and tells what each one does. What it
// does not recognize is unknown; what would touch the session or the
// transaction is forbidden.
func (d Dialect) Classify(src string) []domain.Statement {
	l := lex(d, src)
	if l.broken != "" {
		return []domain.Statement{{Text: strings.TrimSpace(src), Class: domain.ClassForbidden, Reason: l.broken}}
	}
	var out []domain.Statement
	for _, toks := range d.split(l.out) {
		class, reason := d.classify(toks)
		text := src[toks[0].start:toks[len(toks)-1].end]
		out = append(out, domain.Statement{Text: text, Class: class, Reason: reason})
	}
	return out
}

// together are the verbs that never commit what is open.
var together = []string{
	"INSERT", "UPDATE", "DELETE", "MERGE", "REPLACE", "SELECT", "WITH", "VALUES", "TABLE", "SHOW", "DESCRIBE", "DESC", "EXPLAIN",
}

// Commits tells whether a statement may commit the open transaction, on a
// server where a change of structure does. In doubt, it may.
func (d Dialect) Commits(statement string) bool {
	for _, toks := range d.split(lex(d, statement).out) {
		for at(toks, 0) == "(" {
			toks = toks[1:]
		}
		class, _ := d.classify(toks)
		if class >= domain.ClassUnknown || !slices.Contains(together, at(toks, 0)) {
			return true
		}
	}
	return false
}

// split cuts on ';'. A statement that carries a body of code (a procedure, a
// block) has ';' inside, so it takes all the rest.
func (d Dialect) split(toks []token) [][]token {
	var out [][]token
	start := 0
	for i := 0; i <= len(toks); i++ {
		end := i == len(toks)
		if !end && toks[i].text != ";" {
			continue
		}
		if i > start {
			if d.body(toks[start:]) {
				return append(out, toks[start:])
			}
			out = append(out, toks[start:i])
		}
		start = i + 1
	}
	return out
}

func (d Dialect) body(toks []token) bool {
	switch first := at(toks, 0); first {
	case "BEGIN", "DECLARE":
		return d.Blocks || first == "DECLARE"
	case "CREATE", "ALTER":
		for i := 1; i < min(len(toks), 12); i++ {
			switch at(toks, i) {
			case "PROCEDURE", "PROC", "FUNCTION", "TRIGGER", "EVENT", "PACKAGE", "TYPE":
				return true
			case "TABLE", "VIEW", "INDEX", "(", ";":
				return false
			}
		}
	}
	return false
}

func at(toks []token, i int) string {
	if i < len(toks) {
		return toks[i].text
	}
	return ""
}

func has(toks []token, words ...string) bool {
	return slices.ContainsFunc(toks, func(t token) bool {
		return t.kind == word && slices.Contains(words, t.text)
	})
}

// starters begin a statement on their own. Found inside another one, on a
// server that needs no ';' between them, they are a second statement.
var starters = []string{
	"INSERT", "UPDATE", "DELETE", "MERGE", "DROP", "TRUNCATE", "ALTER", "CREATE", "EXEC", "EXECUTE",
	"GRANT", "REVOKE", "DENY", "BACKUP", "RESTORE", "SHUTDOWN", "KILL", "DBCC", "BULK", "RECONFIGURE",
	"DECLARE", "WAITFOR", "OPEN", "SEND", "RECEIVE", "WRITETEXT", "UPDATETEXT", "ENABLE", "DISABLE",
	"IF", "WHILE", "PRINT", "RAISERROR", "THROW", "GOTO", "RETURN",
}

var sessionWords = []string{"BEGIN", "COMMIT", "ROLLBACK", "SAVE", "USE", "REVERT", "SETUSER"}

func (d Dialect) classify(toks []token) (domain.Class, string) {
	class, reason := d.verb(toks)
	if d.Batch && class < domain.ClassUnknown {
		if has(toks[1:], sessionWords...) {
			return domain.ClassForbidden, "it carries a transaction or session command"
		}
		if extra(toks) {
			return domain.ClassUnknown, "it may carry a second statement"
		}
	}
	if class < domain.ClassUnknown {
		if risky := d.risky(toks); risky != "" {
			return domain.ClassUnknown, risky + " can do more than read"
		}
	}
	return class, reason
}

// extra finds a second statement glued to the first.
func extra(toks []token) bool {
	inserting := at(toks, 0) == "INSERT"
	for i, t := range toks[1:] {
		if t.kind != word {
			continue
		}
		if t.text == "SET" && !has(toks[:i+1], "UPDATE") {
			return true
		}
		if inserting && (t.text == "EXEC" || t.text == "EXECUTE") {
			return true
		}
		if slices.Contains(starters, t.text) {
			return true
		}
	}
	return false
}

func (d Dialect) risky(toks []token) string {
	for _, t := range toks {
		if t.kind != word {
			continue
		}
		for _, r := range d.Risky {
			prefix, open := strings.CutSuffix(r, "*")
			if t.text == r || open && strings.HasPrefix(t.text, prefix) {
				return t.text
			}
		}
	}
	return ""
}

func (d Dialect) verb(toks []token) (domain.Class, string) {
	for at(toks, 0) == "(" {
		toks = toks[1:]
	}
	switch at(toks, 0) {
	case "SELECT", "VALUES", "TABLE":
		return selects(toks)
	case "WITH":
		return with(toks)
	case "SHOW", "DESCRIBE", "DESC":
		return domain.ClassRead, ""
	case "EXPLAIN":
		return d.explain(toks)
	case "PRAGMA":
		return d.pragma(toks)
	case "INSERT":
		if has(toks[1:], "UPDATE", "DELETE", "MERGE", "REPLACE", "OVERWRITE") {
			return domain.ClassChange, ""
		}
		return domain.ClassInsert, ""
	case "UPDATE", "DELETE":
		if has(toks, "WHERE") {
			return domain.ClassChange, ""
		}
		return domain.ClassDestructive, "no WHERE: it takes every row"
	case "MERGE", "REPLACE":
		return domain.ClassChange, ""
	case "DROP", "TRUNCATE":
		return domain.ClassDestructive, ""
	case "CREATE", "ALTER", "COMMENT", "RENAME":
		return schema(toks)
	case "SET", "RESET", "USE", "COMMIT", "ROLLBACK", "SAVEPOINT", "RELEASE", "END", "ABORT", "START",
		"SAVE", "REVERT", "SETUSER", "ATTACH", "DETACH", "DISCARD", "PREPARE", "DEALLOCATE", "LOCK", "UNLOCK":
		return domain.ClassForbidden, "Sinai takes care of the transaction and the session"
	case "BEGIN":
		if d.Blocks {
			return domain.ClassUnknown, "a block of code"
		}
		return domain.ClassForbidden, "Sinai takes care of the transaction and the session"
	}
	return domain.ClassUnknown, "not a statement Sinai knows"
}

// schema separates changes of structure from changes of who can do what.
func schema(toks []token) (domain.Class, string) {
	for i := 1; i < min(len(toks), 12); i++ {
		switch at(toks, i) {
		case "TABLE", "VIEW", "INDEX", "SCHEMA", "SEQUENCE", "COLUMN", "MATERIALIZED", "TYPE", "DOMAIN":
			if at(toks, 0) == "ALTER" && has(toks, "DROP") {
				return domain.ClassDestructive, "it drops part of the structure"
			}
			return domain.ClassSchema, ""
		case "USER", "ROLE", "LOGIN", "PROCEDURE", "PROC", "FUNCTION", "TRIGGER", "EVENT", "EXTENSION", "SERVER",
			"DATABASE", "SYSTEM", "PACKAGE", "LANGUAGE", "RULE", "POLICY", "DIRECTORY", "LIBRARY", "(":
			return domain.ClassUnknown, "it creates code or changes who can do what"
		}
	}
	return domain.ClassUnknown, ""
}

func selects(toks []token) (domain.Class, string) {
	if has(toks, "INTO") {
		return domain.ClassUnknown, "SELECT INTO writes"
	}
	for i := range toks {
		if at(toks, i) != "FOR" {
			continue
		}
		if next := at(toks, i+1); next == "UPDATE" || next == "SHARE" || next == "NO" || next == "KEY" {
			return domain.ClassChange, "it locks rows"
		}
	}
	return domain.ClassRead, ""
}

// with finds a change hidden in a common table expression.
func with(toks []token) (domain.Class, string) {
	worst, reason := selects(toks)
	for i, t := range toks {
		if t.kind != word || i == 0 {
			continue
		}
		class := domain.ClassRead
		switch t.text {
		case "INSERT":
			class = domain.ClassInsert
		case "MERGE":
			class = domain.ClassChange
		case "UPDATE", "DELETE":
			// The WHERE of another part cannot vouch for this one.
			class = domain.ClassDestructive
			if i > 0 && slices.Contains([]string{"FOR", "DO", "ON", "KEY", "NO"}, at(toks, i-1)) {
				class = domain.ClassChange
			} else if ownWhere(toks[i:]) {
				class = domain.ClassChange
			}
		}
		if class > worst {
			worst, reason = class, "the WITH carries a change"
		}
	}
	return worst, reason
}

// ownWhere looks for a WHERE at the same depth, before the parenthesis that
// holds the statement closes.
func ownWhere(toks []token) bool {
	depth := 0
	for _, t := range toks {
		switch t.text {
		case "(":
			depth++
		case ")":
			depth--
			if depth < 0 {
				return false
			}
		case "WHERE":
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

// explain: EXPLAIN ANALYZE runs the statement it explains.
func (d Dialect) explain(toks []token) (domain.Class, string) {
	if has(toks, "PLAN") && d.Blocks {
		return domain.ClassInsert, "EXPLAIN PLAN writes to a table"
	}
	if !has(toks, "ANALYZE", "ANALYSE") {
		return domain.ClassRead, ""
	}
	verbs := []string{"SELECT", "WITH", "INSERT", "UPDATE", "DELETE", "MERGE", "VALUES", "TABLE", "CREATE", "REPLACE", "EXECUTE"}
	for i := 1; i < len(toks); i++ {
		if toks[i].kind == word && slices.Contains(verbs, toks[i].text) {
			return d.verb(toks[i:])
		}
	}
	return domain.ClassUnknown, ""
}

func (d Dialect) pragma(toks []token) (domain.Class, string) {
	name := at(toks, 1)
	if at(toks, 2) == "." {
		name = at(toks, 3)
	}
	if slices.Contains(d.ReadPragmas, name) && !slices.ContainsFunc(toks, func(t token) bool { return t.text == "=" }) {
		return domain.ClassRead, ""
	}
	return domain.ClassForbidden, "this PRAGMA changes the session"
}
