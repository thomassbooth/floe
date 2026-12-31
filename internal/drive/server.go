package drive

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/socket"
)

// ServerPID says which process is the server in a runtime directory, if one is.
func ServerPID(runtime string) (pid int, running bool, err error) {
	pid, err = socket.ServerPID(filepath.Join(runtime, "floe", "default.sock"))
	if errors.Is(err, socket.ErrNotRunning) {
		return 0, false, nil
	}
	return pid, err == nil, err
}

// StopServer stops the server in a runtime directory, unless it already stopped.
// One that will not stop is killed, and the error tells what it was doing. states
// are the state directories it may log in.
func StopServer(binary string, env []string, runtime string, states ...string) error {
	pid, running, err := ServerPID(runtime)
	if err != nil {
		return fmt.Errorf("find the server: %w", err)
	}
	if !running {
		return nil
	}
	// kill-server gives up by itself well before this.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	kill := exec.CommandContext(ctx, binary, "kill-server")
	kill.Env = env
	out, err := kill.CombinedOutput()
	if err != nil {
		if _, running, findErr := ServerPID(runtime); findErr == nil && !running {
			return nil // It was stopping already, and finished first.
		}
	}
	if err == nil && WaitEnded(pid, 5*time.Second) {
		return nil
	}

	before := serverLog(states, pid)
	left := ""
	// Go programs print what every goroutine is doing and end.
	_ = syscall.Kill(pid, syscall.SIGQUIT)
	if !WaitEnded(pid, 5*time.Second) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		if !WaitEnded(pid, 5*time.Second) {
			left = ", and is still there after SIGKILL"
		}
	}
	dump := strings.TrimPrefix(serverLog(states, pid), before)
	const logTail, dumpHead = 4 << 10, 64 << 10
	if len(before) > logTail {
		before = "..." + before[len(before)-logTail:]
	}
	if len(dump) > dumpHead {
		dump = dump[:dumpHead] + "..."
	}
	return fmt.Errorf("the server, process %d, would not stop and was killed%s\nkill-server: %v: %s\nend of its log:\n%s\nits goroutines:\n%s", pid, left, err, out, before, dump)
}

// WaitEnded says whether a process ended within the limit.
func WaitEnded(pid int, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true
}

// serverLog finds the log of a server by the process ID on its lines.
func serverLog(states []string, pid int) string {
	for _, state := range states {
		path := filepath.Join(state, "floe", "server.log")
		// Some tests put a pipe there, which could be read forever.
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		raw, _ := os.ReadFile(path)
		if strings.Contains(string(raw), fmt.Sprintf("floe server %d: ", pid)) {
			return string(raw)
		}
	}
	return "(no log found)"
}
