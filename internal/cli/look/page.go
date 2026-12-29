package look

import (
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
)

// mountain is the mark of Sinai.
var mountain = []string{
	`          ▲        `,
	`    ▲    ╱ ╲       `,
	`   ╱ ╲  ╱   ╲▁     `,
	`  ╱   ╲╱      ╲▁   `,
}

// Banner opens the help: the mountain, the name and what it is for.
func Banner(version, about string, width int) string {
	side := []string{"", title.Render("sinai") + " " + dim.Render(version), "", ""}
	lines := strings.Split(lipgloss.Wrap(about, max(min(width, 80)-24, 24), " "), "\n")
	side = append(side[:2], lines...)
	shades := lipgloss.Blend1D(len(mountain), sand, accent, red)
	var b strings.Builder
	b.WriteString("\n")
	for i := range max(len(mountain), len(side)) {
		left, text := strings.Repeat(" ", 19), ""
		if i < len(mountain) {
			left = ink(shades[i]).Render(mountain[i])
		}
		if i < len(side) {
			text = side[i]
		}
		b.WriteString(strings.TrimRight(left+"  "+text, " ") + "\n")
	}
	return b.String()
}

var entry = regexp.MustCompile(`^  ([a-z]+(?: [a-z]+)?|\d)(\s{2,})(.*)$`)

// Page paints a page of the help. It works on the plain one, so both always
// say the same.
func Page(plain string) string {
	var b strings.Builder
	for l := range strings.Lines(plain) {
		l = strings.TrimRight(l, "\n")
		trimmed := strings.TrimSpace(l)
		m := entry.FindStringSubmatch(l)
		switch {
		case l != "" && l[0] != ' ' && strings.HasSuffix(l, ":"):
			l = "  " + title.Render(strings.TrimSuffix(l, ":"))
		case strings.HasPrefix(l, "  --"):
			name, value, _ := strings.Cut(trimmed, " ")
			l = "    " + bold.Render(name) + " " + dim.Render(value)
		case strings.HasPrefix(l, "  # "):
			l = "    " + dim.Render(trimmed)
		case strings.HasPrefix(l, "      "):
			l = "  " + l
		case m != nil:
			l = "    " + bold.Render(m[1]) + m[2] + m[3]
		case strings.HasPrefix(l, "  "):
			l = "    " + dim.Render("$ ") + Command(trimmed)
		case l != "":
			l = "  " + l
		}
		b.WriteString(strings.TrimRight(l, " ") + "\n")
	}
	return b.String()
}
