// Package escape makes text safe where it is going: a terminal, an SQL
// identifier.
package escape

import (
	"fmt"
	"strings"
	"unicode"
)

// Visible shows control and invisible characters instead of obeying them,
// so that a statement cannot disguise itself on the terminal. Line breaks
// and tabs stay.
func Visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\t' || (unicode.IsPrint(r) && !unicode.Is(unicode.Cf, r)) {
			b.WriteRune(r)
			continue
		}
		fmt.Fprintf(&b, "<U+%04X>", r)
	}
	return b.String()
}

// Quote wraps an identifier between open and closing marks, doubling the
// closing one inside it.
func Quote(name, open, closing string) string {
	return open + strings.ReplaceAll(name, closing, closing+closing) + closing
}
