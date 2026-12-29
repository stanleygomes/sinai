package engine

import "github.com/stanleygomes/sinai/internal/domain"

// Keeper is a [domain.Sink] that holds the first rows.
type Keeper struct {
	Rows  domain.Rows
	Limit int
	// Drain lets the rest pass instead of stopping, for statements that must
	// run to their end.
	Drain bool
}

// Columns starts a result.
func (k *Keeper) Columns(c []domain.Column) error {
	k.Rows = domain.Rows{Columns: c, Rows: [][]any{}}
	return nil
}

// Row keeps one row, up to the limit.
func (k *Keeper) Row(cells []any) error {
	if len(k.Rows.Rows) < k.Limit {
		k.Rows.Rows = append(k.Rows.Rows, cells)
		return nil
	}
	k.Rows.Truncated = true
	if k.Drain {
		return nil
	}
	return domain.ErrEnough
}
