package cli

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/stanleygomes/sinai/internal/api/wire"
	"github.com/stanleygomes/sinai/internal/cli/look"
	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/kit/escape"
	"github.com/stanleygomes/sinai/internal/kit/text"
)

const cellWidth = 80

// painted are the columns with words of Sinai, not of a database.
var painted = []string{"environment", "access", "status", "class"}

func (c *Call) format() (string, error) {
	f := c.flag("format")
	switch f {
	case "":
		return "table", nil
	case "table", "json", "csv":
		return f, nil
	}
	return "", usage{fmt.Sprintf("invalid format %q: table, json or csv", f)}
}

// list prints lines under a header, or v as JSON.
func (c *Call) list(v any, header []string, lines [][]string) error {
	format, err := c.format()
	if err != nil {
		return err
	}
	switch format {
	case "json":
		return printJSON(c.Out, v)
	case "csv":
		w := csv.NewWriter(c.Out)
		_ = w.Write(header)
		_ = w.WriteAll(lines)
		return w.Error()
	}
	for _, l := range lines {
		for i := range l {
			l[i] = text.Cut(escape.Visible(text.OneLine(l[i])), cellWidth)
			if c.Width > 0 && slices.Contains(painted, header[i]) {
				l[i] = look.Word(l[i])
			}
		}
	}
	if c.Width > 0 {
		_, err = fmt.Fprint(c.Out, look.Table(header, lines, nil, c.Width))
		return err
	}
	for i := range header {
		header[i] = strings.ToUpper(header[i])
	}
	_, err = fmt.Fprint(c.Out, text.Table(header, lines, nil))
	return err
}

func printJSON(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

// plain is a cell as text; null comes apart.
func plain(raw json.RawMessage) (value string, null bool) {
	if string(raw) == "null" || raw == nil {
		return "", true
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, false
	}
	return string(raw), false
}

func (c *Call) rows(r wire.Rows) error {
	format, err := c.format()
	if err != nil {
		return err
	}
	switch format {
	case "json":
		return printJSON(c.Out, r)
	case "csv":
		w := newCSV(c.Out)
		_ = w.columns(r.Columns)
		for _, row := range r.Rows {
			_ = w.row(row)
		}
		if r.Truncated {
			fmt.Fprintf(c.Err, "sinai: only the first %d rows\n", len(r.Rows))
		}
		return w.end()
	}
	if c.Width > 0 && len(r.Columns) == 1 && r.Columns[0].Name == "document" && r.Columns[0].Type == "json" {
		return c.documents(r)
	}
	header, right := make([]string, len(r.Columns)), map[int]bool{}
	for i, col := range r.Columns {
		header[i], right[i] = text.Cut(escape.Visible(col.Name), cellWidth), len(r.Rows) > 0
	}
	lines := c.cells(r, right)
	if c.Width > 0 {
		if len(lines) > 0 {
			fmt.Fprint(c.Out, look.Table(header, lines, right, c.Width))
		}
		return c.total(r)
	}
	more := ""
	if r.Truncated {
		more = ", and there are more"
	}
	_, err = fmt.Fprintf(c.Out, "%s%s%s\n", text.Table(header, lines, right), count(len(r.Rows), "row"), more)
	return err
}

// cells are the values as text, and tells in right which columns are not
// numbers.
func (c *Call) cells(r wire.Rows, right map[int]bool) [][]string {
	lines := make([][]string, len(r.Rows))
	alone := len(r.Columns) == 1 && len(r.Rows) == 1 // a single value is shown whole
	for n, row := range r.Rows {
		lines[n] = make([]string, len(row))
		for i, cell := range row {
			value, null := plain(cell)
			if null {
				lines[n][i] = "NULL"
				if c.Width > 0 {
					lines[n][i] = look.Dim("NULL")
				}
				continue
			}
			if !strings.ContainsAny(string(cell[:1]), "-0123456789") {
				right[i] = false
			}
			if !alone {
				value = text.Cut(text.OneLine(value), cellWidth)
			}
			lines[n][i] = escape.Visible(value)
		}
	}
	return lines
}

// total closes a result: how many rows, and how long it took.
func (c *Call) total(r wire.Rows) error {
	out := "  " + look.Bold(count(len(r.Rows), "row"))
	if r.Truncated {
		out += ", and there are more"
	}
	_, err := fmt.Fprintln(c.Out, out+look.Dim(" · "+c.took()))
	return err
}

func (c *Call) took() string {
	d := time.Since(c.began)
	if d < time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1f s", d.Seconds())
}

// documents shows JSON documents one after another.
func (c *Call) documents(r wire.Rows) error {
	all := make([]string, len(r.Rows))
	for i, row := range r.Rows {
		var b bytes.Buffer
		if err := json.Indent(&b, row[0], "", "  "); err != nil {
			return err
		}
		all[i] = escape.Visible(b.String())
	}
	fmt.Fprint(c.Out, look.Documents(all, c.Width))
	return c.total(r)
}

func count[N int | int64](n N, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func (c *Call) results(all []wire.Result) error {
	if f, err := c.format(); err != nil || f == "json" {
		if err != nil {
			return err
		}
		return printJSON(c.Out, map[string]any{"status": "done", "results": all})
	}
	for _, r := range all {
		switch {
		case r.Rows != nil:
			if err := c.rows(*r.Rows); err != nil {
				return err
			}
		case r.Affected != nil:
			c.done("done, %s", count(*r.Affected, "row"))
		default:
			c.done("done")
		}
	}
	return nil
}

// tableWriter writes an export: rows arrive one at a time.
type tableWriter interface {
	columns(all []domain.Column) error
	row(cells []json.RawMessage) error
	end() error
}

type csvWriter struct{ w *csv.Writer }

func newCSV(w io.Writer) *csvWriter { return &csvWriter{w: csv.NewWriter(w)} }

func (c *csvWriter) columns(all []domain.Column) error {
	names := make([]string, len(all))
	for i, col := range all {
		names[i] = col.Name
	}
	return c.w.Write(names)
}

func (c *csvWriter) row(cells []json.RawMessage) error {
	out := make([]string, len(cells))
	for i, cell := range cells {
		out[i], _ = plain(cell)
	}
	return c.w.Write(out)
}

func (c *csvWriter) end() error {
	c.w.Flush()
	return c.w.Error()
}

// jsonWriter writes a list with one object per row. A single column of
// documents gives the documents themselves.
type jsonWriter struct {
	w       io.Writer
	names   []json.RawMessage
	started bool
	bare    bool
}

func (j *jsonWriter) columns(all []domain.Column) error {
	for _, col := range all {
		name, err := json.Marshal(col.Name)
		if err != nil {
			return err
		}
		j.names = append(j.names, name)
	}
	j.bare = len(all) == 1 && all[0].Name == "document" && all[0].Type == "json"
	_, err := io.WriteString(j.w, "[")
	return err
}

func (j *jsonWriter) row(cells []json.RawMessage) error {
	var b strings.Builder
	if j.started {
		b.WriteByte(',')
	}
	j.started = true
	b.WriteString("\n  ")
	if j.bare {
		b.Write(cells[0])
	} else {
		b.WriteByte('{')
		for i, cell := range cells {
			if i > 0 {
				b.WriteString(", ")
			}
			b.Write(j.names[i])
			b.WriteString(": ")
			b.Write(cell)
		}
		b.WriteByte('}')
	}
	_, err := io.WriteString(j.w, b.String())
	return err
}

func (j *jsonWriter) end() error {
	_, err := io.WriteString(j.w, "\n]\n")
	return err
}
