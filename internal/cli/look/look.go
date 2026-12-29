// Package look draws the command line for a person: colors, tables, cards.
// Programs and agents never see it, because it is only used on a terminal.
//
// It paints text, it does not clean it: what comes from a database or from
// an agent goes through escape.Visible first.
package look

import (
	"image/color"
	"io"
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/stanleygomes/sinai/internal/kit/text"
)

// The colors read well on a dark and on a light terminal, so that nothing
// has to ask the terminal which one it is.
var (
	accent = lipgloss.Color("#D0704A")
	sand   = lipgloss.Color("#C08A2E")
	moss   = lipgloss.Color("#5F9E57")
	red    = lipgloss.Color("#D9534F")
	stone  = lipgloss.Color("#8A8578")
)

func ink(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

var (
	dim   = ink(stone)
	bold  = lipgloss.NewStyle().Bold(true)
	title = ink(accent).Bold(true)
)

// Writer gives the terminal only the colors it has. NO_COLOR is respected.
func Writer(out io.Writer, environ []string) io.Writer { return colorprofile.NewWriter(out, environ) }

// Dim is for what matters less.
func Dim(s string) string { return dim.Render(s) }

// Bold is for names.
func Bold(s string) string { return bold.Render(s) }

// Title opens a section.
func Title(s string) string { return title.Render(s) }

// Done is what went well. Like Warn and Bad, it has a mark of its own, which
// tells them apart also without color.
func Done(s string) string { return "  " + ink(moss).Bold(true).Render("✓") + " " + s + "\n" }

// Warn is what deserves attention.
func Warn(s string, width int) string { return marked(ink(sand).Bold(true).Render("!"), s, width) }

// Bad is what went wrong.
func Bad(s string, width int) string { return marked(ink(red).Bold(true).Render("✗"), s, width) }

func marked(mark, s string, width int) string {
	var b strings.Builder
	first := true
	for l := range strings.Lines(s) {
		for _, part := range text.Wrap(l, max(width-6, 30)) {
			if first {
				b.WriteString("  " + mark + " " + part + "\n")
			} else {
				b.WriteString("    " + part + "\n")
			}
			first = false
		}
	}
	return b.String()
}

// Next is a command to type now, and why.
func Next(why, command string) string {
	return "  " + dim.Render("→ "+why) + "  " + Command(command) + "\n"
}

// Command paints a command line: who runs it, the program, the rest.
func Command(s string) string {
	words := strings.SplitN(s, " ", 2)
	if words[0] == "sudo" && len(words) == 2 {
		return ink(sand).Render("sudo") + " " + Command(words[1])
	}
	if words[0] != "sinai" || len(words) == 1 {
		return bold.Render(s)
	}
	return title.Render("sinai") + " " + bold.Render(words[1])
}

var words = map[string]color.Color{
	"production": red, "test": sand, "development": moss,
	"read": moss, "approval": sand, "write": red,
	"done": moss, "pending": sand, "running": sand, "started": stone,
	"denied": red, "rejected": red, "failed": red, "expired": stone, "cancelled": stone,
	"insert": sand, "change": sand, "schema": red, "destructive": red, "unknown": red,
}

// Word paints a word of Sinai (an environment, a level, a status).
func Word(s string) string {
	if c, ok := words[s]; ok {
		return ink(c).Render(s)
	}
	return s
}

// Badge is a word that must be seen: the environment of a change.
func Badge(s string) string {
	c, ok := words[strings.ToLower(s)]
	if !ok {
		c = stone
	}
	return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(c).Padding(0, 1).Render(strings.ToUpper(s))
}

// Dot is the mark of a status.
func Dot(status string) string {
	c, ok := words[status]
	if !ok {
		c = stone
	}
	return ink(c).Render("●")
}

var keywords = regexp.MustCompile(`(?i)\b(?:(drop|delete|truncate|remove|grant|revoke|flushall|flushdb)|(select|from|where|and|or|not|insert|into|values|update|set|create|alter|table|index|view|join|left|right|inner|on|group|order|by|limit|begin|commit|as|in|is|null|returning|with|cascade))\b`)

// Statement shows a whole statement beside a bar. Every line of it is behind
// the bar, so it cannot pretend to be part of the question. The words that
// destroy are red wherever they are, also inside quotes: guessing what is a
// quote would be a way to hide them.
func Statement(s string, width int, status string) string {
	c, ok := words[status]
	if !ok {
		c = accent
	}
	bar := "  " + ink(c).Render("┃") + " "
	var b strings.Builder
	for l := range strings.Lines(s) {
		l = strings.ReplaceAll(strings.TrimRight(l, "\n"), "\t", "    ")
		for part := range strings.SplitSeq(lipgloss.Wrap(l, max(width-5, 20), ""), "\n") {
			b.WriteString(bar + paint(part) + "\n")
		}
	}
	return b.String()
}

func paint(s string) string {
	return keywords.ReplaceAllStringFunc(s, func(w string) string {
		if keywords.FindStringSubmatch(w)[1] != "" {
			return ink(red).Bold(true).Render(w)
		}
		return ink(accent).Render(w)
	})
}

// Fields lines up names and values.
func Fields(all [][2]string) string {
	widest := 0
	for _, f := range all {
		widest = max(widest, len(f[0]))
	}
	var b strings.Builder
	for _, f := range all {
		b.WriteString("  " + dim.Render(f[0]+strings.Repeat(" ", widest-len(f[0]))) + "   " + f[1] + "\n")
	}
	return b.String()
}

// Cut shortens painted text to a width, ending in "…" when it cuts.
func Cut(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(max(width-1, 1)).Render(s) + dim.Render("…")
}

// Pad fills painted text up to a width.
func Pad(s string, width int) string {
	return s + strings.Repeat(" ", max(width-lipgloss.Width(s), 0))
}
