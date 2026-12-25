package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTheUserIsToldOnceWhenSessionsStopBeingSaved(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	tm := launchWith(t, options{w: 320, h: 30, state: state})
	tm.waitPrompts(1)
	waitSaved(t, state, 1)

	dir := filepath.Join(state, "floe")
	writable := func(yes bool) {
		mode := os.FileMode(0o500)
		if yes {
			mode = 0o700
		}
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	const message = "sessions not saved"

	writable(false)
	tm.prefix("|")
	tm.waitPrompts(2)
	tm.waitFor(message)

	// Later changes fail too, but that has been said.
	tm.prefix("|")
	tm.waitPrompts(3)
	time.Sleep(2 * time.Second)
	if s := tm.screen(); strings.Contains(s, message) {
		t.Fatalf("told again about the same failure:\n%s", s)
	}

	writable(true)
	tm.prefix("|")
	tm.waitPrompts(4)
	waitSaved(t, state, 4)

	writable(false)
	tm.prefix("|")
	tm.waitPrompts(5)
	tm.waitFor(message)

	raw, err := os.ReadFile(filepath.Join(dir, "server.log"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), message); n != 2 {
		t.Errorf("the server log should have each failure once, not %d times:\n%s", n, raw)
	}
}
