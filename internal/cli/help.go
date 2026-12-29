package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/stanleygomes/sinai/internal/cli/look"
	"github.com/stanleygomes/sinai/internal/kit/text"
)

const about = "Databases for AI agents: they query, a person decides what changes, and nobody sees a password."

func line(c Command) string {
	out := "sinai " + c.Name()
	if c.Admin {
		out = "sudo " + out
	}
	if c.Args != "" {
		out += " " + c.Args
	}
	if len(c.Flags) > 0 {
		out += " [options]"
	}
	return out
}

func option(f Flag) string {
	if f.Value == "" {
		return "--" + f.Name
	}
	return "--" + f.Name + " " + f.Value
}

// Overview is what sinai help prints.
func Overview() string {
	var b strings.Builder
	fmt.Fprintf(&b, "sinai: %s\n", about)
	for _, admin := range []bool{false, true} {
		title := "\nFor everyone, agents included:\n"
		if admin {
			title = "\nFor the administrator (sudo):\n"
		}
		b.WriteString(title)
		for _, c := range Commands() {
			if c.Admin == admin {
				fmt.Fprintf(&b, "  %-20s %s\n", c.Name(), c.Summary)
			}
		}
	}
	b.WriteString("\nsinai help COMMAND explains one command, with examples.\n")
	b.WriteString("sinai help exit-codes lists what each exit code means.\n")
	return b.String()
}

// Help is the page of one command.
func Help(c Command) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\nUsage:\n  %s\n", c.Summary, line(c))
	for _, p := range c.Details {
		fmt.Fprintf(&b, "\n%s\n", strings.Join(text.Wrap(p, 78), "\n"))
	}
	if len(c.Flags) > 0 {
		b.WriteString("\nOptions:\n")
		for _, f := range c.Flags {
			fmt.Fprintf(&b, "  %s\n", option(f))
			for _, l := range text.Wrap(f.Help, 70) {
				fmt.Fprintf(&b, "      %s\n", l)
			}
		}
	}
	b.WriteString("\nExamples:\n")
	for _, e := range c.Examples {
		fmt.Fprintf(&b, "  # %s\n  %s\n", e[1], e[0])
	}
	return b.String()
}

func exitHelp() string {
	var b strings.Builder
	b.WriteString("Exit codes, the same in every version:\n")
	for _, e := range exits {
		fmt.Fprintf(&b, "  %s  %s\n", e[0], e[1])
	}
	return b.String()
}

// section is one command in docs/CLI.md.
func section(b *strings.Builder, c Command) {
	fmt.Fprintf(b, "\n### %s\n\n%s\n\n```sh\n%s\n```\n", c.Name(), c.Summary, line(c))
	for _, p := range c.Details {
		fmt.Fprintf(b, "\n%s\n", p)
	}
	if len(c.Flags) > 0 {
		b.WriteString("\n| Option | |\n| --- | --- |\n")
		for _, f := range c.Flags {
			fmt.Fprintf(b, "| `%s` | %s |\n", strings.ReplaceAll(option(f), "|", "\\|"), strings.ReplaceAll(f.Help, "|", "\\|"))
		}
	}
	b.WriteString("\n```sh\n")
	for i, e := range c.Examples {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(b, "# %s\n%s\n", e[1], e[0])
	}
	b.WriteString("```\n")
}

// Markdown is docs/CLI.md.
func Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Command line\n\n<!-- Written by `make docs` from the commands themselves. Do not edit. -->\n\n%s\n\n", about)
	for _, admin := range []bool{false, true} {
		if admin {
			b.WriteString("\n## For the administrator\n\nThese need `sudo`. The service checks who calls, so an agent cannot run them.\n")
		} else {
			b.WriteString("## For everyone, agents included\n\nThey do what the permission of the user allows, and no option goes around it.\n")
		}
		for _, c := range Commands() {
			if c.Admin != admin {
				continue
			}
			section(&b, c)
		}
	}
	b.WriteString("\n## Exit codes\n\n| Code | Meaning |\n| --- | --- |\n")
	for _, e := range exits {
		fmt.Fprintf(&b, "| %s | %s |\n", e[0], e[1])
	}
	return b.String()
}

func help(_ context.Context, c *Call) error {
	switch {
	case len(c.args) == 0:
		if c.Width > 0 {
			_, all, _ := strings.Cut(Overview(), "\n")
			fmt.Fprint(c.Out, look.Banner(c.Version, about, c.Width), look.Page(all), "\n")
			return nil
		}
		page(c.Environment, Overview())
		return nil
	case c.args[0] == "exit-codes":
		page(c.Environment, exitHelp())
		return nil
	}
	command, rest, found := find(c.args)
	if found && len(rest) == 0 {
		page(c.Environment, Help(command))
		return nil
	}
	return usage{fmt.Sprintf("no command called %q", strings.Join(c.args, " "))}
}

func completion(_ context.Context, c *Call) error {
	firsts, seconds := []string{}, map[string][]string{}
	for _, command := range Commands() {
		if len(command.Path) == 2 {
			seconds[command.Path[0]] = append(seconds[command.Path[0]], command.Path[1])
			if len(seconds[command.Path[0]]) > 1 || command.Path[0] == "connections" {
				continue
			}
		}
		firsts = append(firsts, command.Path[0])
	}
	var b strings.Builder
	if c.args[0] == "zsh" {
		b.WriteString("autoload -U +X bashcompinit && bashcompinit\n")
	} else if c.args[0] != "bash" {
		return usage{"only bash and zsh"}
	}
	b.WriteString("_sinai() {\n  local w=\"${COMP_WORDS[COMP_CWORD]}\" p=\"${COMP_WORDS[COMP_CWORD-1]}\" list=\"\"\n")
	fmt.Fprintf(&b, "  if [ \"$COMP_CWORD\" = 1 ]; then list=%q; else case \"$p\" in\n", strings.Join(firsts, " "))
	for _, first := range firsts {
		if all := seconds[first]; len(all) > 0 {
			fmt.Fprintf(&b, "    %s) list=%q ;;\n", first, strings.Join(all, " "))
		}
	}
	b.WriteString("    query|execute|tables|describe|export) list=\"$(sinai connections --format csv 2>/dev/null | tail -n +2 | cut -d, -f1)\" ;;\n")
	b.WriteString("  esac; fi\n  COMPREPLY=($(compgen -W \"$list\" -- \"$w\"))\n}\ncomplete -F _sinai sinai\n")
	_, err := fmt.Fprint(c.Out, b.String())
	return err
}
