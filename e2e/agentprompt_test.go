package e2e

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A prompt is prose for an agent, so a shell must never get to run it.
func TestAgentPromptIsNotRunByAShell(t *testing.T) {
	t.Parallel()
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

// Claude Code's first hook runs before it reads keys. Typed that early, the
// prompt and its enter reach it as one paste, which it does not submit.
func TestAFirstPromptWaitsForClaudeToReadKeys(t *testing.T) {
	t.Parallel()
	dir := fakeClaudeDir(t)
	tm := launchWith(t, options{w: 100, h: 30, env: []string{fakeClaudeEnv + "=" + dir}})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	a := &asking{term: tm, dir: dir}
	a.touch("slow")

	tm.mustFloe("agent", "start", "--prompt", "fix it", "--", filepath.Join(dir, "claude"))
	// The terminal may hand it over in several reads.
	typed := func() string { return strings.ReplaceAll(a.read("keys"), "\"\nlate \"", "") }
	tm.waitUntil("the prompt to arrive", func(string) bool { return strings.Contains(typed(), `\r`) })
	if got, want := typed(), `late "\x1b[200~fix it\x1b[201~\r"`+"\n"; got != want {
		t.Fatalf("typed %s, want a paste of its own, then enter: %s", got, want)
	}
}

// What an agent last reported can lag behind its window, and enter approves
// what a dialog asks.
func TestAgentPromptNeverAnswersADialog(t *testing.T) {
	t.Parallel()
	a := askWith(t, fakeCall{ID: "c1", Tool: "WebFetch", Input: json.RawMessage(runRemove)})
	if out := a.mustFloe("agent", "list"); !strings.Contains(out, "working") {
		t.Fatalf("the agent should have said only that it works:\n%s", out)
	}

	r := a.floe("", "agent", "prompt", "1:1", "also fix the tests")
	time.Sleep(200 * time.Millisecond)
	if keys, got := a.read("keys"), a.read("result"); keys != "" || got != "" {
		t.Errorf("typed %s, which picked %q", keys, got)
	}
	if r.code != 4 || !strings.Contains(r.stderr, "waiting for an answer") {
		t.Errorf("%+v; want exit 4 saying it is waiting for an answer", r)
	}
}
