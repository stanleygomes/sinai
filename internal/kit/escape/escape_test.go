package escape

import "testing"

func TestVisible(t *testing.T) {
	for in, want := range map[string]string{
		"select 1\n\tfrom ação": "select 1\n\tfrom ação",
		"drop\x1b[2K":           "drop<U+001B>[2K",
		"a\rb":                  "a<U+000D>b",
		"a\u202eb":              "a<U+202E>b",
		"a\u200bb":              "a<U+200B>b",
	} {
		if got := Visible(in); got != want {
			t.Errorf("%q: got %q", in, got)
		}
	}
}

func TestQuote(t *testing.T) {
	if got := Quote(`a"b`, `"`, `"`); got != `"a""b"` {
		t.Error(got)
	}
	if got := Quote("a]b", "[", "]"); got != "[a]]b]" {
		t.Error(got)
	}
}
