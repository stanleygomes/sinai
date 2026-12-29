// Package datetime writes and reads dates and durations.
package datetime

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Stamp writes an instant in UTC with milliseconds (RFC 3339).
func Stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// Local writes an instant for people, in the zone of the machine.
func Local(t time.Time) string { return t.Local().Format("2006-01-02 15:04:05") }

// Month names the month of an instant ("2026-12"), in UTC.
func Month(t time.Time) string { return t.UTC().Format("2006-01") }

// Cell writes a date read from a database: only the date when there is no
// time, and no zone when the column has none.
func Cell(t time.Time, zoned bool) string {
	switch {
	case zoned:
		return t.Format(time.RFC3339Nano)
	case t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 && t.Nanosecond() == 0:
		return t.Format(time.DateOnly)
	default:
		return t.Format("2006-01-02T15:04:05.999999999")
	}
}

// Since reads how far back to look: "30m", "2h", "7d", or a date.
func Since(text string, now time.Time) (time.Time, error) {
	if days, ok := strings.CutSuffix(text, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n >= 0 {
			return now.AddDate(0, 0, -n), nil
		}
	}
	if d, err := time.ParseDuration(text); err == nil && d >= 0 {
		return now.Add(-d), nil
	}
	if t, err := time.ParseInLocation(time.DateOnly, text, time.Local); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("invalid time %q: use 30m, 2h, 7d or 2026-12-31", text)
}
