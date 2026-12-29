package text

import (
	"slices"
	"testing"
)

func TestTable(t *testing.T) {
	got := Table([]string{"N", "NAME"}, [][]string{{"1", "日本"}, {"10", "x"}}, map[int]bool{0: true})
	want := " N  NAME\n──  ────\n 1  日本\n10  x\n"
	if got != want {
		t.Errorf("got\n%s", got)
	}
}

func TestCutOneLineWrap(t *testing.T) {
	if got := Cut("ação longa", 5); got != "ação…" {
		t.Error(got)
	}
	if got := OneLine(" a\n  b\tc "); got != "a b c" {
		t.Error(got)
	}
	if got := Wrap("one two three", 7); !slices.Equal(got, []string{"one two", "three"}) {
		t.Error(got)
	}
}
