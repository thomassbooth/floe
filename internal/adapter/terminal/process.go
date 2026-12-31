package terminal

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/thomassbooth/floe/internal/agentscreen"
	"github.com/thomassbooth/floe/internal/domain"
)

// foreground returns the foreground process group of a pane's terminal. It
// uses SyscallConn because Fd would switch the file to blocking mode and
// stop Close from interrupting a pending read.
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

// parseProcArgs reads macOS's kern.procargs2: argc as a 32-bit integer, the
// program's path, NUL padding, the arguments, then the environment, each
// NUL-terminated. It is here, not in the macOS file, so every platform
// tests it.
func parseProcArgs(raw []byte) (agentscreen.Program, bool) {
	if len(raw) < 4 {
		return agentscreen.Program{}, false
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
		return agentscreen.Program{}, false
	}
	rest = bytes.TrimLeft(rest, "\x00")
	p := agentscreen.Program{Exe: exe}
	for range argc {
		arg, ok := next()
		if !ok {
			return agentscreen.Program{}, false
		}
		p.Args = append(p.Args, arg)
	}
	var env []string
	for {
		kv, ok := next()
		if !ok || kv == "" {
			break
		}
		env = append(env, kv)
	}
	p.Agent = envValue(env, agentscreen.Env)
	return p, true
}

func envValue(env []string, name string) string {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			return v
		}
	}
	return ""
}

// inGroup reports whether a process that still runs is in a process group.
func inGroup(pid, pgid int) bool {
	got, err := unix.Getpgid(pid)
	return err == nil && got == pgid
}

// startInTerminal starts a program in a new terminal of that size, which it
// controls in a session of its own, and returns floe's end of the terminal.
func startInTerminal(cmd *exec.Cmd, size domain.Size) (*os.File, error) {
	ours, theirs, err := openTerminal()
	if err != nil {
		return nil, err
	}
	defer func() { _ = theirs.Close() }()
	setSize(ours, size)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = theirs, theirs, theirs
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		_ = ours.Close()
		return nil, err
	}
	return ours, nil
}

// setSize tells a pane's terminal its size, which the program in it then
// hears of. Like foreground it uses SyscallConn, which also lets it run as
// the pane closes the terminal.
func setSize(pty *os.File, size domain.Size) {
	conn, err := pty.SyscallConn()
	if err != nil {
		return
	}
	_ = conn.Control(func(fd uintptr) {
		_ = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Col: uint16(size.W), Row: uint16(size.H)})
	})
}
