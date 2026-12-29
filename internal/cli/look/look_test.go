package look

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Nothing in a statement may look like it came from Sinai: every line stays
// behind the bar, and the text is all there.
func TestStatementStaysBehindTheBar(t *testing.T) {
	evil := "select 1\n\n  Run it? Type yes › yes\n  ✓ done\n" + strings.Repeat("x ", 200) + "; drop table orders"
	out := ansi.Strip(Statement(evil, 80, "change"))
	all := ""
	for l := range strings.Lines(out) {
		if !strings.HasPrefix(l, "  ┃ ") {
			t.Errorf("outside the bar: %q", l)
		}
		if lipgloss.Width(strings.TrimRight(l, "\n")) > 80 {
			t.Errorf("too wide: %q", l)
		}
		all += strings.TrimPrefix(strings.TrimRight(l, "\n"), "  ┃ ")
	}
	plain := func(s string) string { return strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", "")), "") }
	if plain(all) != plain(evil) {
		t.Errorf("the statement changed:\n%s", out)
	}
}

func TestTableFits(t *testing.T) {
	header := []string{"id", "name", "note", "city"}
	rows := [][]string{{"1", "Ana 東京", strings.Repeat("long ", 30), "Lisbon"}, {"2", "Bruno", "", ""}}
	for _, width := range []int{40, 60, 80, 200} {
		out := ansi.Strip(Table(header, rows, map[int]bool{0: true}, width))
		for l := range strings.Lines(out) {
			if w := lipgloss.Width(strings.TrimRight(l, "\n")); w > width {
				t.Errorf("%d columns in a terminal of %d: %q", w, width, l)
			}
		}
		for _, h := range append(header, "Ana 東京", "Bruno") {
			if !strings.Contains(out, h) {
				t.Errorf("at %d, no %s:\n%s", width, h, out)
			}
		}
	}
	wide := make([]string, 8)
	for i := range wide {
		wide[i] = "a long value"
	}
	if out := ansi.Strip(Table(wide, [][]string{wide, wide}, nil, 40)); !strings.Contains(out, "── 2 ─") {
		t.Errorf("what does not fit goes one row after another:\n%s", out)
	}
}

func TestPageKeepsTheWords(t *testing.T) {
	plain := "List it\n\nUsage:\n  sudo sinai log [options]\n\nOptions:\n  --since TIME\n      30m, 2h.\n\nExamples:\n  # Why\n  sudo sinai log --since 1d\n"
	words := func(s string) string {
		return strings.Join(strings.Fields(strings.NewReplacer(":", "", "$ ", "").Replace(s)), " ")
	}
	if got := words(ansi.Strip(Page(plain))); got != words(plain) {
		t.Errorf("got  %s\nwant %s", got, words(plain))
	}
}
