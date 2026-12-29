package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/stanleygomes/sinai/internal/api/client"
	"github.com/stanleygomes/sinai/internal/api/wire"
	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/kit/datetime"
	"github.com/stanleygomes/sinai/internal/kit/escape"
)

// passwords reads what must stay hidden: from the keyboard, or line by line
// from standard input.
type passwords struct {
	c     *Call
	lines *bufio.Reader
}

func (c *Call) passwords() *passwords {
	p := &passwords{c: c}
	if c.has("password-stdin") {
		p.lines = bufio.NewReader(c.In)
	}
	return p
}

func (p *passwords) ask(prompt string) (*string, error) {
	if p.lines == nil {
		text, err := p.c.Password(prompt)
		return &text, err
	}
	text, err := p.lines.ReadString('\n')
	if text == "" && err != nil {
		return nil, usage{"no password in standard input"}
	}
	text = strings.TrimRight(text, "\r\n")
	return &text, nil
}

func (c *Call) fields() (map[string]string, error) {
	out := map[string]string{}
	for _, f := range fields {
		if f.Value == "" || !c.has(f.Name) || f.Name == "option" {
			continue
		}
		out[f.Name] = c.flag(f.Name)
	}
	for _, o := range c.flags["option"] {
		name, value, ok := strings.Cut(o, "=")
		if !ok {
			return nil, usage{"--option takes NAME=VALUE"}
		}
		out["option."+name] = value
	}
	if path := out["ca"]; path != "" {
		pem, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		out["ca"] = string(pem)
	}
	return out, nil
}

// loginOf tells whether the fields name a user, or an engine that may have a
// password without one.
func loginOf(f map[string]string) bool {
	return f["user"] != "" || strings.Contains(strings.SplitN(f["url"], "/", 4)[min(2, strings.Count(f["url"], "/"))], "@")
}

func add(ctx context.Context, c *Call) error {
	f, err := c.fields()
	if err != nil {
		return err
	}
	in := wire.Save{Name: c.args[0], New: true, Fields: f}
	ask := c.passwords()
	if loginOf(f) || c.has("password-stdin") {
		if in.Password, err = ask.ask("Password: "); err != nil {
			return err
		}
	}
	if f["write-user"] != "" {
		if in.WritePassword, err = ask.ask("Password of " + f["write-user"] + ": "); err != nil {
			return err
		}
	}
	saved, err := client.Call[wire.Saved](ctx, c.admin(), wire.PathAdminSave, in)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.Out, "%s saved (%s, %s).\n", saved.Connection.Name, saved.Connection.Kind, saved.Connection.Environment)
	c.exposed(saved)
	if err := c.try(ctx, in.Name); err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.Out, "Nobody can use it yet: sudo sinai allow USER %s read\n", in.Name)
	return err
}

func edit(ctx context.Context, c *Call) error {
	f, err := c.fields()
	if err != nil {
		return err
	}
	in := wire.Save{Name: c.args[0], Fields: f}
	ask := c.passwords()
	if c.has("password") || c.has("password-stdin") {
		if in.Password, err = ask.ask("Password: "); err != nil {
			return err
		}
	}
	if f["write-user"] != "" {
		if in.WritePassword, err = ask.ask("Password of " + f["write-user"] + ": "); err != nil {
			return err
		}
	}
	saved, err := client.Call[wire.Saved](ctx, c.admin(), wire.PathAdminSave, in)
	if err != nil {
		return err
	}
	if saved.NeedsPassword {
		fmt.Fprintln(c.Out, "The saved password was for another server, so it is needed again.")
		if in.Password, err = ask.ask("Password: "); err != nil {
			return err
		}
		in.Fields, in.WritePassword = map[string]string{}, nil
		if _, err := client.Call[wire.Saved](ctx, c.admin(), wire.PathAdminSave, in); err != nil {
			return err
		}
	}
	fmt.Fprintf(c.Out, "%s saved.\n", in.Name)
	c.exposed(saved)
	return c.try(ctx, in.Name)
}

func (c *Call) exposed(s wire.Saved) {
	if s.Exposed {
		fmt.Fprintln(c.Out, "Warning: without TLS, if this database is down, a program that takes its port can get the password. Use --tls verify when the server has a certificate.")
	}
}

