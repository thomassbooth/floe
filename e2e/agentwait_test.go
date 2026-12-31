package e2e

import (
	"strings"
	"testing"
	"time"
)

func TestAgentWaitEndsWhenTheAgentLeavesItsWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("agent", "wait", "1:1", "--until", "idle", "--timeout", patienceFlag)

	blocked, exit := make(chan ran, 1), make(chan ran, 1)
	go func() {
		blocked <- tm.floe("", "agent", "wait", "1:1", "--until", "blocked", "--timeout", patienceFlag)
	}()
	go func() { exit <- tm.floe("", "agent", "wait", "1:1", "--until", "exit", "--timeout", patienceFlag) }()
	time.Sleep(time.Second) // for both to have seen the agent
	tm.typeLine("quit")
	if r := <-exit; r.code != 0 {
		t.Errorf("--until exit: %+v", r)
	}
	if r := <-blocked; r.code != 3 || !strings.Contains(r.stderr, "the agent exited") {
		t.Errorf("--until blocked: %+v; want exit 3 saying the agent exited", r)
	}
}

// The server ends with its last window, which is no reason to say that it was lost.
func TestAgentWaitEndsWithTheLastWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitPrompts(1)
	tm.mustFloe("agent", "start", "--session", "1", "--", fakeAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("agent", "wait", "1:2", "--until", "idle", "--timeout", patienceFlag)
	tm.mustFloe("kill-window", "-t", "1:1")

	exit := make(chan ran, 1)
	go func() { exit <- tm.floe("", "agent", "wait", "1:2", "--until", "exit", "--timeout", patienceFlag) }()
	time.Sleep(time.Second) // for it to have seen the agent
	tm.expectExit(3, "1:2: the ", "agent", "prompt", "1:2", "quit", "--wait", "--timeout", patienceFlag)
	if r := <-exit; r.code != 0 {
		t.Errorf("--until exit: %+v", r)
	}
}

// A script may start to wait only after a quick agent's window has closed.
func TestAgentWaitForAnExitThatHasHappened(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	target := strings.TrimSpace(tm.mustFloe("agent", "start", "--no-focus", "--", "/bin/sh", "-c", "exit 0"))
	tm.waitUntil("the window to close", func(string) bool {
		return !strings.Contains(tm.mustFloe("agent", "list", "--all"), target)
	})

	tm.mustFloe("agent", "wait", target, "--until", "exit", "--timeout", patienceFlag)
	tm.expectExit(1, "no such window", "agent", "wait", target)
	// A name that fits no window is more likely a slip.
	tm.expectExit(1, "no such window", "agent", "wait", "1:reviewer", "--until", "exit")
}

func TestAPromptThatStartsNothingSaysHowTheAgentCanReport(t *testing.T) {
	t.Parallel()
	for kind, hint := range map[string]string{
		"codex": "(floe agent install codex)",
		"aider": "(floe agent help says how, under report)",
	} {
		t.Run(kind, func(t *testing.T) {
			tm := startPlayer(t, kind, "HOOKING "+plainPlayer, "ready")
			tm.does(1, "draw rest")
			tm.waitStatusOf("1:1", kind+"  idle")
			tm.expectExit(124, "does it report its state? "+hint, "agent", "prompt", "1:1", "hello", "--wait", "--start-timeout", "500ms")
		})
	}
}
