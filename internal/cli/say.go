package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/stanleygomes/sinai/internal/api/client"
	"github.com/stanleygomes/sinai/internal/cli/look"
	"github.com/stanleygomes/sinai/internal/kit/escape"
)

// Everything here has two forms: painted for a person, plain for programs.
// The plain one does not change with the looks.

// quiet commands do not show that they wait.
var quiet = []string{"serve", "mcp", "log", "help", "version", "completion"}

// watch shows a sign of life while the service works, on a terminal.
func (c *Call) watch() {
	if c.Width == 0 {
		return
	}
	for _, q := range quiet {
		if c.command.Path[0] == q {
			return
		}
	}
	c.busy = look.NewBusy(c.Err)
	c.Out, c.Err = c.busy.Before(c.Out), c.busy.Before(c.Err)
	c.wait("working")
}

// wait shows the sign again, for another wait.
func (c *Call) wait(label string) { c.busy.Start(label) }

func page(env Environment, plain string) {
	if env.Width > 0 {
		plain = "\n" + look.Page(plain) + "\n"
	}
	fmt.Fprint(env.Out, plain)
}

func complain(env Environment, err error) {
	message := escape.Visible(err.Error())
	if env.Width == 0 {
		fmt.Fprintf(env.Err, "sinai: %s\n", message)
		return
	}
	fmt.Fprint(env.Err, look.Bad(message, env.Width))
	if errors.Is(err, client.ErrDown) {
		fmt.Fprint(env.Err, look.Next("look at it:", "sudo systemctl status sinai"))
	}
}

func unknown(env Environment, args []string) {
	name := escape.Visible(strings.Join(args[:min(len(args), 2)], " "))
	if env.Width == 0 {
		fmt.Fprintf(env.Err, "sinai: unknown command %q (see: sinai help)\n", name)
		return
	}
	fmt.Fprint(env.Err, look.Bad(fmt.Sprintf("unknown command %q", name), env.Width), look.Next("see all of them:", "sinai help"))
}

// done says that something was made.
func (c *Call) done(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if c.Width > 0 {
		fmt.Fprint(c.Out, look.Done(escape.Visible(message)))
		return
	}
	fmt.Fprintln(c.Out, message)
}

func (c *Call) warn(message string) {
	if c.Width > 0 {
		fmt.Fprint(c.Out, look.Warn(message, c.Width))
		return
	}
	fmt.Fprintln(c.Out, "Warning: "+message)
}

// next is the command that comes after this one.
func (c *Call) next(why, command string) {
	if c.Width > 0 {
		fmt.Fprint(c.Out, look.Next(why, command))
		return
	}
	fmt.Fprintln(c.Out, why, command)
}

// password asks for one, with the sign of waiting out of the way.
func (c *Call) password(prompt string) (string, error) {
	c.busy.Stop()
	if c.Width > 0 {
		prompt = "  " + strings.TrimSuffix(prompt, ": ") + " › "
	}
	text, err := c.Password(prompt)
	c.wait("working")
	return text, err
}
