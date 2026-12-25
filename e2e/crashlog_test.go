package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// The log of a server that crashed is first wanted once floe has been started
// again, to get back to work.
func TestWhatACrashedServerLoggedIsThereAfterTheNextStarts(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	tm := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	tm.waitFor(" 1 sh ")

	// The runtime writes every goroutine to the log, as it does for a crash.
	if err := syscall.Kill(serverPID(t, runtime), syscall.SIGQUIT); err != nil {
		t.Fatal(err)
	}
	tm.waitFor("lost the connection to the floe server")
	tm.waitExit()

	again := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	again.waitFor(" 1 sh ")
	log, err := os.ReadFile(filepath.Join(state, "floe", "server.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "SIGQUIT") {
		t.Fatalf("the log no longer says how the last server ended:\n%s", log)
	}
}
