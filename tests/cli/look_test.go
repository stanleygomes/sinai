package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/stanleygomes/sinai/internal/cli"
)

// TestLook uses the command line as a person on a terminal does.
func TestLook(t *testing.T) {
	s, _ := shop(t)
	person := func(input string, want int, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		code := cli.Run(context.Background(), cli.Environment{
			In: strings.NewReader(input), Out: &out, Err: &out, Run: filepath.Join(s.Dir, "run"), Width: 90, Version: "test",
		}, args)
		if code != want {
			t.Fatalf("%v: exit %d, want %d\n%s", args, code, want, out.String())
		}
		if strings.Contains(out.String(), "\x1b[2J") {
			t.Errorf("%v: the data commands the terminal", args)
		}
		return ansi.Strip(out.String())
	}
	has := func(out string, all ...string) {
		t.Helper()
		for _, x := range all {
			if !strings.Contains(out, x) {
				t.Errorf("no %q in:\n%s", x, out)
			}
		}
	}
	has(person("", 0), "sinai test", "For everyone, agents included", "connections add")
	has(person("", 0, "query", "shop", "select * from customers order by id"), "╭", "José", "NULL", "<U+001B>[2Jevil", "3 rows")
	has(person("", 4, "query", "shop", "delete from customers"), "✗ query only reads")
	has(person("", 0, "describe", "shop", "customers"), "column", "city")

	for _, id := range []string{"1", "2", "3"} {
		has(person("", 5, "execute", "shop", "delete from customers where id = "+id), "Request "+id, "TEST", "┃ delete", "sudo sinai approve "+id)
	}
	has(person("", 0, "pending"), "Request 1", "Request 3", "sudo sinai approve")
	// The oldest first: run it, refuse the second, leave the third.
	out := person("yes\nno\n\n", 0, "approve")
	has(out, "✓ done, 1 row", "✓ Request 2 refused.")
	if strings.Index(out, "Request 1") > strings.Index(out, "Request 3") {
		t.Errorf("the order:\n%s", out)
	}
	has(person("", 0, "requests"), "done", "rejected", "pending")
	has(person("", 0, "log"), "approve", "● ")
	has(person("", 0, "log", "--request", "1", "--full"), "┃ delete from customers where id = 1")
	if n := strings.TrimSpace(s.Want(0, "", "query", "shop", "select count(*) from customers", "--format", "csv").Out); !strings.HasSuffix(n, "\n2") {
		t.Errorf("after deciding: %s", n)
	}
	s.Want(0, "", "approve") // and the same for programs, in plain text
}
