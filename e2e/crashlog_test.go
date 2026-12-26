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

	// A real crash can lock up on macOS, while Go writes what each goroutine was
	// doing. So its last words are written for it.
	path := filepath.Join(state, "floe", "server.log")
	server, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	const lastWords = "panic: the last words of a server"
	if _, err := server.WriteString(lastWords + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(serverPID(t, runtime), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	tm.waitFor("lost the connection to the floe server")
	tm.waitExit()

	again := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	again.waitFor(" 1 sh ")
	log, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), lastWords) {
		t.Fatalf("the log no longer says how the last server ended:\n%s", log)
	}
}
