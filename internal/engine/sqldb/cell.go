package sqldb

import (
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/stanleygomes/sinai/internal/kit/datetime"
)

// cell turns a value of a driver into one of the types of [domain.Rows].
func (s *Session) cell(column *sql.ColumnType, v any) any {
	if s.f.Cell != nil {
		if out, ok := s.f.Cell(column, v); ok {
			return out
		}
	}
	return Plain(strings.ToUpper(column.DatabaseTypeName()), v)
}

// Plain is the common conversion. Decimals and dates stay text, so nothing
// is rounded.
func Plain(typeName string, v any) any {
	switch v := v.(type) {
	case nil, bool, int64, uint64:
		return v
	case int:
		return int64(v)
	case int32:
		return int64(v)
	case int16:
		return int64(v)
	case float32:
		return float(float64(v))
	case float64:
		return float(v)
	case time.Time:
		zoned := strings.Contains(typeName, "TZ") || strings.Contains(typeName, "OFFSET") || strings.Contains(typeName, "ZONE")
		return datetime.Cell(v, zoned)
	case []byte:
		return bytes(typeName, v)
	case string:
		return textual(typeName, v)
	}
	return fmt.Sprint(v)
}

// float: JSON has no NaN and no infinity.
func float(f float64) any {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return fmt.Sprint(f)
	}
	return f
}

func bytes(typeName string, v []byte) any {
	for _, binary := range []string{"BLOB", "BINARY", "BYTEA", "IMAGE", "RAW", "BIT", "GEOMETRY", "TIMESTAMP_ROWVERSION"} {
		if strings.Contains(typeName, binary) {
			return "0x" + hex.EncodeToString(v)
		}
	}
	if !utf8.Valid(v) {
		return "0x" + hex.EncodeToString(v)
	}
	return textual(typeName, string(v))
}

func textual(typeName, v string) any {
	if strings.HasPrefix(typeName, "JSON") && json.Valid([]byte(v)) {
		return json.RawMessage(v)
	}
	return v
}
