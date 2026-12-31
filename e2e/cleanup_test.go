package e2e

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/drive"
)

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
		out, err := exec.Command("pgrep", "-f", drive.Runs(dir)+"[^ ]* server").Output()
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
	pid, running, err := drive.ServerPID(runtime)
	if err != nil {
		t.Errorf("find the test's server: %v", err)
	}
	return pid, running
}

// stopServer stops the server in a runtime directory, unless it already
// stopped. One that will not stop fails the test and is killed.
func stopServer(t *testing.T, env []string, runtime string) {
	t.Helper()
	serverStates.Lock()
	states := slices.Clone(serverStates.dirs[runtime])
	serverStates.Unlock()
	if err := drive.StopServer(binary, env, runtime, states...); err != nil {
		t.Error(err)
	}
}
