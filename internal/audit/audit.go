// Package audit keeps the history of everything asked of Sinai: one JSON
// line per event, one file per month. Nothing here deletes a line.
package audit

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/stanleygomes/sinai/internal/core"
	"github.com/stanleygomes/sinai/internal/disk"
	"github.com/stanleygomes/sinai/internal/kit/datetime"
)

// Log is the folder of the files.
type Log struct {
	mu    sync.Mutex
	dir   string
	month string
	file  *os.File
}

// Open prepares the folder.
func Open(dir string) (*Log, error) {
	if err := disk.Folder(dir); err != nil {
		return nil, err
	}
	return &Log{dir: dir}, nil
}

func (l *Log) path(month string) string { return filepath.Join(l.dir, "audit-"+month+".jsonl") }

// Record adds a line. A change that is about to run reaches the disk before
// it goes on.
func (l *Log) Record(e core.Event) error {
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if month := datetime.Month(e.Time); l.file == nil || month != l.month {
		file, err := disk.Append(l.path(month))
		if err != nil {
			return err
		}
		if l.file != nil {
			_ = l.file.Close()
		}
		l.file, l.month = file, month
	}
	if _, err := l.file.Write(append(line, '\n')); err != nil {
		return err
	}
	if e.Outcome == core.Started {
		return l.file.Sync()
	}
	return nil
}

// Filter chooses events; an empty field takes all.
type Filter struct {
	After      time.Time `json:"after"`
	Connection string    `json:"connection"`
	User       string    `json:"user"`
	Via        string    `json:"via"`
	Action     string    `json:"action"`
	Outcome    string    `json:"outcome"`
	Text       string    `json:"text"`
	Request    int       `json:"request"`
	Limit      int       `json:"limit"`
}

func (f Filter) takes(e core.Event) bool {
	is := func(want, got string) bool { return want == "" || want == got }
	return e.Time.After(f.After) && is(f.Connection, e.Connection) && is(f.User, e.User) && is(f.Via, e.Via) &&
		is(f.Action, e.Action) && is(f.Outcome, e.Outcome) && (f.Request == 0 || f.Request == e.Request) &&
		(f.Text == "" || strings.Contains(strings.ToLower(e.Statement+" "+e.Error+" "+e.Detail), strings.ToLower(f.Text)))
}

// Search gives the last events that match, the oldest first.
func (l *Log) Search(f Filter) ([]core.Event, error) {
	files, err := filepath.Glob(l.path("*"))
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	var out []core.Event
	for _, path := range slices.Backward(files) {
		if !f.After.IsZero() && path < l.path(datetime.Month(f.After)) {
			break
		}
		found, err := search(path, f)
		if err != nil {
			return nil, err
		}
		out = append(found, out...)
		if f.Limit > 0 && len(out) >= f.Limit {
			return out[len(out)-f.Limit:], nil
		}
	}
	return out, nil
}

func search(path string, f Filter) ([]core.Event, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	var out []core.Event
	lines := bufio.NewReader(file)
	for {
		line, err := lines.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return out, nil // a last line cut by a crash is not an event
		}
		if err != nil {
			return nil, err
		}
		var e core.Event
		if json.Unmarshal(line, &e) != nil || !f.takes(e) {
			continue
		}
		out = append(out, e)
		if f.Limit > 0 && len(out) > 2*f.Limit {
			out = slices.Clone(out[len(out)-f.Limit:])
		}
	}
}
