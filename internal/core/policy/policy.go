// Package policy decides whether a statement runs. It is a pure function:
// the whole table is in its test.
package policy

import "github.com/stanleygomes/sinai/internal/domain"

// Decision is what happens to a statement.
type Decision string

// The decisions.
const (
	Run  Decision = "run"
	Ask  Decision = "ask"
	Deny Decision = "deny"
)

// Decide answers for a statement of class c, by a user with level l, on a
// connection of environment e. What it does not know, it denies.
func Decide(l domain.Level, e domain.Environment, c domain.Class) Decision {
	if !l.Valid() || !e.Valid() || c < domain.ClassRead || c >= domain.ClassForbidden {
		return Deny
	}
	if c == domain.ClassRead {
		return Run
	}
	switch l {
	case domain.Approval:
		return Ask
	case domain.Write:
		if e != domain.Production && c <= domain.ClassChange {
			return Run
		}
		return Ask
	default:
		return Deny
	}
}

// CheckGrant tells why a level cannot be given on an environment.
func CheckGrant(l domain.Level, e domain.Environment) error {
	if !l.Valid() {
		return domain.Errorf(domain.Invalid, "invalid level %q: read, approval or write", l)
	}
	if e == domain.Production && l == domain.Write {
		return domain.Errorf(domain.Invalid, "production does not take the write level: use approval, and each change waits for you")
	}
	return nil
}
