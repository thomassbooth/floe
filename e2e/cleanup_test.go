package e2e

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/socket"
)

// sweeper kills whatever runs the tests' floe once its input ends, as it does
// however the tests end: ctrl+c and a -timeout skip every cleanup. It looks
// more than once, as a client may be starting a server just then.
const sweeper = `cat >/dev/null
for i in 1 2 3; do
	pkill -KILL -f "$SWEEP"
	sleep 0.2
done
rm -rf "$SWEEP_DIR"
# What was started until now, after which there is no floe left to start.
sleep 0.2
pkill -KILL -f "$SWEEP"`

// startSweeper returns a way to have the sweeper do its work now.
func startSweeper(dir string) (sweep func(), err error) {
	cmd := exec.Command("/bin/sh", "-c", sweeper)
	cmd.Env = append(os.Environ(), "SWEEP="+runs(dir), "SWEEP_DIR="+dir)
	// Out of reach of the ctrl+c that ends the tests.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() {
		_ = in.Close()
		_ = cmd.Wait()
	}, nil
}

// runs matches the command line of every floe in dir or in a folder there, such as
// one that a test installs, and of no other.
func runs(dir string) string { return filepath.Base(dir) + "/([^ ]*/)?floe" }

// ownDir is t.TempDir for a floe to run from: the sweeper finds it there, and what it
// started, also if the tests are cut short.
func ownDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(filepath.Dir(binary), "own")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

// checkNoServers fails if servers of the floe built in dir are still there a
// moment from now.
func checkNoServers(dir string) error {
	deadline := time.Now().Add(2 * time.Second)
	for {
		out, err := exec.Command("pgrep", "-f", runs(dir)+"[^ ]* server").Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return nil
		}
		if err != nil {
			return fmt.Errorf("look for servers left running: %w", err)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the tests left servers running, which are now killed: processes %s", strings.Join(strings.Fields(string(out)), ", "))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// serverStates are the state directories that a server may log in, by its
// runtime directory: its log is where the client that started it said.
var serverStates struct {
	sync.Mutex
	dirs map[string][]string
}

func addServerState(runtime, state string) {
	serverStates.Lock()
	defer serverStates.Unlock()
	if serverStates.dirs == nil {
		serverStates.dirs = make(map[string][]string)
	}
	serverStates.dirs[runtime] = append(serverStates.dirs[runtime], state)
}

// serverRunning says which process is the server in a runtime directory.
func serverRunning(t *testing.T, runtime string) (pid int, running bool) {
	t.Helper()
	pid, err := socket.ServerPID(filepath.Join(runtime, "floe", "default.sock"))
	if err != nil && !errors.Is(err, socket.ErrNotRunning) {
		t.Errorf("find the test's server: %v", err)
	}
	return pid, err == nil
}

// stopServer stops the server in a runtime directory, unless it already
// stopped. One that will not stop fails the test and is killed.
func stopServer(t *testing.T, env []string, runtime string) {
	t.Helper()
	pid, running := serverRunning(t, runtime)
	if !running {
		return
	}
	// kill-server gives up by itself well before this.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	kill := exec.CommandContext(ctx, binary, "kill-server")
	kill.Env = env
	out, err := kill.CombinedOutput()
	if err != nil {
		if _, running := serverRunning(t, runtime); !running {
			return // It was stopping already, and finished first.
		}
	}
	if err == nil && waitEnded(pid, 5*time.Second) {
		return
	}

	before := serverLog(runtime, pid)
	// Go programs print what every goroutine is doing and end.
	_ = syscall.Kill(pid, syscall.SIGQUIT)
	if !waitEnded(pid, 5*time.Second) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		if !waitEnded(pid, 5*time.Second) {
			t.Errorf("the test's server, process %d, is still there after SIGKILL", pid)
		}
	}
	dump := strings.TrimPrefix(serverLog(runtime, pid), before)
	const logTail, dumpHead = 4 << 10, 64 << 10
	if len(before) > logTail {
		before = "..." + before[len(before)-logTail:]
	}
	if len(dump) > dumpHead {
		dump = dump[:dumpHead] + "..."
	}
	t.Errorf("the test's server, process %d, would not stop and was killed\nkill-server: %v: %s\nend of its log:\n%s\nits goroutines:\n%s", pid, err, out, before, dump)
}

func waitEnded(pid int, limit time.Duration) bool {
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
func serverLog(runtime string, pid int) string {
	serverStates.Lock()
	states := slices.Clone(serverStates.dirs[runtime])
	serverStates.Unlock()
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
