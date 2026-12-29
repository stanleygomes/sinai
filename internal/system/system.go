// Package system is what depends on Linux: who is on the other side of a
// socket, and closing the process to the eyes of others.
package system

import (
	"errors"
	"net"
	"os"
	"os/user"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/stanleygomes/sinai/internal/core"
	"github.com/stanleygomes/sinai/internal/domain"
)

// Harden keeps other processes of the machine from reading the memory of
// this one: no core dump, no ptrace. Files are born private.
func Harden() error {
	unix.Umask(0o077)
	return errors.Join(
		unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0),
		unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{}),
	)
}

// Peer tells who opened a Unix socket. The kernel says it, not the client.
func Peer(conn net.Conn) (core.Caller, error) {
	socket, ok := conn.(*net.UnixConn)
	if !ok {
		return core.Caller{}, errors.New("not a unix socket")
	}
	raw, err := socket.SyscallConn()
	if err != nil {
		return core.Caller{}, err
	}
	var cred *unix.Ucred
	var failure error
	err = raw.Control(func(fd uintptr) { cred, failure = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED) })
	if err = errors.Join(err, failure); err != nil {
		return core.Caller{}, err
	}
	who := core.Caller{UID: cred.Uid, User: name(cred.Uid), PID: cred.Pid, Program: ancestry(cred.Pid)}
	if login, ok := number(cred.Pid, "loginuid"); ok && login != 1<<32-1 && uint32(login) != cred.Uid {
		who.Login = name(uint32(login))
	}
	return who, nil
}

func name(uid uint32) string {
	id := strconv.FormatUint(uint64(uid), 10)
	if u, err := user.LookupId(id); err == nil {
		return u.Username
	}
	return id
}

func number(pid int32, file string) (uint64, bool) {
	text, err := os.ReadFile("/proc/" + strconv.Itoa(int(pid)) + "/" + file)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(text)), 10, 32)
	return n, err == nil
}

// ancestry names the programs that led to pid, the nearest last
// ("claude > zsh"). A program can lie about its name: it helps to read the
// log, and decides nothing.
func ancestry(pid int32) string {
	var names []string
	for range 6 {
		stat, err := os.ReadFile("/proc/" + strconv.Itoa(int(pid)) + "/stat")
		if err != nil {
			break
		}
		open, end := strings.IndexByte(string(stat), '('), strings.LastIndexByte(string(stat), ')')
		fields := strings.Fields(string(stat[end+1:]))
		if open < 0 || end < open || len(fields) < 2 {
			break
		}
		if n := string(stat[open+1 : end]); n != "sinai" && n != "sudo" {
			names = append([]string{strings.ToValidUTF8(n, "?")}, names...)
		}
		parent, err := strconv.Atoi(fields[1])
		if err != nil || parent <= 1 {
			break
		}
		pid = int32(parent)
	}
	return strings.Join(names, " > ")
}

// UserID finds a user of this machine by name or number.
func UserID(text string) (uint32, string, error) {
	u, err := user.Lookup(text)
	if err != nil {
		if u, err = user.LookupId(text); err != nil {
			return 0, "", domain.Errorf(domain.NotFound, "no user called %q on this machine", text)
		}
	}
	id, err := strconv.ParseUint(u.Uid, 10, 32)
	if err != nil {
		return 0, "", err
	}
	return uint32(id), u.Username, nil
}
