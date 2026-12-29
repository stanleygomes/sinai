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
	return cli.Run(ctx, cli.Environment{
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
	}, args)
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
