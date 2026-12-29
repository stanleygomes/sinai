// Package domain holds the words Sinai is written in: connections, access
// levels, statement classes and results. It knows no database, disk or
// interface, and imports only the standard library.
package domain

import "slices"

// Kind names a database engine ("postgres"). Only the engine packages know
// which ones exist.
type Kind string

// Environment tells what a connection is used for.
type Environment string

// The environments.
const (
	Production  Environment = "production"
	Test        Environment = "test"
	Development Environment = "development"
)

// Environments lists every environment, the strictest first.
func Environments() []Environment { return []Environment{Production, Test, Development} }

// Valid reports whether e is a known environment.
func (e Environment) Valid() bool { return slices.Contains(Environments(), e) }

// Level is how much a user may do on a connection.
type Level string

// The levels, from the narrowest.
const (
	// Read only reads.
	Read Level = "read"
	// Approval reads, and proposes changes that wait for a person.
	Approval Level = "approval"
	// Write also changes rows; what is hard to undo still waits.
	Write Level = "write"
)

// Levels lists every level, from the narrowest.
func Levels() []Level { return []Level{Read, Approval, Write} }

// Valid reports whether l is a known level.
func (l Level) Valid() bool { return slices.Contains(Levels(), l) }

// Class is what a statement does. Greater is more dangerous.
type Class int

// The classes, from the harmless one.
const (
	// ClassRead only reads.
	ClassRead Class = iota
	// ClassInsert adds rows and changes none that exist.
	ClassInsert
	// ClassChange changes or deletes some rows.
	ClassChange
	// ClassSchema changes structure.
	ClassSchema
	// ClassDestructive is hard to undo: DROP, TRUNCATE, no WHERE.
	ClassDestructive
	// ClassUnknown may do anything: permissions, procedures, the unrecognized.
	ClassUnknown
	// ClassForbidden never runs: it would change the session or the
	// transaction that keep the guard standing.
	ClassForbidden
)

var classNames = [...]string{"read", "insert", "change", "schema", "destructive", "unknown", "forbidden"}

// String is the name used in the audit log and in answers.
func (c Class) String() string {
	if c < 0 || int(c) >= len(classNames) {
		return "forbidden"
	}
	return classNames[c]
}

// Statement is one command, as it will be sent, and what it does.
type Statement struct {
	Text  string
	Class Class
	// Reason explains a class that surprises ("OPENROWSET reaches other servers").
	Reason string
}

// Worst is the most dangerous class among statements; none is forbidden.
func Worst(statements []Statement) Statement {
	if len(statements) == 0 {
		return Statement{Class: ClassForbidden, Reason: "empty statement"}
	}
	return slices.MaxFunc(statements, func(a, b Statement) int { return int(a.Class) - int(b.Class) })
}
