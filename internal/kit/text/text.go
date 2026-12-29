// Package text cuts, measures and lines up text for a terminal.
package text

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Cut shortens s to at most limit characters, ending in "…" when it cuts.
func Cut(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	runes := []rune(s)
	return string(runes[:max(limit-1, 0)]) + "…"
}

// OneLine joins the lines and spaces of s into single spaces.
func OneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Width is how many terminal columns s takes, close enough for tables:
// marks take none, East Asian characters and emoji take two.
func Width(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		case r >= 0x1100 && (r <= 0x115f || (r >= 0x2e80 && r <= 0xa4cf) || (r >= 0xac00 && r <= 0xd7a3) ||
			(r >= 0xf900 && r <= 0xfaff) || (r >= 0xfe30 && r <= 0xfe6f) || (r >= 0xff00 && r <= 0xff60) ||
			(r >= 0x1f300 && r <= 0x1faff)):
			n += 2
		default:
			n++
		}
	}
	return n
}

// Table lines up rows under a header. Columns in right are aligned right.
func Table(header []string, rows [][]string, right map[int]bool) string {
	widths := make([]int, len(header))
	for i, h := range header {
		widths[i] = Width(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], Width(cell))
		}
	}
	rule := make([]string, len(header))
	for i, w := range widths {
		rule[i] = strings.Repeat("─", w)
	}
	var b strings.Builder
	line(&b, header, widths, right)
	line(&b, rule, widths, nil)
	for _, row := range rows {
		line(&b, row, widths, right)
	}
	return b.String()
}

func line(b *strings.Builder, cells []string, widths []int, right map[int]bool) {
	var row strings.Builder
	for i, cell := range cells {
		if i > 0 {
			row.WriteString("  ")
		}
		pad := strings.Repeat(" ", max(widths[i]-Width(cell), 0))
		if right[i] {
			row.WriteString(pad + cell)
		} else {
			row.WriteString(cell + pad)
		}
	}
	b.WriteString(strings.TrimRight(row.String(), " ") + "\n")
}

// Wrap breaks s into lines of at most width columns, between words.
func Wrap(s string, width int) []string {
	var lines []string
	current := ""
	for word := range strings.FieldsSeq(s) {
		if current != "" && Width(current)+1+Width(word) > width {
			lines = append(lines, current)
			current = ""
		}
		if current != "" {
			current += " "
		}
		current += word
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}
