package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/stanleygomes/sinai/internal/api/client"
	"github.com/stanleygomes/sinai/internal/api/wire"
	"github.com/stanleygomes/sinai/internal/audit"
	"github.com/stanleygomes/sinai/internal/core"
	"github.com/stanleygomes/sinai/internal/kit/datetime"
	"github.com/stanleygomes/sinai/internal/kit/escape"
	"github.com/stanleygomes/sinai/internal/kit/text"
)

type events struct {
	Events []core.Event `json:"events"`
}

func history(ctx context.Context, c *Call) error {
	f := audit.Filter{
		Connection: c.flag("connection"), User: c.flag("user"), Via: c.flag("via"),
		Outcome: c.flag("outcome"), Text: c.flag("search"), Limit: 50,
	}
	var err error
	if c.has("since") {
		if f.After, err = datetime.Since(c.flag("since"), time.Now()); err != nil {
			return usage{err.Error()}
		}
		f.Limit = 0
	}
	for name, to := range map[string]*int{"limit": &f.Limit, "request": &f.Request} {
		if !c.has(name) {
			continue
		}
		if *to, err = strconv.Atoi(c.flag(name)); err != nil || *to < 0 {
			return usage{"--" + name + " takes a number"}
		}
	}
	show := c.brief
	switch {
	case c.flag("format") == "json":
		show = c.eventLines
	case c.has("full"):
		show = c.full
	}
	for {
		found, err := client.Call[events](ctx, c.admin(), wire.PathAdminLog, f)
		if err != nil {
			return err
		}
		if err := show(found.Events); err != nil || !c.has("follow") {
			return err
		}
		if n := len(found.Events); n > 0 {
			f.After = found.Events[n-1].Time
		}
		f.Limit = 0
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}

func (c *Call) eventLines(all []core.Event) error {
	for _, e := range all {
		if err := wire.Write(c.Out, e); err != nil {
			return err
		}
	}
	return nil
}

func ending(e core.Event) string {
	out := e.Outcome
	if e.Request != 0 {
		out += fmt.Sprintf(" #%d", e.Request)
	}
	if e.Rows != nil {
		out += ", " + count(*e.Rows, "row")
	}
	return out
}

func what(e core.Event) string {
	s := e.Statement
	if s == "" {
		s = e.Detail
	}
	if e.Error != "" {
		s += " [" + e.Error + "]"
	}
	return s
}

// brief prints one line per event, with fixed widths: more may come.
func (c *Call) brief(all []core.Event) error {
	for _, e := range all {
		who := e.User
		if e.Via != "" {
			who += "/" + e.Via
		}
		_, err := fmt.Fprintf(c.Out, "%s  %-14s  %-16s  %-12s  %-16s  %s\n", datetime.Local(e.Time), text.Cut(who, 14), e.Action,
			text.Cut(e.Connection, 12), ending(e), text.Cut(escape.Visible(text.OneLine(what(e))), 100))
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *Call) full(all []core.Event) error {
	for _, e := range all {
		raw, err := json.Marshal(e)
		if err != nil {
			return err
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			return err
		}
		fmt.Fprintf(c.Out, "%s  %s  %s\n", datetime.Local(e.Time), e.Action, ending(e))
		for _, name := range []string{"user", "login", "program", "via", "connection", "environment", "class", "detail", "error", "ms"} {
			if v, ok := fields[name]; ok {
				fmt.Fprintf(c.Out, "  %-12s %s\n", name, escape.Visible(fmt.Sprint(v)))
			}
		}
		if e.Statement != "" {
			fmt.Fprintf(c.Out, "  statement\n    %s\n", strings.ReplaceAll(escape.Visible(e.Statement), "\n", "\n    "))
		}
		fmt.Fprintln(c.Out)
	}
	return nil
}
