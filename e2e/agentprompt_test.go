package e2e

import (
	"strings"
	"testing"
)

// A prompt is prose for an agent, so a shell must never get to run it.
func TestAgentPromptIsNotRunByAShell(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	const prompt = "echo ran-$((40+2))"

	refused := func(when string, args ...string) {
		t.Helper()
		r := tm.floe("", append([]string{"agent", "prompt", "1:1", prompt}, args...)...)
		// Typed after the prompt would have been, so once it shows the prompt
		// would too.
		tm.typeLine("echo " + when + "-$((1+1))")
		tm.waitFor(when + "-2")
		if s := tm.screen(); strings.Contains(s, "ran-") {
			t.Errorf("%s: the shell got the prompt:\n%s", when, s)
		}
		if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "no agent is running") {
			t.Errorf("%s: %+v; want exit 1 saying no agent is running", when, r)
		}
	}

	refused("never-started")
	refused("with-wait", "--wait", "--start-timeout", "1s")

	// This agent exits without a word, last heard to be working.
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.typeLine("hi")
	tm.waitFor("got: hi")
	tm.typeLine("quit")
	tm.waitUntil("the shell's prompt after the agent", func(s string) bool {
		_, after, _ := strings.Cut(s, "got: hi")
		return strings.Contains(after, "$ ")
	})
	refused("exited")

	// A program floe does not know may be an agent all the same.
	tm.typeLine("echo cat-$((1)); cat")
	tm.waitFor("cat-1")
	tm.waitUntil("cat to be in front", func(string) bool {
		return tm.floe("", "agent", "prompt", "1:1", "hello cat").code == 0
	})
	tm.waitUntil("cat to repeat the prompt", func(s string) bool { return strings.Count(s, "hello cat") >= 2 })
}
