package look

import (
	"fmt"
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
)

// margin is the space at the left of everything.
const margin = 2

// narrow is the least a column needs to still say something.
const narrow = 10

// Table draws rows in a box as wide as the terminal at most. When that would
// leave the columns unreadable, each row becomes a list of its fields.
func Table(header []string, rows [][]string, right map[int]bool, width int) string {
	widths, ok := fit(header, rows, width-2*margin)
	if !ok {
		return records(header, rows, width)
	}
	cut := make([][]string, len(rows))
	for n, r := range rows {
		cut[n] = make([]string, len(r))
		for i, cell := range r {
			cut[n][i] = Cut(cell, widths[i])
		}
	}
	t := table.New().Border(lipgloss.RoundedBorder()).BorderStyle(dim).Headers(header...).Rows(cut...).Wrap(false).BorderColumn(false).
		StyleFunc(func(row, col int) lipgloss.Style {
			s := lipgloss.NewStyle().Padding(0, 1)
			if right[col] {
				s = s.Align(lipgloss.Right)
			}
			if row == table.HeaderRow {
				return s.Bold(true).Foreground(accent)
			}
			return s
		})
	return lipgloss.NewStyle().MarginLeft(margin).Render(t.String()) + "\n"
}

// fit gives the width of each column. Only the widest ones shrink, so that
// a long text does not cost the short values beside it.
func fit(header []string, rows [][]string, room int) ([]int, bool) {
	widths, total := make([]int, len(header)), 2
	for i, h := range header {
		widths[i] = lipgloss.Width(h)
		for _, r := range rows {
			widths[i] = max(widths[i], lipgloss.Width(r[i]))
		}
		total += widths[i] + 2
	}
	for ; total > room; total-- {
		widest := 0
		for i, w := range widths {
			if w > widths[widest] {
				widest = i
			}
		}
		if widths[widest] <= max(narrow, lipgloss.Width(header[widest])) {
			return nil, false
		}
		widths[widest]--
	}
	return widths, true
}

func records(header []string, rows [][]string, width int) string {
	widest := 0
	for _, h := range header {
		widest = max(widest, lipgloss.Width(h))
	}
	widest = min(widest, width/3)
	var b strings.Builder
	for n, row := range rows {
		b.WriteString(rule(fmt.Sprint(n+1), width))
		for i, cell := range row {
			name := title.Render(Cut(header[i], widest))
			b.WriteString("  " + Pad(name, widest) + "  " + Cut(cell, width-widest-2*margin-2) + "\n")
		}
	}
	return b.String()
}

// rule is a line with a name on it.
func rule(name string, width int) string {
	return "  " + dim.Render("── "+name+" "+strings.Repeat("─", max(min(width, 72)-lipgloss.Width(name)-2*margin-4, 0))) + "\n"
}

// Rule separates parts of a long list.
func Rule(name string, width int) string { return rule(name, width) }

var key = regexp.MustCompile(`(?m)^(\s*)("(?:[^"\\]|\\.)*")(:)`)

// Documents shows one JSON document after another, already indented.
func Documents(all []string, width int) string {
	var b strings.Builder
	for n, d := range all {
		b.WriteString(rule(fmt.Sprint(n+1), width))
		for l := range strings.Lines(d) {
			l = strings.TrimRight(l, "\n")
			b.WriteString("  " + key.ReplaceAllStringFunc(l, func(k string) string {
				m := key.FindStringSubmatch(k)
				return m[1] + ink(accent).Render(m[2]) + m[3]
			}) + "\n")
		}
	}
	return b.String()
}
