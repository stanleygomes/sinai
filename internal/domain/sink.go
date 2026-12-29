package domain

import "errors"

// Sink takes the rows of a result as they arrive.
type Sink interface {
	// Columns comes once, before the rows.
	Columns(columns []Column) error
	// Row takes one row; [ErrEnough] stops the reading without a failure.
	Row(cells []any) error
}

// ErrEnough is what a [Sink] answers when it wants no more rows.
var ErrEnough = errors.New("enough rows")
