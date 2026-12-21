package terminal

import (
	"bytes"
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// processName returns the short command name of a process.
func processName(pid int) (string, bool) {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || kp.Proc.P_pid != int32(pid) {
		return "", false
	}
	// The name is NUL-terminated inside a fixed buffer that may hold
	// leftover bytes after the terminator.
	comm := kp.Proc.P_comm[:]
	if i := bytes.IndexByte(comm, 0); i >= 0 {
		comm = comm[:i]
	}
	name := string(comm)
	return name, name != ""
}

// workingDir returns a process's current directory. macOS only exposes it
// through proc_pidinfo, which needs cgo, so this asks lsof, which ships with
// the system.
func workingDir(pid int) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn")
	// Without this, a child lsof left behind holds the output open and
	// the timeout does not end the wait.
	cmd.WaitDelay = 100 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if dir, ok := strings.CutPrefix(line, "n"); ok && dir != "" {
			return dir, true
		}
	}
	return "", false
}

// processArgs returns what a process was started as. macOS gives the
// program's path, arguments and environment together through the
// kern.procargs2 sysctl, for processes of the same user. It leaves out the
// environment of Apple's own programs, such as /bin/sh, so FLOE_AGENT on a
// shell script is seen only once the script execs the agent.
func processArgs(pid int) (procArgs, bool) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return procArgs{}, false
	}
	return parseProcArgs(raw)
}
