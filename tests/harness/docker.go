// Package harness gives the integration tests what they need: databases in
// disposable containers, and a Sinai service of their own. Nothing here
// touches a database or a Sinai that was already running.
package harness

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Container is a database that ends with the test.
type Container struct {
	t    *testing.T
	id   string
	Port int
}

// Start runs an image and publishes its port only on this machine.
func Start(t *testing.T, image string, port int, env, args []string) *Container {
	t.Helper()
	if name := os.Getenv("SINAI_TEST_REUSE"); name != "" {
		return reuse(t, name, port)
	}
	call := []string{"run", "-d", "--rm", "--label", "sinai-test", "-p", "127.0.0.1::" + strconv.Itoa(port)}
	for _, e := range env {
		call = append(call, "-e", e)
	}
	out, err := exec.Command("docker", append(append(call, image), args...)...).Output()
	if err != nil {
		t.Fatalf("docker run %s: %v", image, err)
	}
	c := &Container{t: t, id: strings.TrimSpace(string(out))}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", "-v", c.id).Run() })
	c.findPort(port)
	return c
}

func (c *Container) findPort(port int) {
	c.t.Helper()
	out, err := exec.Command("docker", "port", c.id, strconv.Itoa(port)+"/tcp").Output()
	if err != nil {
		c.t.Fatalf("docker port: %v\n%s", err, c.logs())
	}
	first, _, _ := strings.Cut(string(out), "\n")
	c.Port, err = strconv.Atoi(first[strings.LastIndex(first, ":")+1:])
	if err != nil {
		c.t.Fatal(err)
	}
}

// reuse takes a container that is already up, to repeat a slow test while
// working on it. Only one made for tests, by its label.
func reuse(t *testing.T, name string, port int) *Container {
	t.Helper()
	out, err := exec.Command("docker", "ps", "-q", "--filter", "label=sinai-test", "--filter", "name=^"+name+"$").Output()
	if err != nil || len(out) == 0 {
		t.Fatalf("no container for tests called %s: %v", name, err)
	}
	c := &Container{t: t, id: strings.TrimSpace(string(out))}
	c.findPort(port)
	return c
}

func (c *Container) logs() string {
	out, _ := exec.Command("docker", "logs", "--tail", "40", c.id).CombinedOutput()
	return string(out)
}

// Exec runs a command inside, with a text as input.
func (c *Container) Exec(input string, command ...string) (string, error) {
	cmd := exec.Command("docker", append([]string{"exec", "-i", c.id}, command...)...)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Must runs a command inside, or ends the test.
func (c *Container) Must(input string, command ...string) string {
	c.t.Helper()
	out, err := c.Exec(input, command...)
	if err != nil {
		c.t.Fatalf("%s: %v\n%s", command[0], err, out)
	}
	return out
}

// Ready repeats a command until it works.
func (c *Container) Ready(limit time.Duration, input string, command ...string) {
	c.t.Helper()
	var out string
	var err error
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		if out, err = c.Exec(input, command...); err == nil {
			return
		}
	}
	c.t.Fatalf("not ready after %s: %v\n%s\n%s", limit, err, out, c.logs())
}
