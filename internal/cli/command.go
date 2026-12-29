// Package cli is the command line. It reads arguments, calls the service
// and prints; no rule about databases or permissions lives here.
package cli

import (
	"bufio"
	"cmp"
	"context"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/stanleygomes/sinai/internal/api/client"
	"github.com/stanleygomes/sinai/internal/cli/look"
)

// Command is one command and its documentation. The help, docs/CLI.md and
// the completion all come from here.
type Command struct {
	// Path is how it is called: {"connections", "add"}.
	Path []string
	// Args shows what follows ("CONNECTION STATEMENT").
	Args string
	// Min and Max limit how many arguments it takes.
	Min, Max int
	// Summary is one line; Details, the paragraphs of its help.
	Summary string
	Details []string
	Flags   []Flag
	// Examples each have a command line and what it does.
	Examples [][2]string
	// Admin commands need sudo.
	Admin bool
	run   func(ctx context.Context, c *Call) error
}

// Flag is an option of a command.
type Flag struct {
	Name string
	// Value names what it takes; empty for one that is only there or not.
	Value string
	Help  string
}

// Name is the command as typed.
func (c Command) Name() string { return strings.Join(c.Path, " ") }

// Environment is where a command runs. The tests give their own.
type Environment struct {
	In       io.Reader
	Out, Err io.Writer
	// Width is how many columns the terminal has. Zero means that nobody
	// watches (a program, a file, an agent): the output is plain text.
	Width int
	// Run is the folder of the sockets.
	Run string
	// Password asks without showing what is typed.
	Password func(prompt string) (string, error)
	Version  string
	// Serve runs the service, and MCP the server for agents: the program
	// gives them, so that this package does not know either.
	Serve func(ctx context.Context, data, log, run, admin string) error
	MCP   func(ctx context.Context) error
}

// Call is a command being run.
type Call struct {
	Environment
	command Command
	args    []string
	flags   map[string][]string
	busy    *look.Busy
	answers *bufio.Reader
	began   time.Time
	day     string // the last one that the history showed
}

func (c *Call) flag(name string) string {
	if all := c.flags[name]; len(all) > 0 {
		return all[len(all)-1]
	}
	return ""
}

func (c *Call) has(name string) bool { return len(c.flags[name]) > 0 }

func (c *Call) agent() *client.Client { return client.Agent(c.Run, "cli") }
func (c *Call) admin() *client.Client { return client.Admin(c.Run) }

// usage is a mistake in the command line.
type usage struct{ message string }

func (u usage) Error() string { return u.message }

var formatFlag = Flag{Name: "format", Value: "table|json|csv", Help: "How to print. The default is table; json is the one for programs."}

// find gives the longest command that args start with.
func find(args []string) (Command, []string, bool) {
	all := slices.SortedFunc(slices.Values(Commands()), func(a, b Command) int { return cmp.Compare(len(b.Path), len(a.Path)) })
	for _, c := range all {
		if len(args) >= len(c.Path) && slices.Equal(args[:len(c.Path)], c.Path) {
			return c, args[len(c.Path):], true
		}
	}
	return Command{}, nil, false
}

// parse separates arguments and flags. After --, all are arguments.
func parse(c Command, given []string) (args []string, flags map[string][]string, err error) {
	flags = map[string][]string{}
	for i := 0; i < len(given); i++ {
		word := given[i]
		if word == "--" {
			args = append(args, given[i+1:]...)
			break
		}
		if !strings.HasPrefix(word, "--") {
			args = append(args, word)
			continue
		}
		name, value, inline := strings.Cut(word[2:], "=")
		at := slices.IndexFunc(c.Flags, func(f Flag) bool { return f.Name == name })
		switch {
		case at < 0:
			return nil, nil, usage{"unknown option --" + name}
		case c.Flags[at].Value == "" && inline:
			return nil, nil, usage{"--" + name + " takes no value"}
		case c.Flags[at].Value == "":
			value = "true"
		case !inline && i+1 >= len(given):
			return nil, nil, usage{"--" + name + " needs a value: " + c.Flags[at].Value}
		case !inline:
			i++
			value = given[i]
		}
		flags[name] = append(flags[name], value)
	}
	if len(args) < c.Min || c.Max >= 0 && len(args) > c.Max {
		return nil, nil, usage{"wrong number of arguments"}
	}
	return args, flags, nil
}
