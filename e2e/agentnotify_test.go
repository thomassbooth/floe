package e2e

import (
	"strings"
	"testing"
)

// agentStatus is what floe agent list says about target, such as
// "claude  done", or "".
func (tm *term) agentStatus(target string) string {
	tm.t.Helper()
	// Whoever runs the tests can be an agent, which is not told all without the flag.
	for line := range strings.Lines(tm.mustFloe("agent", "list", "--sandbox-text")) {
		if strings.HasPrefix(strings.TrimSpace(line), target+" ") {
			return line
		}
	}
	return ""
}

func (tm *term) countNotifications(text string) int {
	n := 0
	for _, s := range tm.shownNotifications() {
		if strings.Contains(s, text) {
			n++
		}
	}
	return n
}

func TestAnAgentThatFinishesWhileTheTerminalIsInTheBackgroundIsDone(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	// The user switches to another app, with the agent's window on screen.
	tm.send("\x1b[O")
	// The client tells the server on the connection its keys go over, so
	// once these show, the server knows.
	tm.typeLine("echo away-$((1+1))")
	tm.waitFor("away-2")

	tm.hold()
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
