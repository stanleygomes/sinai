package harness

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var build = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "sinai-bin-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "sinai")
	cmd := exec.Command("go", "build", "-o", path, "github.com/stanleygomes/sinai/cmd/sinai")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	cmd.Stderr = os.Stderr
	return path, cmd.Run()
})

// Binary builds the program once.
func Binary(t *testing.T) string {
	t.Helper()
	path, err := build()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// Service is the real program, serving from folders of its own.
type Service struct {
	t      *testing.T
	Dir    string
	User   string
	binary string
	mu     sync.Mutex
	said   bytes.Buffer // everything it ever printed, to look for leaks
	stop   func()
	kill   func()
}

// Serve starts the service.
func Serve(t *testing.T) *Service {
	t.Helper()
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("", "sinai-t-") // short: a socket path has a limit
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{t: t, Dir: dir, User: me.Username, binary: Binary(t)}
	s.Start()
	t.Cleanup(func() {
		s.stop()
		if t.Failed() {
			t.Logf("service: %s", s.read("serve.err"))
		}
		_ = os.RemoveAll(dir)
	})
	return s
}

func (s *Service) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(s.Dir, name))
	return string(b)
}

// Start runs the service; after a Stop, on the same data.
func (s *Service) Start() {
	s.t.Helper()
	d := func(n string) string { return filepath.Join(s.Dir, n) }
	cmd := exec.Command(s.binary, "serve", "--data", d("data"), "--log", d("log"), "--run", d("run"), "--admin", s.User)
	errs, err := os.OpenFile(d("serve.err"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		s.t.Fatal(err)
	}
	cmd.Stderr = errs
	if err := cmd.Start(); err != nil {
		s.t.Fatal(err)
	}
	s.stop = sync.OnceFunc(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		_ = cmd.Wait()
		_ = errs.Close()
	})
	s.kill = func() { _ = cmd.Process.Kill() }
	for range 100 {
		if _, err := os.Stat(d("run/admin.sock")); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.t.Fatalf("the service did not start: %s", s.read("serve.err"))
}

// Stop ends the service.
func (s *Service) Stop() { s.stop() }

// Kill ends the service with no goodbye, as a crash does.
func (s *Service) Kill() {
	s.kill()
	s.stop()
	_ = os.RemoveAll(filepath.Join(s.Dir, "run"))
}

// Answer is what a command gave.
type Answer struct {
	Out, Err string
	Code     int
}

// Run runs the command line with an input.
func (s *Service) Run(input string, args ...string) Answer {
	s.t.Helper()
	cmd := exec.Command(s.binary, args...)
	cmd.Env = append(os.Environ(), "SINAI_RUN="+filepath.Join(s.Dir, "run"))
	cmd.Stdin = strings.NewReader(input)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	_ = cmd.Run()
	a := Answer{Out: out.String(), Err: errs.String(), Code: cmd.ProcessState.ExitCode()}
	s.hear(a.Out + a.Err)
	return a
}

func (s *Service) hear(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.said.WriteString(text)
}

// Want runs a command and checks its exit code.
func (s *Service) Want(code int, input string, args ...string) Answer {
	s.t.Helper()
	a := s.Run(input, args...)
	if a.Code != code {
		s.t.Fatalf("sinai %s: exit %d, want %d\n%s%s", strings.Join(args, " "), a.Code, code, a.Out, a.Err)
	}
	return a
}

// MCP starts the server for agents and connects to it as an agent does.
func (s *Service) MCP() *mcp.ClientSession {
	s.t.Helper()
	cmd := exec.Command(s.binary, "mcp")
	cmd.Env = append(os.Environ(), "SINAI_RUN="+filepath.Join(s.Dir, "run"))
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).
		Connect(context.Background(), &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { _ = session.Close() })
	return session
}

// Tool calls a tool and gives its text.
func (s *Service) Tool(agent *mcp.ClientSession, name string, args map[string]any) (text string, failed bool) {
	s.t.Helper()
	r, err := agent.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		s.hear(err.Error())
		return err.Error(), true
	}
	for _, c := range r.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			text += t.Text
		}
	}
	s.hear(text)
	return text, r.IsError
}

// NeverSaid fails if a secret appeared in any answer or in any file.
func (s *Service) NeverSaid(secrets ...string) {
	s.t.Helper()
	all := map[string][]byte{"answers": s.said.Bytes()}
	_ = filepath.WalkDir(s.Dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			all[path], _ = os.ReadFile(path)
		}
		return nil
	})
	for where, text := range all {
		for _, secret := range secrets {
			if bytes.Contains(text, []byte(secret)) {
				s.t.Errorf("the password %s... is in %s", secret[:4], where)
			}
		}
	}
}
