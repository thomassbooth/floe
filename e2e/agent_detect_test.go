package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The process may be named something else, as a script run by sh or Claude
// Code's native build named after its version are.
func TestAnAgentsWindowIsTitledAfterIt(t *testing.T) {
	t.Parallel()
	// A short path, so the command fits on one line.
	dir, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	script := filepath.Join(dir, "claude")
	writeProgram(t, script, "printf ' Do you want to proceed?\\n \\342\\235\\257 1. Yes\\n   2. No (esc)\\n'\nsleep 30\n")

	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(script)
	tm.waitFor("Do you want to proceed?")
	tm.waitFor(" 1 ? claude ")

	tm.interrupt() // ctrl+c ends it; the shell is back
	tm.waitFor(" 1 sh ")
}

// On a Mac the Pythons of Homebrew and of Apple start again as a program called Python.
func TestAnAgentInPythonIsKnown(t *testing.T) {
	t.Parallel()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("needs python3")
	}
	script := filepath.Join(t.TempDir(), "aider")
	if err := os.WriteFile(script, []byte("import time\nprint('up', flush=True)\ntime.sleep(60)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tm := launch(t, 100, 12)
	tm.waitPrompts(1)
	tm.typeLine("clear; " + python + " " + script)
	tm.waitFor("│up ")
	tm.waitUntil("the agent to be known", func(string) bool { return strings.Contains(tm.mustFloe("agent", "list"), "aider") })
}

// Another well-known program can have an agent's name.
func TestAProgramThatOnlySharesAnAgentsNameIsNone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	config := t.TempDir()
	writeProgram(t, filepath.Join(dir, "copilot"), "echo \"copilot runs $*\"\nsleep 30\n")
	tm := launchWith(t, options{w: 100, h: 30, config: config})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("PATH=" + dir + ":$PATH; clear")
	noAgent := func(when string) {
		t.Helper()
		tm.waitTitle("╭─ ")
		if out := tm.mustFloe("agent", "list"); strings.Contains(out, "copilot") {
			t.Fatalf("%s:\n%s", when, out)
		}
	}

	tm.typeLine("copilot svc deploy")
	tm.waitFor("copilot runs svc deploy")
	time.Sleep(time.Second) // for floe to have looked at it
	noAgent("the AWS Copilot CLI is no agent")
	tm.interrupt()
	tm.waitTitle("╭─ 1 sh ")

	tm.typeLine("copilot --resume")
	tm.waitFor("copilot runs --resume")
	tm.waitUntil("the agent", func(string) bool {
		return strings.Contains(tm.mustFloe("agent", "list"), "copilot")
	})
	writeConfig(t, config, "animations off\nnot-agents copilot\n")
	tm.waitUntil("floe to take it for none", func(string) bool {
		return !strings.Contains(tm.mustFloe("agent", "list"), "copilot")
	})
}
