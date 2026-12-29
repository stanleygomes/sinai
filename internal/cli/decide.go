package cli

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stanleygomes/sinai/internal/api/client"
	"github.com/stanleygomes/sinai/internal/api/wire"
	"github.com/stanleygomes/sinai/internal/cli/look"
	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/kit/datetime"
	"github.com/stanleygomes/sinai/internal/kit/escape"
)

func (c *Call) waiting(ctx context.Context) ([]wire.Request, error) {
	all, err := client.Call[wire.Requests](ctx, c.admin(), wire.PathAdminPending, wire.Empty{})
	return all.Requests, err
}

func (c *Call) nothingWaits() error {
	c.done("Nothing waits for you.")
	return nil
}

func pending(ctx context.Context, c *Call) error {
	all, err := c.waiting(ctx)
	if err != nil {
		return err
	}
	if len(all) == 0 && !c.has("format") {
		return c.nothingWaits()
	}
	if c.Width > 0 && !c.has("format") {
		for _, r := range all {
			c.card(r)
		}
		c.next("Decide one by one:", "sudo sinai approve")
		return nil
	}
	lines := make([][]string, len(all))
	for i, r := range all {
		lines[i] = []string{strconv.Itoa(r.ID), r.User, r.Connection, r.Environment, r.Class, datetime.Local(r.Expires), r.Statement}
	}
	return c.list(all, []string{"id", "user", "connection", "environment", "class", "expires", "statement"}, lines)
}

func approve(ctx context.Context, c *Call) error {
	if len(c.args) == 0 {
		return c.oneByOne(ctx)
	}
	id, err := c.number()
	if err != nil {
		return err
	}
	r, err := client.Call[wire.Request](ctx, c.admin(), wire.PathAdminRequest, wire.ID{ID: id})
	if err != nil {
		return err
	}
	if r.Status != "pending" {
		return domain.Errorf(domain.Conflict, "request %d is %s, it no longer waits", id, r.Status)
	}
	c.show(r)
	if c.ask("Run it? Type yes: ") != "yes" {
		if c.Width > 0 {
			c.warn("Not run. It still waits.")
			c.next("To refuse it:", fmt.Sprintf("sudo sinai reject %d", id))
			return nil
		}
		_, err := fmt.Fprintf(c.Out, "Not run. It still waits; to refuse it: sudo sinai reject %d\n", id)
		return err
	}
	return c.accept(ctx, r)
}

// oneByOne goes through everything that waits. A change that fails does not
// keep the others from being decided.
func (c *Call) oneByOne(ctx context.Context) error {
	all, err := c.waiting(ctx)
	if err != nil {
		return err
	}
	if len(all) == 0 {
		return c.nothingWaits()
	}
	slices.SortFunc(all, func(a, b wire.Request) int { return cmp.Compare(a.ID, b.ID) }) // the oldest first
	var last error
	for _, r := range all {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.show(r)
		switch c.ask("Run it? yes, no, or Enter to leave it waiting: ") {
		case "yes":
			err = c.accept(ctx, r)
		case "no":
			err = c.refuse(ctx, r.ID)
		default:
			err = nil
		}
		if err != nil {
			complain(c.Environment, err)
			last = err
		}
	}
	if last != nil {
		return domain.Errorf(domain.CodeOf(last), "not every request went through")
	}
	return nil
}

func (c *Call) accept(ctx context.Context, r wire.Request) error {
	c.wait("running it")
	r, err := client.Call[wire.Request](ctx, c.admin(), wire.PathAdminApprove, wire.ID{ID: r.ID, Statement: r.Statement})
	if err != nil {
		return err
	}
	return c.outcome(ctx, r)
}

func (c *Call) refuse(ctx context.Context, id int) error {
	if _, err := client.Call[wire.Request](ctx, c.admin(), wire.PathAdminReject, wire.ID{ID: id}); err != nil {
		return err
	}
	c.done("Request %d refused.", id)
	return nil
}

func reject(ctx context.Context, c *Call) error {
	id, err := c.number()
	if err != nil {
		return err
	}
	return c.refuse(ctx, id)
}

// show prints a request whole, to be judged.
func (c *Call) show(r wire.Request) {
	if c.Width > 0 {
		c.card(r)
		return
	}
	fmt.Fprintf(c.Out, "Request %d, from %s", r.ID, escape.Visible(r.User))
	if r.Program != "" {
		fmt.Fprintf(c.Out, " (%s)", escape.Visible(r.Program))
	}
	fmt.Fprintf(c.Out, "\nOn %s, %s\n", r.Connection, strings.ToUpper(r.Environment))
	fmt.Fprintf(c.Out, "It %s\n\n", because(r))
	for l := range strings.Lines(r.Statement) {
		fmt.Fprintf(c.Out, "    %s\n", escape.Visible(strings.TrimRight(l, "\r\n")))
	}
	fmt.Fprintln(c.Out)
}

// card is a request as the person who decides sees it.
func (c *Call) card(r wire.Request) {
	who := look.Bold(escape.Visible(r.User))
	if r.Via != "" {
		who += look.Dim(" via " + r.Via)
	}
	fields := [][2]string{{"asked by", who}}
	if r.Program != "" {
		fields = append(fields, [2]string{"from", escape.Visible(r.Program)})
	}
	c.request(r, fields)
}

func (c *Call) request(r wire.Request, fields [][2]string) {
	kind := look.Word(r.Class)
	if r.Reason != "" {
		kind += look.Dim(" · ") + escape.Visible(r.Reason)
	}
	fields = append(fields, [2]string{"kind", kind})
	if left := time.Until(r.Expires).Round(time.Minute); r.Status == "pending" && left > 0 {
		fields = append(fields, [2]string{"expires", "in " + count(int(left.Minutes()), "minute")})
	}
	fmt.Fprintf(c.Out, "\n  %s  %s %s\n\n%s\n%s\n", look.Title(fmt.Sprintf("Request %d", r.ID)), look.Bold(escape.Visible(r.Connection)),
		look.Badge(r.Environment), look.Fields(fields), look.Statement(escape.Visible(r.Statement), c.Width, r.Class))
}

// ask gives the answer in lower case.
func (c *Call) ask(question string) string {
	if c.Width > 0 {
		question = "  " + look.Bold(strings.TrimSuffix(question, ": ")) + look.Title(" › ")
	}
	fmt.Fprint(c.Out, question)
	if c.answers == nil {
		c.answers = bufio.NewReader(c.In)
	}
	answer, _ := c.answers.ReadString('\n')
	return strings.ToLower(strings.TrimSpace(answer))
}
