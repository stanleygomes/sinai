package domain

// Column describes a column of a result or of a table.
type Column struct {
	Name       string `json:"name"`
	Type       string `json:"type,omitempty"`
	Nullable   bool   `json:"nullable,omitempty"`
	PrimaryKey bool   `json:"primary_key,omitempty"`
}

// Rows is a result with columns. A cell is nil, bool, int64, uint64,
// float64, string (also exact decimals and dates) or json.RawMessage.
type Rows struct {
	Columns []Column `json:"columns"`
	Rows    [][]any  `json:"rows"`
	// Truncated tells that there was more than the limit.
	Truncated bool `json:"truncated"`
}

// Result is what one statement gave: rows, or how many it touched.
type Result struct {
	Rows     *Rows  `json:"result,omitempty"`
	Affected *int64 `json:"affected,omitempty"`
}

// Object is something with rows: a table, a view, a collection, a key.
type Object struct {
	Schema string `json:"schema,omitempty"`
	Name   string `json:"name"`
	Type   string `json:"type"`
}

// Index is an index of a table.
type Index struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique"`
}

// ForeignKey is a link from a table to another.
type ForeignKey struct {
	Name       string   `json:"name"`
	Columns    []string `json:"columns"`
	Table      string   `json:"references"`
	References []string `json:"references_columns"`
}

// Table is how a table is made.
type Table struct {
	Object
	Columns     []Column     `json:"columns"`
	Indexes     []Index      `json:"indexes,omitempty"`
	ForeignKeys []ForeignKey `json:"foreign_keys,omitempty"`
	// Definition is the CREATE statement, when the server writes it.
	Definition string `json:"definition,omitempty"`
	// Note says what the reader must know ("fields seen in 100 documents").
	Note string `json:"note,omitempty"`
}
