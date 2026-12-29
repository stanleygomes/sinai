package audit

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stanleygomes/sinai/internal/core"
)

func TestSearchAcrossMonths(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "log")
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC)
	for i, outcome := range []string{core.Done, core.Denied, core.Started, core.Done} {
		e := core.Event{Time: start.Add(time.Duration(i) * time.Hour), Outcome: outcome, Connection: "shop", Statement: "SELECT " + outcome}
		if err := l.Record(e); err != nil {
			t.Fatal(err)
		}
	}
	if files, _ := os.ReadDir(dir); len(files) != 2 {
		t.Errorf("%d files, want one per month", len(files))
	}
	for name, c := range map[string]struct {
		f    Filter
		want int
	}{
		"all": {Filter{}, 4}, "denied": {Filter{Outcome: core.Denied}, 1}, "limit": {Filter{Limit: 3}, 3},
		"after": {Filter{After: start.Add(time.Hour)}, 2}, "text": {Filter{Text: "select done"}, 2}, "other": {Filter{Connection: "x"}, 0},
	} {
		got, err := l.Search(c.f)
		if err != nil || len(got) != c.want {
			t.Errorf("%s: %d events, want %d (%v)", name, len(got), c.want, err)
		}
	}
	last, _ := l.Search(Filter{Limit: 1})
	if len(last) != 1 || !last[0].Time.Equal(start.Add(3*time.Hour)) {
		t.Errorf("the last one is %+v", last)
	}
}
