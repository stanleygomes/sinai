package redis

import (
	"slices"
	"testing"

	"github.com/stanleygomes/sinai/internal/domain"
)

func TestSplitAndQuote(t *testing.T) {
	for line, want := range map[string][]string{
		`SET a  "b c"`: {"SET", "a", "b c"}, `SET k "x\n\x41\""`: {"SET", "k", "x\nA\""},
		`SET k 'it\'s \n'`: {"SET", "k", `it's \n`}, `SET k ""`: {"SET", "k", ""}, "  ": nil,
	} {
		if got, err := split(line); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %q %v", line, got, err)
		}
	}
	for _, line := range []string{`SET k "open`, `SET k "a"b`} {
		if _, err := split(line); err == nil {
			t.Errorf("%s accepted", line)
		}
	}
	for _, s := range []string{"", "a", "a b", "é\"\\\n\x00", "'x'"} {
		if got, err := split("GET " + quote(s)); err != nil || got[1] != s {
			t.Errorf("%q became %q %v", s, got, err)
		}
	}
}

func TestClassify(t *testing.T) {
	for text, want := range map[string]domain.Class{
		"GET a": domain.ClassRead, "get a": domain.ClassRead, "RPUSH l 1": domain.ClassInsert, "SET a 1": domain.ClassChange,
		"GET a\nFLUSHDB": domain.ClassDestructive, "EVAL x 0": domain.ClassUnknown, "FCALL f 0": domain.ClassUnknown,
		"CONFIG GET requirepass": domain.ClassForbidden, "KEYS *": domain.ClassForbidden, "MULTI": domain.ClassForbidden,
		"AUTH x": domain.ClassForbidden, `SET k "open`: domain.ClassForbidden, "": domain.ClassForbidden,
		"SORT a STORE b": domain.ClassUnknown, "MODULE LOAD x": domain.ClassUnknown, "SHUTDOWN": domain.ClassUnknown,
	} {
		if got := domain.Worst(classify(text)).Class; got != want {
			t.Errorf("%q: got %s, want %s", text, got, want)
		}
	}
}
