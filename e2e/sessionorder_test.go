package e2e

import (
	"regexp"
	"strings"
	"testing"
)

// headingRow finds a session's heading, which may name its machine.
func (tm *term) headingRow(session string) int {
	heading := regexp.MustCompile("^  " + regexp.QuoteMeta(session) + "( {2,}on .+)?$")
	for y, l := range tm.sidebar() {
		if heading.MatchString(l) {
			return y
		}
	}
	return -1
}

func (tm *term) waitOrder(first, second string) {
	tm.t.Helper()
	tm.waitUntil("session "+first+" above session "+second, func(string) bool {
		a, b := tm.headingRow(first), tm.headingRow(second)
		return a >= 0 && b >= 0 && a < b
	})
}

func TestDraggingASessionInTheSidebarReordersIt(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	tm := launchWith(t, options{w: 120, h: 30, sidebar: true, state: state, runtime: runtime})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.startAgent(1)
	tm.waitSidebar(" ▌• ")
	tm.prefix("C")
	tm.waitBadge("2")
	tm.waitPrompts(1)
	tm.startAgent(2)
	tm.waitOrder("1", "2")
	tm.prefix("(")
	tm.waitBadge("1")
	tm.waitOrder("1", "2")

	// Dragging shows where it will land, and nothing moves until the drop.
	tm.press(1, tm.headingRow("2"))
	tm.moveTo(1, sidebarTop+1)
	tm.moveTo(1, sidebarTop)
	tm.waitUntil("a line above session 1", func(string) bool { return strings.HasPrefix(tm.sidebar()[0], " ━━") })
	t.Logf("dragging:\n%s", tm.screen())
	tm.waitOrder("1", "2")
	tm.release(1, sidebarTop)
	tm.waitOrder("2", "1")
	tm.waitBadge("1") // a drag does not switch
	if strings.Contains(tm.screen(), "━━") {
		t.Fatalf("the line stayed:\n%s", tm.screen())
	}
	t.Logf("dropped:\n%s", tm.screen())

	// A click still switches.
	tm.click(1, tm.headingRow("2"))
	tm.waitBadge("2")
	tm.waitOrder("2", "1")

	// The order comes back after a restart, in the session list too.
	tm.killServer()
	tm.waitExit()
	again := launchWith(t, options{w: 120, h: 30, sidebar: true, state: state, runtime: runtime})
	again.waitPrompts(1)
	again.prefix("s")
	again.waitFor("Sessions")
	again.waitUntil("session 2 listed first", func(s string) bool {
		two, one := strings.Index(s, " 2     1 window"), strings.Index(s, " 1     1 window")
		return two >= 0 && one >= 0 && two < one
	})
}
