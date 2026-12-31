package terminal

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/thomassbooth/floe/internal/agentscreen"
)

// openTerminal returns floe's end of a new terminal and the program's.
//
// It is not creack/pty's Open, which hands the kernel the address of a variable
// on the stack as a number. If Go moves the stack in that moment, the kernel
// writes the terminal's number over whatever is there by then, which can crash
// floe, and the program gets terminal 0, which is somebody else's.
func openTerminal() (ours, theirs *os.File, err error) {
	ours, err = os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if err != nil {
			_ = ours.Close()
		}
	}()
	fd := int(ours.Fd())
	number, err := unix.IoctlGetUint32(fd, unix.TIOCGPTN)
	if err != nil {
		return nil, nil, fmt.Errorf("get the terminal's number: %w", err)
	}
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		return nil, nil, fmt.Errorf("unlock the terminal: %w", err)
	}
	theirs, err = os.OpenFile("/dev/pts/"+strconv.FormatUint(uint64(number), 10), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	return ours, theirs, nil
}

func processName(pid int) (string, bool) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	if err != nil {
		return "", false
	}
	name := strings.TrimSpace(string(raw))
	return name, name != ""
}

func workingDir(pid int) (string, bool) {
	dir, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd")
	return dir, err == nil
}

// processArgs can read the environment only of the same user's processes.
func processArgs(pid int) (agentscreen.Program, bool) {
	dir := "/proc/" + strconv.Itoa(pid)
	cmdline, err := os.ReadFile(dir + "/cmdline")
	if err != nil || len(cmdline) == 0 {
		return agentscreen.Program{}, false
	}
	p := agentscreen.Program{Args: strings.Split(strings.TrimSuffix(string(cmdline), "\x00"), "\x00")}
	p.Exe, _ = os.Readlink(dir + "/exe")
	if environ, err := os.ReadFile(dir + "/environ"); err == nil {
		p.Agent = envValue(strings.Split(string(environ), "\x00"), agentscreen.Env)
	}
	return p, true
}

// readLineState asks at the program's end of the terminal, as floe's tells only of
// what the program printed.
func readLineState(pty *os.File) (s lineState, ok bool) {
	conn, err := pty.SyscallConn()
	if err != nil {
		return lineState{}, false
	}
	_ = conn.Control(func(fd uintptr) {
		peer, _, errno := unix.Syscall(unix.SYS_IOCTL, fd, unix.TIOCGPTPEER, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC)
		if errno != 0 {
			return
		}
		defer func() { _ = unix.Close(int(peer)) }()
		mode, modeErr := unix.IoctlGetTermios(int(peer), unix.TCGETS)
		unread, unreadErr := unix.IoctlGetInt(int(peer), unix.TIOCINQ)
		unshown, unshownErr := unix.IoctlGetInt(int(fd), unix.TIOCINQ)
		if modeErr == nil && unreadErr == nil && unshownErr == nil {
			s, ok = lineState{raw: mode.Lflag&unix.ICANON == 0, unread: unread, unshown: unshown}, true
		}
	})
	return s, ok
}

// sleeping reports whether a process sleeps until something happens, and how
// often it had gone to sleep by then.
func sleeping(pid int) (switches uint64, ok bool) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		return 0, false
	}
	asleep := false
	for line := range strings.Lines(string(raw)) {
		name, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		switch name {
		case "State":
			asleep = strings.HasPrefix(value, "S")
		case "voluntary_ctxt_switches":
			switches, err = strconv.ParseUint(value, 10, 64)
			return switches, asleep && err == nil
		}
	}
	return 0, false
}

// shellProcesses returns the shell's children in its own group, and whether a child
// has yet to become a program and so may not have been put in front.
func shellProcesses(shell int) (group []int, starting, ok bool) {
	const forkedNoExec = 0x40 // PF_FORKNOEXEC in linux/sched.h
	id := strconv.Itoa(shell)
	children, err := os.ReadFile("/proc/" + id + "/task/" + id + "/children")
	if err != nil {
		return nil, false, false
	}
	for _, child := range strings.Fields(string(children)) {
		pid, err := strconv.Atoi(child)
		if err != nil {
			return nil, false, false
		}
		fields := procStat(pid)
		if len(fields) < 7 {
			continue // It has gone.
		}
		flags, err := strconv.ParseUint(fields[6], 10, 64)
		if err != nil {
			return nil, false, false
		}
		if fields[2] == id {
			group = append(group, pid)
		}
		if flags&forkedNoExec != 0 && fields[0] != "Z" {
			starting = true
		}
	}
	return group, starting, true
}

// waitsForChild reports whether a bash that sleeps does so for one of its children,
// rather than for keys, by where in the kernel it sleeps. It says yes if it cannot
// tell.
func waitsForChild(shell int, _ []int) bool {
	where, err := os.ReadFile("/proc/" + strconv.Itoa(shell) + "/wchan")
	// bash waits for keys with pselect, and with a plain read before 5.0.
	return err != nil || !slices.ContainsFunc([]string{"select", "poll", "wait_woken", "n_tty_read"}, func(keys string) bool {
		return strings.Contains(string(where), keys)
	})
}

// procStat returns the fields of /proc/PID/stat from the third on, the state, or
// none if the process has gone. The second is its name, which can hold spaces
// and parentheses itself.
func procStat(pid int) []string {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return nil
	}
	stat := string(raw)
	return strings.Fields(stat[strings.LastIndexByte(stat, ')')+1:])
}
