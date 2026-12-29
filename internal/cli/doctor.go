package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"syscall"
	"time"

	"github.com/stanleygomes/sinai/internal/api/client"
	"github.com/stanleygomes/sinai/internal/api/wire"
	"github.com/stanleygomes/sinai/internal/cli/look"
	"github.com/stanleygomes/sinai/internal/domain"
)

type finding struct {
	ok           bool
	what, advice string
}

func doctor(ctx context.Context, c *Call) error {
	all := append(rootInPractice(ctx), files(c.Run)...)
	if _, err := client.Call[wire.Connections](ctx, c.agent(), wire.PathConnections, wire.Empty{}); err != nil {
		all = append(all, finding{false, "the service does not answer: " + err.Error(), "sudo systemctl status sinai"})
	} else {
		all = append(all, finding{true, "the service answers", ""})
	}
	bad := 0
	for _, f := range all {
		if c.Width > 0 {
			if !f.ok {
				bad++
			}
			c.finding(f)
			continue
		}
		mark := "ok  "
		if !f.ok {
			mark = "BAD "
			bad++
		}
		fmt.Fprintf(c.Out, "%s %s\n", mark, f.what)
		if !f.ok {
			fmt.Fprintf(c.Out, "     %s\n", f.advice)
		}
	}
	if bad > 0 {
		if c.Width > 0 {
			fmt.Fprintln(c.Out)
		}
		return domain.Errorf(domain.Conflict, "%s to solve: until then, an agent running as this user can go around Sinai or trip on it", count(bad, "thing"))
	}
	if c.Width > 0 {
		fmt.Fprint(c.Out, "\n", look.Warn(clean, c.Width))
		return nil
	}
	_, err := fmt.Fprintln(c.Out, "\n"+clean)
	return err
}

const clean = "Nothing here lets an agent around Sinai. A hostile program could still imitate sudo to steal your password: for that, run the agent as another user."

func (c *Call) finding(f finding) {
	if f.ok {
		fmt.Fprint(c.Out, look.Done(f.what))
		return
	}
	fmt.Fprint(c.Out, look.Bad(f.what, c.Width))
	fmt.Fprint(c.Out, look.Dim("    → "+f.advice), "\n")
}

// rootInPractice looks for ways of this user to become root with no password.
func rootInPractice(ctx context.Context) []finding {
	var out []finding
	me, err := user.Current()
	if err != nil {
		return []finding{{false, "cannot tell who you are", err.Error()}}
	}
	if me.Uid == "0" {
		return []finding{{false, "you are root", "run it as the user that runs the agent, without sudo"}}
	}
	ids, _ := me.GroupIds()
	for _, id := range ids {
		g, err := user.LookupGroupId(id)
		if err != nil {
			continue
		}
		switch g.Name {
		case "docker", "lxd", "incus-admin", "libvirt", "disk", "shadow", "podman":
			out = append(out, finding{false, fmt.Sprintf("%s is in the group %s, which gives root without a password", me.Username, g.Name),
				fmt.Sprintf("sudo gpasswd -d %s %s, then log in again (for docker, there is a rootless mode)", me.Username, g.Name)})
		}
	}
	if len(out) == 0 {
		out = append(out, finding{true, "no group of " + me.Username + " gives root", ""})
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if exec.CommandContext(ctx, "sudo", "-n", "true").Run() == nil {
		out = append(out, finding{false, "sudo works without a password now", "take NOPASSWD out of /etc/sudoers; if you just used sudo, run sudo -k and try again"})
	} else {
		out = append(out, finding{true, "sudo asks for a password", ""})
	}
	return out
}

func files(run string) []finding {
	var out []finding
	self, err := os.Executable()
	if err == nil {
		self, err = filepath.EvalSymlinks(self)
	}
	if err != nil {
		return []finding{{false, "cannot find the program itself", err.Error()}}
	}
	if owned(self) && owned(filepath.Dir(self)) {
		out = append(out, finding{true, self + " belongs to root", ""})
	} else {
		out = append(out, finding{false, self + " can be replaced without sudo", "install it with sudo, in /usr/bin"})
	}
	if first, err := exec.LookPath("sinai"); err == nil {
		if real, err := filepath.EvalSymlinks(first); err == nil && real != self {
			out = append(out, finding{false, "typing sinai runs another program: " + first, "remove it, or put its folder later in the PATH"})
		}
	}
	for path, name := range map[string]string{"/var/lib/sinai": "vault", "/var/log/sinai": "history"} {
		_, err := os.ReadDir(path)
		switch {
		case errors.Is(err, fs.ErrPermission):
			out = append(out, finding{true, "the " + name + " is closed to you", ""})
		case err == nil:
			out = append(out, finding{false, "you can open the " + name + " in " + path, "sudo chmod 700 " + path})
		}
	}
	socket := filepath.Join(run, "admin.sock")
	if err := syscall.Access(socket, 2); err == nil {
		out = append(out, finding{false, "you can write to " + socket, "sudo systemctl restart sinai"})
	} else if errors.Is(err, fs.ErrPermission) {
		out = append(out, finding{true, "the admin socket is closed to you", ""})
	}
	return out
}

// owned: it belongs to root, and nobody else writes to it.
func owned(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == 0 && (info.Mode().Perm()&0o022 == 0 || st.Gid == 0 && info.Mode().Perm()&0o002 == 0)
}
