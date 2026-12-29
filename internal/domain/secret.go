package domain

import (
	"fmt"
	"log/slog"
)

const hidden = "***"

// Secret is a password or a key. Printing it, logging it or turning it into
// JSON gives ***. Only [Secret.Reveal] shows it, and a structure test keeps
// that call in the packages that log in.
type Secret struct{ value string }

// NewSecret wraps a value.
func NewSecret(value string) Secret { return Secret{value: value} }

// Empty reports whether there is nothing inside.
func (s Secret) Empty() bool { return s.value == "" }

// Reveal gives the value, to log in to a server.
func (s Secret) Reveal() string { return s.value }

// String hides the value.
func (Secret) String() string { return hidden }

// GoString hides the value from %#v.
func (Secret) GoString() string { return hidden }

// Format hides the value from every verb.
func (Secret) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(hidden)) }

// MarshalText hides the value from JSON and text encoders.
func (Secret) MarshalText() ([]byte, error) { return []byte(hidden), nil }

// LogValue hides the value from slog.
func (Secret) LogValue() slog.Value { return slog.StringValue(hidden) }
