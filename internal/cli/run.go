package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/stanleygomes/sinai/internal/api/client"
	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/kit/escape"
)

// The exit codes. They do not change between versions.
const (
	ExitOK          = 0
	ExitError       = 1
	ExitUsage       = 2
	ExitNotFound    = 3
	ExitDenied      = 4
	ExitPending     = 5
	ExitDatabase    = 6
	ExitUnreachable = 7
	ExitDown        = 8
)

var exits = [][2]string{
	{"0", "it worked"},
	{"1", "another failure"},
	{"2", "wrong command line"},
	{"3", "no such connection, table or request, or no permission to see it"},
	{"4", "denied: the permission does not allow it, or it needs sudo"},
	{"5", "nothing ran: the change waits for approval"},
	{"6", "the database refused the statement"},
	{"7", "the database did not answer, or took too long"},
	{"8", "the Sinai service is not running"},
}

// errPending ends a command whose change waits for a person.
var errPending = errors.New("")

func exitOf(err error) int {
	var wrong usage
	switch {
	case err == nil:
		return ExitOK
	case errors.Is(err, errPending):
		return ExitPending
	case errors.As(err, &wrong):
		return ExitUsage
	case errors.Is(err, client.ErrDown):
		return ExitDown
	case errors.Is(err, client.ErrNotAdmin):
		return ExitDenied
	}
	switch domain.CodeOf(err) {
	case domain.Invalid:
		return ExitUsage
	case domain.NotFound:
		return ExitNotFound
	case domain.Denied:
		return ExitDenied
	case domain.Database:
		return ExitDatabase
	case domain.Unreachable, domain.Timeout:
		return ExitUnreachable
	}
	return ExitError
}

// Run runs a command line and gives its exit code.
func Run(ctx context.Context, env Environment, args []string) int {
	if len(args) == 0 {
		args = []string{"help"}
	}
	if args[0] == "--version" || args[0] == "-V" {
		args[0] = "version"
	}
	if args[0] == "--help" || args[0] == "-h" {
		args[0] = "help"
	}
	command, rest, found := find(args)
	if !found {
		fmt.Fprintf(env.Err, "sinai: unknown command %q (see: sinai help)\n", escape.Visible(strings.Join(args[:min(len(args), 2)], " ")))
		return ExitUsage
	}
	if end := slices.Index(append(slices.Clone(rest), "--"), "--"); slices.Contains(rest[:min(end, len(rest))], "--help") || slices.Contains(rest[:min(end, len(rest))], "-h") {
		fmt.Fprint(env.Out, Help(command))
		return ExitOK
	}
	parsed, flags, err := parse(command, rest)
	if err == nil {
		err = command.run(ctx, &Call{Environment: env, command: command, args: parsed, flags: flags})
	}
	code := exitOf(err)
	if err != nil && !errors.Is(err, errPending) {
		fmt.Fprintf(env.Err, "sinai: %s\n", escape.Visible(err.Error()))
	}
	var wrong usage
	if errors.As(err, &wrong) {
		fmt.Fprintf(env.Err, "usage: %s\n(see: sinai help %s)\n", line(command), command.Name())
	}
	return code
}
