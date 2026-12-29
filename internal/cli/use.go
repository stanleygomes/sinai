package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/stanleygomes/sinai/internal/api/client"
	"github.com/stanleygomes/sinai/internal/api/wire"
	"github.com/stanleygomes/sinai/internal/cli/look"
	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/kit/datetime"
	"github.com/stanleygomes/sinai/internal/kit/escape"
)

func version(_ context.Context, c *Call) error {
	_, err := fmt.Fprintln(c.Out, "sinai", c.Version)
	return err
}

func serveMCP(ctx context.Context, c *Call) error { return c.MCP(ctx) }

func serve(ctx context.Context, c *Call) error {
	or := func(name, usual string) string {
		if c.has(name) {
			return c.flag(name)
		}
		return usual
	}
	return c.Serve(ctx, or("data", "/var/lib/sinai"), or("log", "/var/log/sinai"), or("run", "/run/sinai"), or("admin", "root"))
}

func connections(ctx context.Context, c *Call) error {
	all, err := client.Call[wire.Connections](ctx, c.agent(), wire.PathConnections, wire.Empty{})
	if err != nil {
		return err
	}
	lines := make([][]string, len(all.Connections))
	for i, x := range all.Connections {
		lines[i] = []string{x.Name, x.Engine, x.Database, x.Environment, x.Access}
	}
	if len(lines) == 0 && !c.has("format") {
		c.next("No connections for you yet. The administrator gives them with:", "sudo sinai allow USER CONNECTION LEVEL")
		return nil
	}
	return c.list(all.Connections, []string{"name", "engine", "database", "environment", "access"}, lines)
}

func tables(ctx context.Context, c *Call) error {
	all, err := client.Call[wire.Tables](ctx, c.agent(), wire.PathTables, wire.About{Connection: c.args[0]})
	if err != nil {
		return err
	}
	lines := make([][]string, len(all.Tables))
	for i, t := range all.Tables {
		lines[i] = []string{t.Schema, t.Name, t.Type}
	}
	return c.list(all.Tables, []string{"schema", "name", "type"}, lines)
}

func describe(ctx context.Context, c *Call) error {
	t, err := client.Call[domain.Table](ctx, c.agent(), wire.PathDescribe, wire.About{Connection: c.args[0], Table: c.args[1]})
	if err != nil {
		return err
	}
	mark := map[bool]string{true: "yes"}
	lines := make([][]string, len(t.Columns))
	for i, col := range t.Columns {
		lines[i] = []string{col.Name, col.Type, mark[col.PrimaryKey], mark[col.Nullable]}
	}
	if err := c.list(t, []string{"column", "type", "key", "null"}, lines); err != nil || c.has("format") && c.flag("format") != "table" {
		return err
	}
	if c.Width > 0 {
		c.structure(t)
		return nil
	}
	for _, x := range t.Indexes {
		kind := "index"
		if x.Unique {
			kind = "unique index"
		}
		fmt.Fprintf(c.Out, "\n%s %s (%s)", kind, escape.Visible(x.Name), escape.Visible(strings.Join(x.Columns, ", ")))
	}
	for _, k := range t.ForeignKeys {
		fmt.Fprintf(c.Out, "\n%s (%s) points to %s (%s)", escape.Visible(k.Name), escape.Visible(strings.Join(k.Columns, ", ")),
			escape.Visible(k.Table), escape.Visible(strings.Join(k.References, ", ")))
	}
	if len(t.Indexes)+len(t.ForeignKeys) > 0 {
		fmt.Fprintln(c.Out)
	}
	if t.Definition != "" {
		fmt.Fprintf(c.Out, "\n%s\n", escape.Visible(t.Definition))
	}
	if t.Note != "" {
		fmt.Fprintf(c.Out, "\n%s\n", escape.Visible(t.Note))
	}
	return nil
}

// structure is what describe shows under the columns, painted.
func (c *Call) structure(t domain.Table) {
	var all [][2]string
	list := func(names []string) string { return escape.Visible(strings.Join(names, ", ")) }
	for _, x := range t.Indexes {
		kind := "index"
		if x.Unique {
			kind = "unique"
		}
		all = append(all, [2]string{kind, look.Bold(list(x.Columns)) + look.Dim("  "+escape.Visible(x.Name))})
	}
	for _, k := range t.ForeignKeys {
		all = append(all, [2]string{"link", look.Bold(list(k.Columns)) + " → " + look.Bold(escape.Visible(k.Table)) + " (" + list(k.References) + ")" + look.Dim("  "+escape.Visible(k.Name))})
	}
	fmt.Fprint(c.Out, look.Fields(all))
	if t.Definition != "" {
		fmt.Fprint(c.Out, "\n", look.Statement(escape.Visible(t.Definition), c.Width, ""))
	}
	if t.Note != "" {
		fmt.Fprint(c.Out, "\n", look.Warn(escape.Visible(t.Note), c.Width))
	}
}

// statement takes the text from an argument, or from standard input.
func (c *Call) statement(given string) (string, error) {
	if given != "-" {
		return given, nil
	}
	all, err := io.ReadAll(io.LimitReader(c.In, 1<<20))
	return string(all), err
}

