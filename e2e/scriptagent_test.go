package e2e

import (
	"path/filepath"
	"testing"
)

// A shell that starts a script is the same process under the same name before
// and after, so floe can look at it too early to tell what it becomes.
func TestAnAgentThatIsAShellScriptIsKnownHoweverEarlyFloeLooks(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	codex := filepath.Join(t.TempDir(), "codex")
	writeProgram(t, codex, "echo started\nread line\n")
	tm.typeLine("(sleep 1; exec " + codex + ")")
	tm.waitFor("started")
	tm.waitFor(" 1 codex ")
}
