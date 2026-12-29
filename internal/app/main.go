package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/term"

	"github.com/stanleygomes/sinai/internal/cli"
	"github.com/stanleygomes/sinai/internal/cli/look"
	"github.com/stanleygomes/sinai/internal/mcp"
	"github.com/stanleygomes/sinai/internal/system"
)

// RunFolder is where the sockets are. Another one only changes which
// service this client talks to: it gives no permission.
const RunFolder = "SINAI_RUN"

// Main runs the program and gives its exit code.
func Main(version string, args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	run := os.Getenv(RunFolder)
	if run == "" {
		run = "/run/sinai"
	}
	env := cli.Environment{
		In: os.Stdin, Out: os.Stdout, Err: os.Stderr, Run: run, Version: version, Password: password,
		Serve: func(ctx context.Context, data, log, run, admin string) error {
			uid, _, err := system.UserID(admin)
			if err != nil {
				return err
			}
			return Serve(ctx, Places{Data: data, Log: log, Run: run, Admin: uid})
		},
		MCP: func(ctx context.Context) error {
			err := mcp.Serve(ctx, run, version, os.Stdin, os.Stdout)
			if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		},
	}
	if env.Width = columns(); env.Width > 0 {
		env.Out, env.Err = look.Writer(os.Stdout, os.Environ()), look.Writer(os.Stderr, os.Environ())
	}
	return cli.Run(ctx, env, args)
}

// columns is the width of the terminal, or zero when a program reads what
// is printed.
func columns() int {
	out, errs := int(os.Stdout.Fd()), int(os.Stderr.Fd()) //nolint:gosec // a file descriptor is small
	if !term.IsTerminal(out) || !term.IsTerminal(errs) || os.Getenv("TERM") == "dumb" {
		return 0
	}
	width, _, err := term.GetSize(out)
	if err != nil || width <= 0 {
		return 80
	}
	return max(width, 40)
}

// password asks on the terminal itself, even when the input is a pipe.
func password(prompt string) (string, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", errors.New("no terminal to ask for the password: use --password-stdin")
	}
	defer func() { _ = tty.Close() }()
	fmt.Fprint(tty, prompt)
	text, err := term.ReadPassword(int(tty.Fd())) //nolint:gosec // a file descriptor is small
	fmt.Fprintln(tty)
	return string(text), err
}
