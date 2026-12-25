package terminal

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/thomassbooth/floe/internal/agentscreen"
)

func processName(pid int) (string, bool) {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || kp.Proc.P_pid != int32(pid) {
		return "", false
	}
	// The fixed buffer may hold leftover bytes after the NUL.
	comm := kp.Proc.P_comm[:]
	if i := bytes.IndexByte(comm, 0); i >= 0 {
		comm = comm[:i]
	}
	name := string(comm)
	return name, name != ""
}

// workingDir asks lsof, since macOS only exposes a process's directory
// through proc_pidinfo, which needs cgo.
func workingDir(pid int) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn")
	// In the C locale, which a server started outside a terminal may have,
	// lsof writes "é" in a path as "\xc3\xa9".
	cmd.Env = append(os.Environ(), "LC_ALL=en_US.UTF-8")
	// Otherwise a child lsof left behind holds the output open past the
	// timeout.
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

// processArgs works only for the same user's processes. macOS leaves out
// the environment of Apple's own programs, such as /bin/sh, so FLOE_AGENT on
// a shell script is seen only once the script execs the agent.
func processArgs(pid int) (agentscreen.Program, bool) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return agentscreen.Program{}, false
	}
	return parseProcArgs(raw)
}