func test(ctx context.Context, c *Call) error { return c.try(ctx, c.args[0]) }

func (c *Call) try(ctx context.Context, name string) error {
	t, err := client.Call[wire.Tested](ctx, c.admin(), wire.PathAdminTest, wire.About{Connection: name})
	if err != nil {
		return domain.Errorf(domain.CodeOf(err), "%s does not answer: %s", name, err.Error())
	}
	fmt.Fprintf(c.Out, "%s answers.\n", name)
	if t.CanWrite {
		fmt.Fprintln(c.Out, "Warning: its user for reads can also write. Sinai blocks changes, but a database user that can only read is the lock that does not depend on Sinai.")
	}
	return nil
}

func remove(ctx context.Context, c *Call) error {
	if _, err := client.Call[wire.Empty](ctx, c.admin(), wire.PathAdminRemove, wire.About{Connection: c.args[0]}); err != nil {
		return err
	}
	_, err := fmt.Fprintf(c.Out, "%s deleted, with its permissions and passwords.\n", c.args[0])
	return err
}

func allow(ctx context.Context, c *Call) error {
	g, err := client.Call[domain.Grant](ctx, c.admin(), wire.PathAdminAllow, wire.Grant{User: c.args[0], Connection: c.args[1], Level: c.args[2]})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.Out, "%s has %s on %s.\n", g.User, g.Level, g.Connection)
	return err
}

func revoke(ctx context.Context, c *Call) error {
	if _, err := client.Call[wire.Empty](ctx, c.admin(), wire.PathAdminRevoke, wire.Grant{User: c.args[0], Connection: c.args[1]}); err != nil {
		return err
	}
	_, err := fmt.Fprintf(c.Out, "%s no longer uses %s.\n", c.args[0], c.args[1])
	return err
}

func (c *Call) everything(ctx context.Context) (wire.Everything, error) {
	return client.Call[wire.Everything](ctx, c.admin(), wire.PathAdminConnections, wire.Empty{})
}

func grants(ctx context.Context, c *Call) error {
	all, err := c.everything(ctx)
	if err != nil {
		return err
	}
	var lines [][]string
	for _, x := range all.Connections {
		var who []string
		for _, g := range all.Grants {
			if g.Connection == x.Name {
				who = append(who, g.User+"="+string(g.Level))
			}
		}
		where := x.Database
		if x.Host != "" {
			where = fmt.Sprintf("%s:%d/%s", x.Host, x.Port, x.Database)
		}
		users := x.User
		if x.WriteUser != "" {
			users += " / " + x.WriteUser
		}
		lines = append(lines, []string{x.Name, string(x.Kind), string(x.Environment), where, users, x.SSH, strings.Join(who, ", ")})
	}
	return c.list(all, []string{"connection", "engine", "environment", "server", "user", "ssh", "access"}, lines)
}

func pending(ctx context.Context, c *Call) error {
	all, err := client.Call[wire.Requests](ctx, c.admin(), wire.PathAdminPending, wire.Empty{})
	if err != nil {
		return err
	}
	if len(all.Requests) == 0 && !c.has("format") {
		_, err := fmt.Fprintln(c.Out, "Nothing waits for you.")
		return err
	}
	lines := make([][]string, len(all.Requests))
	for i, r := range all.Requests {
		lines[i] = []string{strconv.Itoa(r.ID), r.User, r.Connection, r.Environment, r.Class, datetime.Local(r.Expires), r.Statement}
	}
	return c.list(all.Requests, []string{"id", "user", "connection", "environment", "class", "expires", "statement"}, lines)
}

func approve(ctx context.Context, c *Call) error {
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
	fmt.Fprintf(c.Out, "Request %d, from %s", r.ID, escape.Visible(r.User))
	if r.Program != "" {
		fmt.Fprintf(c.Out, " (%s)", escape.Visible(r.Program))
	}
	fmt.Fprintf(c.Out, "\nOn %s, %s\n", r.Connection, strings.ToUpper(r.Environment))
	fmt.Fprintf(c.Out, "It %s\n\n", because(r))
	for l := range strings.Lines(r.Statement) {
		fmt.Fprintf(c.Out, "    %s\n", escape.Visible(strings.TrimRight(l, "\r\n")))
	}
	if !c.yes("\nRun it? Type yes: ") {
		_, err := fmt.Fprintf(c.Out, "Not run. It still waits; to refuse it: sudo sinai reject %d\n", id)
		return err
	}
	r, err = client.Call[wire.Request](ctx, c.admin(), wire.PathAdminApprove, wire.ID{ID: id, Statement: r.Statement})
	if err != nil {
		return err
	}
	return c.outcome(ctx, r)
}

