package datetime

import (
	"testing"
	"time"
)

func TestSince(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	for text, want := range map[string]time.Time{
		"30m": now.Add(-30 * time.Minute), "2h": now.Add(-2 * time.Hour), "7d": now.AddDate(0, 0, -7),
	} {
		if got, err := Since(text, now); err != nil || !got.Equal(want) {
			t.Errorf("%s: %v %v", text, got, err)
		}
	}
	for _, bad := range []string{"", "x", "-1h", "2026-13-01"} {
		if _, err := Since(bad, now); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestCell(t *testing.T) {
	day := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	if got := Cell(day, false); got != "2026-01-02" {
		t.Error(got)
	}
	if got := Cell(day.Add(3*time.Hour+5*time.Millisecond), false); got != "2026-01-02T03:00:00.005" {
		t.Error(got)
	}
	if got := Cell(day, true); got != "2026-01-02T00:00:00Z" {
		t.Error(got)
	}
}
