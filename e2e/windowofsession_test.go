package e2e

import (
	"strings"
	"testing"
)

func TestARenamePromptNeverNamesAnotherSessionsWindow(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.startAgent(1)
	tm.waitSidebar(" ▌• ")
	tm.prefix("C")
	tm.waitBadge("2")
	tm.waitPrompts(1)
	tm.startAgent(2)
	tm.waitOrder("1", "2")

	tm.prefix(",")
	tm.waitFor("rename window")

	// The prompt lets a click on the sidebar through, which here shows the
	// agent of session 1. Both sessions call their only window 1.
	row := tm.headingRow("1") + 1
	tm.click(4, row)
	tm.waitUntil("session 1 in front", func(string) bool { return strings.HasPrefix(tm.sidebar()[row], " ▌") })
	tm.waitUntil("the prompt to close with the window it was for", func(s string) bool {
		return !strings.Contains(s, "rename window")
	})
	t.Logf("after the switch:\n%s", tm.screen())

	// What is typed next is for the program on screen, not a name.
	tm.typeLine("mine")
	tm.waitFor("│mine")
	if bar := tm.lines()[29]; strings.Contains(bar, "mine") {
		t.Errorf("window 1 of session 1 was renamed: %q", bar)
	}
	if side := strings.Join(tm.sidebar(), "\n"); strings.Contains(side, "mine") {
		t.Errorf("a window was renamed:\n%s", side)
	}
}

func TestAScriptNamingAWindowOfAnotherSessionReachesOnlyThat(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	tm.mustFloe("new", "-d", "-s", "other")
	if out := tm.mustFloe("split-right", "-t", "other:1"); out != "other:2\n" {
		t.Fatalf("split-right printed %q", out)
	}

	// The session on screen has a window 2 as well.
	tm.mustFloe("rename-window", "-t", "other:2", "logs")
	tm.mustFloe("read", "-t", "other:logs")
	tm.expectExit(1, "", "read", "-t", "1:logs")
	if s := tm.screen(); strings.Contains(s, "logs") {
		t.Fatalf("a window of the session on screen was renamed:\n%s", s)
	}

	tm.mustFloe("kill-window", "-t", "other:2")
	tm.waitUntil("other:2 to close", func(string) bool { return tm.floe("", "read", "-t", "other:logs").code != 0 })
	tm.mustFloe("read", "-t", "other:1")
	tm.mustFloe("read", "-t", "1:2")
	if s := tm.screen(); !strings.Contains(s, " 2 sh ") {
		t.Fatalf("window 2 of the session on screen closed:\n%s", s)
	}
}
