package run

import (
	"encoding/json"

	"github.com/stanleygomes/sinai/internal/domain"
)

// keeper holds the first rows of a query, up to a number and a size.
type keeper struct {
	rows  domain.Rows
	limit int
	bytes int
}

func (k *keeper) total() int64 { return int64(len(k.rows.Rows)) }

func (k *keeper) Columns(columns []domain.Column) error {
	k.rows = domain.Rows{Columns: columns, Rows: [][]any{}}
	return nil
}

func (k *keeper) Row(cells []any) error {
	k.bytes -= size(cells)
	if len(k.rows.Rows) >= k.limit || k.bytes < 0 {
		k.rows.Truncated = true
		return domain.ErrEnough
	}
	k.rows.Rows = append(k.rows.Rows, cells)
	return nil
}

func size(cells []any) int {
	n := 0
	for _, c := range cells {
		switch c := c.(type) {
		case string:
			n += len(c)
		case json.RawMessage:
			n += len(c)
		default:
			n += 8
		}
	}
	return n
}

// counter counts the rows that pass to another sink.
type counter struct {
	sink domain.Sink
	n    int64
}

func (c *counter) total() int64 { return c.n }

func (c *counter) Columns(columns []domain.Column) error { return c.sink.Columns(columns) }

func (c *counter) Row(cells []any) error {
	c.n++
	return c.sink.Row(cells)
}
