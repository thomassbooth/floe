package terminal

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// foreground returns the process group in the foreground of a pane's
// terminal: the shell at a prompt, or the program it is running. It goes
// through SyscallConn rather than Fd, which would switch the file to
// blocking mode and stop Close from interrupting a pending read.
func foreground(pty *os.File) (int, bool) {
	conn, err := pty.SyscallConn()
	if err != nil {
		return 0, false
	}
	var pgid int
	var ioctlErr error
	if err := conn.Control(func(fd uintptr) {
		pgid, ioctlErr = unix.IoctlGetInt(int(fd), unix.TIOCGPGRP)
	}); err != nil || ioctlErr != nil || pgid <= 0 {
		return 0, false
	}
	return pgid, true
}

// parseProcArgs reads what macOS's kern.procargs2 sysctl returns: the number
// of arguments as a 32-bit integer, the program's path, NUL padding, the
// arguments, then the environment, each string ending in NUL. It lives
// here rather than with the macOS code so it is tested on every platform.
func parseProcArgs(raw []byte) (procArgs, bool) {
	if len(raw) < 4 {
		return procArgs{}, false
	}
	argc := int(binary.NativeEndian.Uint32(raw))
	rest := raw[4:]
	next := func() (string, bool) {
		i := bytes.IndexByte(rest, 0)
		if i < 0 {
			return "", false
		}
		s := string(rest[:i])
		rest = rest[i+1:]
		return s, true
	}
	exe, ok := next()
	if !ok {
		return procArgs{}, false
	}
	rest = bytes.TrimLeft(rest, "\x00")
	p := procArgs{exe: exe}
	for range argc {
		arg, ok := next()
		if !ok {
			return procArgs{}, false
		}
		p.args = append(p.args, arg)
	}
	var env []string
	for {
		kv, ok := next()
		if !ok || kv == "" {
			break
		}
		env = append(env, kv)
	}
	p.agent = envValue(env, agentEnv)
	return p, true
}

// envValue returns the value of variable name in env, a list of
// "NAME=value" entries, or "" if it is not set.
func envValue(env []string, name string) string {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			return v
		}
	}
	return ""
}
