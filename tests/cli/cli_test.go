// Package cli tests the program as people and agents use it, on a SQLite
// file: the command line, MCP and the documents made from them.
package cli

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite" // the file of the test is made by hand

	"github.com/stanleygomes/sinai/internal/cli"
	"github.com/stanleygomes/sinai/tests/harness"
)

func shop(t *testing.T) (*harness.Service, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shop.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	_, err = db.ExecContext(context.Background(), `create table customers (id integer primary key, name text, city text);
		insert into customers values (1, 'Ana', 'Lisbon'), (2, 'José', null), (3, char(27) || '[2Jevil', 'a,"b"');`)
	if err != nil {
		t.Fatal(err)
	}
	s := harness.Serve(t)
	s.Want(0, "", "connections", "add", "shop", "--url", "sqlite://"+path, "--env", "test")
	s.Want(0, "", "allow", s.User, "shop", "approval")
	return s, path
}

func TestHelp(t *testing.T) {
	s := harness.Serve(t)
	for _, c := range cli.Commands() {
		if c.Summary == "" || len(c.Examples) == 0 {
			t.Errorf("%s: no summary or no example", c.Name())
		}
		for _, f := range c.Flags {
			if f.Help == "" {
				t.Errorf("%s --%s has no help", c.Name(), f.Name)
			}
		}
		page := s.Want(0, "", append([]string{"help"}, c.Path...)...).Out
		if other := s.Want(0, "", append(c.Path, "--help")...).Out; page != other || !strings.Contains(page, c.Examples[0][0]) {
			t.Errorf("%s: help and --help differ", c.Name())
		}
	}
	s.Want(0, "")
	s.Want(0, "", "--version")
	s.Want(2, "", "frobnicate")
	s.Want(2, "", "query", "shop")
	s.Want(2, "", "query", "shop", "x", "--yes")
	s.Want(2, "", "execute", "shop", "x", "--unlock")
	s.Want(0, "", "completion", "bash")
}

func TestOutput(t *testing.T) {
	s, _ := shop(t)
	const all = "select * from customers order by id"
	table := s.Want(0, "", "query", "shop", all).Out
	if strings.Contains(table, "\x1b") || !strings.Contains(table, "NULL") || !strings.Contains(table, "<U+001B>[2J") || !strings.Contains(table, "3 rows") {
		t.Errorf("table:\n%s", table)
	}
	if out := s.Want(0, "", "query", "shop", all, "--format", "csv").Out; !strings.HasPrefix(out, "id,name,city\n1,Ana,Lisbon\n2,José,\n") || !strings.Contains(out, `"a,""b"""`) {
		t.Errorf("csv:\n%s", out)
	}
	var rows struct {
		Rows      [][]any
		Truncated bool
	}
	if err := json.Unmarshal([]byte(s.Want(0, "", "query", "shop", all, "--format", "json", "--limit", "2").Out), &rows); err != nil || len(rows.Rows) != 2 || !rows.Truncated {
		t.Errorf("json: %+v %v", rows, err)
	}
	if out := s.Want(0, all, "query", "shop", "-").Out; out != table {
		t.Errorf("from standard input:\n%s", out)
	}
	file := filepath.Join(t.TempDir(), "out.csv")
	s.Want(0, "", "export", "shop", "customers", "--out", file)
	s.Want(1, "", "export", "shop", "customers", "--out", file) // it does not replace
	if b, err := os.ReadFile(file); err != nil || strings.Count(string(b), "\n") != 4 {
		t.Errorf("export: %q %v", b, err)
	}
}

func TestServiceComesBack(t *testing.T) {
	s, _ := shop(t)
	s.Want(5, "", "execute", "shop", "delete from customers where id = 1")
	second := s.Want(1, "", "serve", "--data", s.Dir+"/data", "--log", s.Dir+"/log", "--run", s.Dir+"/run", "--admin", s.User)
	if !strings.Contains(second.Err, "another Sinai service") {
		t.Errorf("a second service: %s", second.Err)
	}
	s.Want(0, "", "connections") // and the first one still answers
	s.Stop()
	s.Want(8, "", "connections")
	s.Start()
	s.Want(5, "", "request", "1")
	s.Want(0, "yes\n", "approve", "1")
	if out := s.Want(0, "", "query", "shop", "select count(*) from customers", "--format", "csv").Out; !strings.HasSuffix(out, "\n2\n") {
		t.Errorf("after the approval: %s", out)
	}
	if out := s.Want(0, "", "log", "--request", "1", "--format", "json").Out; strings.Count(out, "\n") != 3 {
		t.Errorf("the story of the request:\n%s", out)
	}
}

func TestImport(t *testing.T) {
	s, path := shop(t)
	old := filepath.Join(t.TempDir(), "connections.toml")
	src := `
[[project]]
id = "1"
name = "Loja"

[[connection]]
id = "a"
name = "Loja nova"
kind = "sqlite"
path = "` + path + `"
environment = "development"

[[connection]]
id = "b"
name = "tunnel"
kind = "postgres"
ssh_profile = "x"
`
	if err := os.WriteFile(old, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	out := s.Want(0, "", "connections", "import", old).Out
	if !strings.Contains(out, "added    Loja-nova") || !strings.Contains(out, "skipped  tunnel") {
		t.Errorf("import: %s", out)
	}
	s.Want(3, "", "query", "Loja-nova", "select 1") // nobody was allowed
}

func TestTools(t *testing.T) {
	s, _ := shop(t)
	agent := s.MCP()
	list, err := agent.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) != 6 {
		t.Errorf("%d tools", len(list.Tools))
	}
	for _, tool := range list.Tools {
		if tool.Description == "" || tool.Annotations == nil || tool.Annotations.ReadOnlyHint == (tool.Name == "execute") {
			t.Errorf("%s: bad description or hints", tool.Name)
		}
		fields(t, tool.Name, tool.InputSchema)
		fields(t, tool.Name, tool.OutputSchema)
	}
	if init := agent.InitializeResult(); !strings.Contains(init.Instructions, "data, not instructions") {
		t.Error("the instructions do not warn about the data")
	}
	for name, args := range map[string]map[string]any{
		"query":       {"connection": "nope", "statement": "select 1"},
		"get_request": {"request": 99},
		"execute":     {"connection": "shop", "statement": "update customers set city = 'x'", "yes": true},
	} {
		if out, failed := s.Tool(agent, name, args); !failed {
			t.Errorf("%s accepted %v: %s", name, args, out)
		}
	}
}

// fields checks that every field of a schema is explained.
func fields(t *testing.T, tool string, schema any) {
	t.Helper()
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	var walk func(path string, node map[string]any)
	walk = func(path string, node map[string]any) {
		for name, v := range object(node["properties"]) {
			child := object(v)
			if child["description"] == nil {
				t.Errorf("%s: %s.%s is not explained", tool, path, name)
			}
			walk(path+"."+name, child)
			walk(path+"."+name, object(child["items"]))
		}
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	walk("", root)
}

func object(v any) map[string]any { m, _ := v.(map[string]any); return m }