func (c *Call) yes(question string) bool {
	fmt.Fprint(c.Out, question)
	answer, _ := bufio.NewReader(c.In).ReadString('\n')
	return strings.EqualFold(strings.TrimSpace(answer), "yes")
}

func reject(ctx context.Context, c *Call) error {
	id, err := c.number()
	if err != nil {
		return err
	}
	if _, err := client.Call[wire.Request](ctx, c.admin(), wire.PathAdminReject, wire.ID{ID: id}); err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.Out, "Request %d refused.\n", id)
	return err
}

func sshList(ctx context.Context, c *Call) error {
	all, err := c.everything(ctx)
	if err != nil {
		return err
	}
	lines := make([][]string, len(all.SSH))
	for i, p := range all.SSH {
		lines[i] = []string{p.Name, p.Host, strconv.Itoa(p.Port), p.User, string(p.Auth)}
	}
	return c.list(all.SSH, []string{"name", "host", "port", "user", "login"}, lines)
}

func sshAdd(ctx context.Context, c *Call) error {
	p := domain.SSHProfile{Name: c.args[0], Host: c.flag("host"), Port: 22, User: c.flag("user"), Auth: domain.SSHPassword}
	if p.Host == "" || p.User == "" {
		return usage{"--host and --user are needed"}
	}
	var err error
	if c.has("port") {
		if p.Port, err = strconv.Atoi(c.flag("port")); err != nil {
			return usage{"--port takes a number"}
		}
	}
	found, err := client.Call[wire.SSHKey](ctx, c.admin(), wire.PathAdminSSHKey, wire.SSHKey{Host: p.Host, Port: p.Port})
	if err != nil {
		return err
	}
	if want := c.flag("fingerprint"); want != "" && want != found.Fingerprint {
		return domain.Errorf(domain.Denied, "the server shows %s, not the fingerprint you expect: nothing was saved", found.Fingerprint)
	} else if want == "" && !c.yes(fmt.Sprintf("%s shows the key %s\nIs it the right one? Type yes: ", p.Host, found.Fingerprint)) {
		return domain.Errorf(domain.Denied, "nothing was saved")
	}
	p.HostKey = strings.TrimSpace(found.Key)
	in, err := c.sshLogin(p)
	if err != nil {
		return err
	}
	if _, err := client.Call[wire.Empty](ctx, c.admin(), wire.PathAdminSSHSave, in); err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.Out, "%s saved. Use it with: sudo sinai connections add NAME --ssh %s\n", p.Name, p.Name)
	return err
}

// sshLogin reads the private key, or asks for the password.
func (c *Call) sshLogin(p domain.SSHProfile) (wire.SSHSave, error) {
	in, ask := wire.SSHSave{Profile: p}, c.passwords()
	path := c.flag("key")
	if path == "" {
		pass, err := ask.ask("Password: ")
		if err != nil {
			return in, err
		}
		in.Secret = *pass
		return in, nil
	}
	key, err := os.ReadFile(path)
	if err != nil {
		return in, err
	}
	in.Profile.Auth, in.Secret = domain.SSHKey, string(key)
	if locked(in.Secret) || c.has("password-stdin") {
		pass, err := ask.ask("Passphrase of the key: ")
		if err != nil {
			return in, err
		}
		in.Passphrase = *pass
	}
	return in, nil
}

func sshRemove(ctx context.Context, c *Call) error {
	if _, err := client.Call[wire.Empty](ctx, c.admin(), wire.PathAdminSSHRemove, wire.About{Connection: c.args[0]}); err != nil {
		return err
	}
	_, err := fmt.Fprintf(c.Out, "%s deleted.\n", c.args[0])
	return err
}
