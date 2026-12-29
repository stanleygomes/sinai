package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/stanleygomes/sinai/internal/cli"
)

// TestDocs fails when a document is not what the program says today. With
// WRITE_DOCS=1 (make docs) it writes them.
func TestDocs(t *testing.T) {
	for name, want := range map[string]string{"CLI.md": cli.Markdown(), "MCP.md": tools(t)} {
		path := filepath.Join("..", "..", "docs", name)
		if os.Getenv("WRITE_DOCS") != "" {
			if err := os.WriteFile(path, []byte(want), 0o644); err != nil { //nolint:gosec // a document of the repository
				t.Fatal(err)
			}
			continue
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("docs/%s is old: make docs", name)
		}
	}
}

// examples has a call of each tool, run for real.
var examples = []struct {
	tool string
	args string
}{
	{"list_connections", `{}`},
	{"list_tables", `{"connection": "shop"}`},
	{"describe_table", `{"connection": "shop", "table": "customers"}`},
	{"query", `{"connection": "shop", "statement": "select id, city from customers where id < 3"}`},
	{"execute", `{"connection": "shop", "statement": "update customers set city = 'Porto' where id = 2"}`},
	{"get_request", `{"request": 1}`},
}

func tools(t *testing.T) string {
	t.Helper()
	s, path := shop(t)
	agent := s.MCP()
	list, err := agent.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("# MCP\n\n<!-- Written by `make docs` from the tools themselves. Do not edit. -->\n\n")
	b.WriteString("`sinai mcp` speaks the [Model Context Protocol](https://modelcontextprotocol.io) on standard input and output. The agent starts it:\n\n")
	b.WriteString("```sh\nclaude mcp add --scope user sinai -- sinai mcp   # Claude Code\ncodex mcp add sinai -- sinai mcp                 # Codex\n```\n\n")
	b.WriteString("Any other client takes this:\n\n```json\n{\"mcpServers\": {\"sinai\": {\"command\": \"sinai\", \"args\": [\"mcp\"]}}}\n```\n\n")
	b.WriteString("It has the same rules as the command line, because neither has any: both ask the service. No tool takes or shows a password, a host or a login, and none approves a change.\n\n")
	b.WriteString("## What the agent reads first\n\n")
	for line := range strings.Lines(agent.InitializeResult().Instructions) {
		b.WriteString("> " + strings.TrimSpace(line) + "\n>\n")
	}
	b.WriteString("\n## Tools\n")
	for _, e := range examples {
		at := slices.IndexFunc(list.Tools, func(x *mcp.Tool) bool { return x.Name == e.tool })
		tool := list.Tools[at]
		fmt.Fprintf(&b, "\n### %s\n\n%s\n", tool.Name, tool.Description)
		table(&b, "Takes", tool.InputSchema)
		table(&b, "Gives", tool.OutputSchema)
		var args map[string]any
		if err := json.Unmarshal([]byte(e.args), &args); err != nil {
			t.Fatal(err)
		}
		out, failed := s.Tool(agent, e.tool, args)
		if failed {
			t.Fatalf("%s: %s", e.tool, out)
		}
		fmt.Fprintf(&b, "\n```jsonc\n// %s\n%s\n```\n", e.args, still(out, path))
	}
	b.WriteString("\n## Errors\n\nA call that fails comes back with `isError` and one sentence that says what to do. Nothing in it shows a password, a host or a login.\n\n```text\n")
	for _, statement := range []string{"delete from customers", "select nope from customers"} {
		out, _ := s.Tool(agent, "query", map[string]any{"connection": "shop", "statement": statement})
		b.WriteString(out + "\n")
	}
	out, _ := s.Tool(agent, "query", map[string]any{"connection": "payroll", "statement": "select 1"})
	b.WriteString(out + "\n```\n")
	return b.String()
}

// still takes out what changes from one run to the next.
func still(out, path string) string {
	var v map[string]any
	if json.Unmarshal([]byte(out), &v) != nil {
		return out
	}
	if v["expires"] != nil {
		v["expires"] = "2027-01-15T12:15:00Z"
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	_ = e.Encode(v)
	return strings.ReplaceAll(strings.TrimSpace(b.String()), path, "/srv/shop.db")
}

func table(b *strings.Builder, title string, schema any) {
	raw, _ := json.Marshal(schema)
	var root map[string]any
	_ = json.Unmarshal(raw, &root)
	if len(object(root["properties"])) == 0 {
		return
	}
	fmt.Fprintf(b, "\n| %s | | |\n| --- | --- | --- |\n", title)
	required, _ := root["required"].([]any)
	lines(b, "", root, required)
}

func lines(b *strings.Builder, prefix string, node map[string]any, required []any) {
	all := object(node["properties"])
	names := make([]string, 0, len(all))
	for n := range all {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		p := object(all[n])
		kind := fmt.Sprint(p["type"])
		if list, ok := p["type"].([]any); ok {
			for _, k := range list {
				if k != "null" {
					kind = fmt.Sprint(k)
				}
			}
		}
		optional := ""
		if !slices.Contains(required, any(n)) {
			optional = ", optional"
		}
		fmt.Fprintf(b, "| `%s%s` | %s%s | %s |\n", prefix, n, kind, optional, p["description"])
		child := p
		if items := object(p["items"]); items != nil {
			child = items
		}
		inner, _ := child["required"].([]any)
		lines(b, prefix+n+".", child, inner)
	}
}
