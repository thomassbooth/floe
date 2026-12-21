package e2e

import (
	"os"
	"path/filepath"
	"testing"
)

// An agent's window is titled after the agent, even when its process is
// named something else, as a script run by sh or Claude Code's native
// build named after its version are.
func TestAnAgentsWindowIsTitledAfterIt(t *testing.T) {
	// A short path, so the command fits on one line.
	dir, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	script := filepath.Join(dir, "claude")
	body := "#!/bin/sh\nprintf ' Do you want to proceed?\\n \\342\\235\\257 1. Yes\\n   2. No (esc)\\n'\nsleep 30\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(script)
	tm.waitFor("Do you want to proceed?")
	tm.waitFor("╭─ 1 claude ")

	tm.send("\x03") // ctrl+c ends it; the shell is back
	tm.waitFor("╭─ 1 sh ")
}
