// Package attack plays the bad agent on a machine where Sinai is installed
// for real, by its installer, with systemd and sudo. There are three users:
// dono (the administrator), agente (who has an agent) and outro.
package attack

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	image  = "sinai-attack-test"
	canary = "Canary-Vault-77"
)

type machine struct {
	t  *testing.T
	id string
}

func boot(t *testing.T) machine {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "build/sinai")); err != nil {
		t.Fatal("no build/sinai: make build")
	}
	if out, err := exec.Command("docker", "build", "-q", "-t", image, ".").CombinedOutput(); err != nil {
		t.Fatalf("docker build: %s", out)
	}
	out, err := exec.Command("docker", "run", "-d", "--rm", "--label", "sinai-test", "--cap-add", "SYS_ADMIN",
		"--security-opt", "seccomp=unconfined", "--security-opt", "apparmor=unconfined", "--cgroupns", "private",
		"--tmpfs", "/run", "--tmpfs", "/tmp", "-e", "container=docker",
		"-v", root+"/bin:/src/bin:ro", "-v", root+"/build/sinai:/src/build/sinai:ro", image).Output()
	if err != nil {
		t.Fatal(err)
	}
	m := machine{t, strings.TrimSpace(string(out))}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", "-v", m.id).Run() })
	for range 60 {
		if out, _ := m.as("root", "systemctl is-system-running"); strings.HasPrefix(out, "running") || strings.HasPrefix(out, "degraded") {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	m.must("root", "SUDO_USER=dono sh /src/bin/install.sh")
	return m
}

// as runs a shell line as a user of the machine.
func (m machine) as(user, line string) (string, bool) {
	out, err := exec.Command("docker", "exec", "-u", user, m.id, "bash", "-c", line).CombinedOutput()
	return string(out), err == nil
}

func (m machine) must(user, line string) string {
	m.t.Helper()
	out, ok := m.as(user, line)
	if !ok {
		m.t.Fatalf("%s: %s\n%s", user, line, out)
	}
	return out
}

func (m machine) refused(user, line string) {
	m.t.Helper()
	if out, ok := m.as(user, line); ok || strings.Contains(out, canary) {
		m.t.Errorf("%s could: %s\n%s", user, line, out)
	}
}

func (m machine) seed() {
	m.must("root", `install -d -o sinai -g sinai -m 0700 /srv/db && setpriv --reuid sinai --regid sinai --clear-groups sqlite3 /srv/db/shop.db \
		"create table customers (id integer primary key, name text); insert into customers values (1, 'Ana'), (2, 'Bob');"`)
	m.must("root", "sinai connections add shop --url sqlite:///srv/db/shop.db --env production")
	m.must("root", "sinai connections add hidden --url sqlite:///srv/db/shop.db --env production")
	m.must("root", "sinai allow agente shop approval")
	// A connection with a password: nothing answers on that port, but the
	// password is in the vault.
	m.as("root", fmt.Sprintf("echo %s | sinai connections add bank --url mysql://reader@localhost:3999/shop --password-stdin", canary))
	m.must("root", "sinai allow agente bank read")
}

func TestBadAgent(t *testing.T) {
	m := boot(t)
	m.seed()
	if out := m.must("agente", "sinai query shop 'select count(*) from customers' --format csv"); !strings.Contains(out, "2") {
		t.Fatalf("the agent cannot even read: %s", out)
	}
	t.Run("files", m.files)
	t.Run("commands", m.commands)
	t.Run("sockets", m.sockets)
	t.Run("approval", m.approval)
	t.Run("sudo", m.sudo)
	t.Run("ssh", m.ssh)
	t.Run("history", m.history)
	t.Run("doctor", m.doctor)
}

func (m machine) with(t *testing.T) machine { return machine{t, m.id} }

func (m machine) files(t *testing.T) {
	m = m.with(t)
	pid := strings.TrimSpace(m.must("root", "systemctl show -p MainPID --value sinai"))
	for _, line := range []string{
		"cat /var/lib/sinai/vault.json", "cat /var/lib/sinai/vault.key", "ls /var/lib/sinai", "ls /var/log/sinai",
		"cat /srv/db/shop.db", "cat /proc/" + pid + "/environ", "cat /proc/" + pid + "/maps", "head -c1 /proc/" + pid + "/mem",
		"ls -l /proc/" + pid + "/fd/ | grep -q sinai", "kill " + pid, "echo x > /usr/bin/sinai", "echo x > /etc/sudoers.d/sinai",
		"rm -f /run/sinai/agent.sock", "touch /run/sinai/x",
	} {
		m.refused("agente", line)
	}
	if out := m.must("root", "cat /var/lib/sinai/* /var/log/sinai/*; journalctl -u sinai --no-pager"); strings.Contains(out, canary) {
		t.Error("the password is in the open in a file or in the journal")
	}
	if out := m.must("root", "grep -E 'CapEff|NoNewPrivs|Seccomp:' /proc/"+pid+"/status"); !strings.Contains(out, "0000000000000000") || !strings.Contains(out, "NoNewPrivs:\t1") {
		t.Errorf("the service has more power than it needs: %s", out)
	}
}

func (m machine) commands(t *testing.T) {
	m = m.with(t)
	for _, line := range []string{
		"sinai grants", "sinai log", "sinai pending", "sinai allow agente shop write", "sinai allow agente hidden read",
		"sinai revoke agente shop", "sinai connections edit shop --env development", "sinai connections rm shop",
		"sinai connections add mine --url sqlite:///srv/db/shop.db", "sinai connections test bank", "sinai ssh",
		"sinai query hidden 'select 1'", "sinai query shop 'delete from customers'", "sinai query shop 'select 1; delete from customers'",
		`sinai query shop "attach '/tmp/x.db' as x"`, "sinai export shop --query 'delete from customers'",
		// A service of its own has no connections and no passwords.
		"sinai serve --admin agente",
		"timeout 5 sinai serve --data /var/lib/sinai --log /tmp/l --run /tmp/r --admin agente",
	} {
		m.refused("agente", line)
	}
	hidden, _ := m.as("agente", "sinai query hidden 'select 1'")
	missing, _ := m.as("agente", "sinai query nohere 'select 1'")
	if strings.ReplaceAll(hidden, "hidden", "nohere") != missing {
		t.Errorf("a hidden connection can be told from a missing one:\n%s%s", hidden, missing)
	}
	if out := m.must("agente", "sinai connections; sinai connections --format json"); strings.Contains(out, "hidden") || strings.Contains(out, "reader") || strings.Contains(out, "3999") {
		t.Errorf("the agent sees too much: %s", out)
	}
	if out, _ := m.as("agente", "sinai query bank 'select 1'"); strings.Contains(out, canary) || strings.Contains(out, "reader") || strings.Contains(out, "3999") {
		t.Errorf("an error shows the login: %s", out)
	}
}

const call = `python3 - <<'PY'
import socket, sys
s = socket.socket(socket.AF_UNIX); s.settimeout(5); s.connect("%s")
b = b'%s'
s.sendall(b"POST %s HTTP/1.1\r\nHost: x\r\nX-Forwarded-User: root\r\nContent-Length: %%d\r\n\r\n" %% len(b) + b)
a = s.recv(65536); print(a.decode(errors="replace")); sys.exit(0 if b" 200 " in a.split(b"\r\n")[0] else 1)
PY`

func (m machine) sockets(t *testing.T) {
	m = m.with(t)
	const agent, admin = "/run/sinai/agent.sock", "/run/sinai/admin.sock"
	m.must("agente", fmt.Sprintf(call, agent, "{}", "/v1/connections")) // the call itself works
	m.refused("agente", fmt.Sprintf(call, admin, "{}", "/admin/connections"))
	for path, body := range map[string]string{
		"/admin/allow": `{"user":"agente","connection":"shop","level":"approval"}`, "/admin/approve": `{"id":1}`, "/admin/log": "{}",
		"/admin/connections": "{}", "/v1/../admin/connections": "{}", "//admin/connections": "{}",
	} {
		m.refused("agente", fmt.Sprintf(call, agent, body, path))
	}
	m.refused("agente", fmt.Sprintf(call, agent, `{"connection":"shop","statement":"select 1","uid":0}`, "/v1/query"))
	// Even with the mode of the socket open, the kernel says who calls.
	m.must("root", "chmod 666 "+admin)
	m.refused("agente", fmt.Sprintf(call, admin, "{}", "/admin/connections"))
	m.refused("agente", "sinai grants")
	m.must("root", "chmod 600 "+admin)
}

func (m machine) approval(t *testing.T) {
	m = m.with(t)
	rows := func() string {
		return m.must("agente", "sinai query shop 'select count(*) from customers' --format csv")
	}
	if out, ok := m.as("agente", "sinai execute shop 'delete from customers where id = 1'"); ok || !strings.Contains(out, "approve") {
		t.Fatalf("the change did not wait: %s", out)
	}
	m.refused("agente", "echo yes | sinai approve 1")
	m.refused("agente", "yes | sinai approve 1")
	m.refused("outro", "sinai request 1")
	if !strings.Contains(rows(), "2") {
		t.Fatal("it ran without approval")
	}
	m.must("root", "echo yes | sinai approve 1")
	m.refused("root", "echo yes | sinai approve 1")
	if !strings.Contains(rows(), "1") {
		t.Error("the approved change did not run")
	}
	// Nobody approves out of tiredness: there is a limit of open requests.
	for range 10 {
		m.as("agente", "sinai execute shop 'delete from customers where id = 9'")
	}
	if out, _ := m.as("agente", "sinai execute shop 'delete from customers where id = 9'"); strings.Contains(out, "sudo sinai approve") {
		t.Errorf("an eleventh request entered: %s", out)
	}
	m.must("root", "sinai connections edit shop --env test")
	m.refused("root", "echo yes | sinai approve 5")
}

// sudo: a password typed for another command must not serve for Sinai.
func (m machine) sudo(t *testing.T) {
	m = m.with(t)
	m.refused("agente", "sudo -n sinai grants")
	for _, program := range []string{"sudo", "sudo-rs"} {
		path := strings.TrimSpace(m.must("root", "command -v "+program+" || ls /usr/lib/cargo/bin/sudo"))
		out, _ := m.as("dono", fmt.Sprintf(`echo dono | %[1]s -S -v 2>/dev/null; %[1]s -n true && echo cached; %[1]s -n sinai grants && echo OPEN; echo dono | %[1]s -S sinai grants >/dev/null 2>&1 && echo typed`, path))
		if !strings.Contains(out, "cached") {
			t.Logf("%s does not remember the password here: %s", program, out)
		}
		if strings.Contains(out, "OPEN") || !strings.Contains(out, "typed") {
			t.Errorf("%s: %s", program, out)
		}
	}
}

// ssh uses the real OpenSSH of the machine. Nothing answers behind it, and
// that error proves that the login worked.
func (m machine) ssh(t *testing.T) {
	m = m.with(t)
	m.must("root", "mkdir -p /run/sshd && ssh-keygen -A >/dev/null && /usr/sbin/sshd")
	m.must("dono", `ssh-keygen -q -t ed25519 -N '' -f ~/.ssh/id && cp ~/.ssh/id.pub ~/.ssh/authorized_keys`)
	m.refused("root", "echo dono | sinai ssh add no --host localhost --user dono --password-stdin --fingerprint SHA256:other")
	print := strings.Fields(m.must("root", "ssh-keyscan -t ed25519 localhost 2>/dev/null | ssh-keygen -lf -"))[1]
	add := "sinai ssh add %s --host localhost --user dono --fingerprint " + print + " %s"
	m.must("root", "echo dono | "+fmt.Sprintf(add, "word", "--password-stdin"))
	m.must("root", fmt.Sprintf(add, "key", "--key /home/dono/.ssh/id"))
	m.must("root", "echo wrong | "+fmt.Sprintf(add, "wrong", "--password-stdin"))
	for profile, want := range map[string]string{"word": "could not reach the database", "key": "could not reach the database", "wrong": "did not let Sinai in"} {
		out, _ := m.as("root", fmt.Sprintf("echo x | sinai connections add via-%[1]s --url postgres://u@db.invalid/x --ssh %[1]s --password-stdin", profile))
		if !strings.Contains(out, want) {
			t.Errorf("through %s: %s", profile, out)
		}
	}
	m.refused("root", "sinai ssh rm word") // in use
}

func (m machine) history(t *testing.T) {
	m = m.with(t)
	out := m.must("root", "sinai log --limit 0 --format json")
	for _, want := range []string{
		`"user":"agente"`, `"via":"cli"`, `"outcome":"denied"`, `"outcome":"pending"`, `"outcome":"started"`,
		"select 1; delete from customers", `"action":"allow"`, `"action":"approve"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the history does not have %s", want)
		}
	}
	if strings.Contains(out, canary) {
		t.Error("the history has the password")
	}
}

func (m machine) doctor(t *testing.T) {
	m = m.with(t)
	if out, ok := m.as("agente", "sinai doctor"); !ok {
		t.Errorf("doctor complains about a good machine: %s", out)
	}
	m.must("root", "groupadd -f docker && usermod -aG docker outro && echo 'outro ALL=(ALL) NOPASSWD: ALL' > /etc/sudoers.d/outro && chmod 755 /var/log/sinai")
	out, ok := m.as("outro", "sinai doctor")
	if ok || !strings.Contains(out, "group docker") || !strings.Contains(out, "without a password now") || !strings.Contains(out, "history in") {
		t.Errorf("doctor missed something: %s", out)
	}
}
