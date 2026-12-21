package e2e

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// reportFrom says that the agent in pane is in state, the way its hooks
// would, but from outside every terminal, so no client sees it as input.
func (tm *term) reportFrom(pane int, state, kind, message string) {
	tm.t.Helper()
	env := append(slices.Clone(tm.env), fmt.Sprintf("FLOE_PANE=%d", pane))
	args := []string{"agent", "report", state, "--kind", kind}
	if message != "" {
		args = append(args, "--message", message)
	}
	cmd := exec.Command(binary, args...)
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		tm.t.Fatalf("floe %v: %v: %s", args, err, out)
	}
}

// agentStatus is what floe agent list says about the agent in target, such
// as "claude  done", or "" when it lists none there.
func (tm *term) agentStatus(target string) string {
	tm.t.Helper()
	for line := range strings.Lines(tm.mustFloe("agent", "list")) {
		if strings.HasPrefix(strings.TrimSpace(line), target+" ") {
			return line
		}
	}
	return ""
}

// countNotifications counts the desktop notifications with text in them.
func (tm *term) countNotifications(text string) int {
	n := 0
	for _, s := range tm.shownNotifications() {
		if strings.Contains(s, text) {
			n++
		}
	}
	return n
}

func TestOnlyTheMostRecentlyActiveTerminalNotifies(t *testing.T) {
	runtime := runtimeDir(t)
	a := launchWith(t, options{w: 100, h: 30, runtime: runtime})
	a.waitFor(" 1 sh ")
	a.waitPrompts(1)
	a.prefix("|")
	a.waitFor(" 2 sh ")
	a.waitPrompts(2)
	b := launchWith(t, options{w: 100, h: 30, runtime: runtime})
	b.waitFor(" 2 sh ")
	b.waitPrompts(2)

	// The user turns to terminal B and types there, in window 2.
	b.send("\x1b[I")
	b.typeLine("echo b-$((1+1))")
	b.waitFor("b-2")

	// Window 1's agent asks something: only B, the terminal in use, says so.
	a.reportFrom(1, "blocked", "claude", "Allow rm?")
	b.waitNotification("floe: claude in 1:1 needs you: Allow rm?")
	// A has had the alert by the time it shows what it is typed next.
	a.send("\x1b[I")
	a.typeLine("echo a-$((2+1))")
	a.waitFor("a-3")
	if got := a.shownNotifications(); len(got) > 0 {
		t.Errorf("B was in use, yet A notified too: %q", got)
	}

	// Now A is the one in use: the agent finishing is A's to tell.
	a.reportFrom(1, "working", "claude", "")
	b.waitStatus("•1")
	a.reportFrom(1, "idle", "claude", "")
	a.waitNotification("floe: claude in 1:1 is done")
	b.waitStatus("✓1")
	// B has had the alert by the time it shows what it is typed next.
	b.typeLine("echo b-$((2+2))")
	b.waitFor("b-4")
	if got := a.shownNotifications(); len(got) != 1 {
		t.Errorf("A should notify once, that the agent is done: %q", got)
	}
	if got := b.shownNotifications(); len(got) != 1 {
		t.Errorf("A was in use, yet B notified again: %q", got)
	}
}

func TestAnAgentThatFinishesWhileTheTerminalIsInTheBackgroundIsDone(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	// The user switches to another app, with the agent's window on screen.
	tm.send("\x1b[O")
	// The client tells the server on the connection its keys go over, so
	// once these show, the server knows.
	tm.typeLine("echo away-$((1+1))")
	tm.waitFor("away-2")

	tm.reportFrom(1, "working", "claude", "")
	tm.reportFrom(1, "idle", "claude", "")
	if got := tm.agentStatus("1:1"); !strings.Contains(got, "claude  done") {
		t.Fatalf("the agent finished with the terminal in the background, yet the list says %q", got)
	}
	tm.waitNotification("floe: claude in 1:1 is done")
	if n := tm.countNotifications("is done"); n != 1 {
		t.Errorf("want one notification that it is done, got %q", tm.shownNotifications())
	}

	// Coming back to the terminal sees it.
	tm.send("\x1b[I")
	tm.waitUntil("the agent to be seen", func(string) bool {
		return strings.Contains(tm.agentStatus("1:1"), "claude  idle")
	})
}

func TestAnAgentThatFinishesOnScreenIsNotDone(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	tm.reportFrom(1, "working", "claude", "")
	tm.reportFrom(1, "idle", "claude", "")
	if got := tm.agentStatus("1:1"); !strings.Contains(got, "claude  idle") {
		t.Errorf("the user watched it finish, yet the list says %q", got)
	}
	// Anything written after the agent finished comes after any
	// notification about it too.
	tm.typeLine("echo after-$((1+1))")
	tm.waitFor("after-2")
	if got := tm.shownNotifications(); len(got) > 0 {
		t.Errorf("the user watched it finish, yet the desktop got %q", got)
	}
}