func query(ctx context.Context, c *Call) error {
	if _, err := c.format(); err != nil {
		return err
	}
	text, err := c.statement(c.args[1])
	if err != nil {
		return err
	}
	limit := 0
	if c.has("limit") {
		if limit, err = strconv.Atoi(c.flag("limit")); err != nil || limit < 1 {
			return usage{"--limit takes a number above zero"}
		}
	}
	rows, err := client.Call[wire.Rows](ctx, c.agent(), wire.PathQuery, wire.Statement{Connection: c.args[0], Statement: text, Limit: limit})
	if err != nil {
		return err
	}
	return c.rows(rows)
}

func execute(ctx context.Context, c *Call) error {
	if _, err := c.format(); err != nil {
		return err
	}
	text, err := c.statement(c.args[1])
	if err != nil {
		return err
	}
	done, err := client.Call[wire.Execution](ctx, c.agent(), wire.PathExecute, wire.Statement{Connection: c.args[0], Statement: text})
	if err != nil {
		return err
	}
	if done.Request == nil {
		return c.results(done.Results)
	}
	return c.outcome(ctx, *done.Request)
}

func request(ctx context.Context, c *Call) error {
	id, err := c.number()
	if err != nil {
		return err
	}
	r, err := client.Call[wire.Request](ctx, c.agent(), wire.PathRequest, wire.ID{ID: id})
	if err != nil {
		return err
	}
	return c.outcome(ctx, r)
}

func (c *Call) number() (int, error) {
	id, err := strconv.Atoi(c.args[0])
	if err != nil {
		return 0, usage{fmt.Sprintf("%q is not the number of a request", c.args[0])}
	}
	return id, nil
}

// outcome tells where a request stands, after waiting for it if asked.
func (c *Call) outcome(ctx context.Context, r wire.Request) error {
	if c.has("wait") && (r.Status == "pending" || r.Status == "running") {
		if c.Width > 0 {
			c.await(r)
		} else {
			fmt.Fprintf(c.Err, "sinai: request %d waits for approval (sudo sinai approve %d)\n", r.ID, r.ID)
		}
		var err error
		if r, err = c.agent().Wait(ctx, r, 0); err != nil {
			return err
		}
	}
	if c.flag("format") == "json" {
		if err := printJSON(c.Out, r); err != nil {
			return err
		}
	}
	quiet := c.flag("format") == "json"
	switch r.Status {
	case "done":
		if quiet {
			return nil
		}
		return c.results(r.Results)
	case "failed":
		return domain.Errorf(domain.Database, "request %d ran and failed: %s", r.ID, r.Error)
	case "pending", "running":
		if !quiet && c.Width > 0 {
			c.await(r)
			c.busy.Stop()
		} else if !quiet {
			fmt.Fprintf(c.Out, "Request %d is %s: nothing changed yet.\nIt %s. A person approves it with: sudo sinai approve %d\nIt expires at %s.\n",
				r.ID, r.Status, because(r), r.ID, datetime.Local(r.Expires))
		}
		return errPending
	}
	return domain.Errorf(domain.Denied, "request %d was %s: nothing changed", r.ID, r.Status)
}

// await shows a change that waits, and how a person decides.
func (c *Call) await(r wire.Request) {
	c.request(r, nil)
	c.warn("Nothing changed yet: it waits for a person.")
	c.next("Decide it with:", fmt.Sprintf("sudo sinai approve %d", r.ID))
	c.wait("waiting for a person")
}

func because(r wire.Request) string {
	why := "needs approval (" + r.Class
	if r.Reason != "" {
		why += ": " + r.Reason
	}
	return why + ", on " + r.Environment + ")"
}

func requests(ctx context.Context, c *Call) error {
	all, err := client.Call[wire.Requests](ctx, c.agent(), wire.PathRequests, wire.Empty{})
	if err != nil {
		return err
	}
	lines := make([][]string, len(all.Requests))
	for i, r := range all.Requests {
		lines[i] = []string{strconv.Itoa(r.ID), datetime.Local(r.Created), r.Connection, r.Status, r.Statement}
	}
	return c.list(all.Requests, []string{"id", "created", "connection", "status", "statement"}, lines)
}

func export(ctx context.Context, c *Call) (err error) {
	in := wire.Statement{Connection: c.args[0], Statement: c.flag("query")}
	if len(c.args) == 2 {
		in.Table = c.args[1]
	}
	if (in.Table == "") == (in.Statement == "") {
		return usage{"give a table or --query, one of them"}
	}
	out := c.Out
	if path := c.flag("out"); path != "" {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			return domain.Errorf(domain.Conflict, "%s already exists", path)
		} else if err != nil {
			return err
		}
		defer func() {
			err = errors.Join(err, file.Close())
			if err != nil {
				_ = os.Remove(path) // half an export looks like a whole one
			}
		}()
		out = file
	}
	var w tableWriter
	switch c.flag("format") {
	case "", "csv":
		w = newCSV(out)
	case "json":
		w = &jsonWriter{w: out}
	default:
		return usage{"invalid format: csv or json"}
	}
	n := 0
	err = c.agent().Export(ctx, in, func(l wire.Line) error {
		if l.Columns != nil {
			return w.columns(l.Columns)
		}
		n++
		return w.row(l.Row)
	})
	if err == nil {
		err = w.end()
	}
	if err == nil && c.has("out") {
		c.done("%s written to %s", count(n, "row"), c.flag("out"))
	}
	return err
}
