package e2e

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"testing"
)

// reportAgent says, from the focused window's shell, that the agent in
// pane is in state, the way an agent's hooks would from its own window.
// Pane 0 is the focused window's own.
func (tm *term) reportAgent(pane int, state, kind, message string) {
	tm.t.Helper()
	cmd := fmt.Sprintf("%s agent report %s --kind %s", binary, state, kind)
	if pane != 0 {
		cmd = fmt.Sprintf("FLOE_PANE=%d %s", pane, cmd)
	}
	if message != "" {
		cmd += fmt.Sprintf(" --message '%s'", message)
	}
	tm.typeLine("clear; " + cmd)
}

// statusLine is the bottom row of the screen.
func (tm *term) statusLine() string {
	lines := tm.lines()
	return lines[len(lines)-1]
}

// waitStatus waits for the status bar to show text.
func (tm *term) waitStatus(text string) {
	tm.t.Helper()
	tm.waitUntil(fmt.Sprintf("status bar to show %q", text), func(string) bool {
		return strings.Contains(tm.statusLine(), text)
	})
}

// shownNotifications returns the desktop notifications so far.
func (tm *term) shownNotifications() []string {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return slices.Clone(tm.notifications)
}

// waitNotification waits for a desktop notification with text in it.
func (tm *term) waitNotification(text string) {
	tm.t.Helper()
	tm.waitUntil(fmt.Sprintf("a notification of %q", text), func(string) bool {
		return slices.ContainsFunc(tm.shownNotifications(), func(n string) bool { return strings.Contains(n, text) })
	})
}

// violetWarn is the default theme's color for an agent waiting for an
// answer.
var violetWarn = color.RGBA{R: 0xFB, G: 0xBF, B: 0x24, A: 0xFF}

func TestAgentStatesShowOnWindowsAndTabs(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)

	// Window 1's agent asks something while window 2 has focus.
	tm.reportAgent(1, "blocked", "claude", "Allow rm -rf build?")
	tm.waitStatus("claude in 1:1 needs you · ctrl+b g")
	tm.waitNotification("floe: claude in 1:1 needs you: Allow rm -rf build?")
	t.Logf("blocked:\n%s", tm.screen())
	lines := tm.lines()
	if !strings.HasPrefix(lines[0], "╭─ 1 sh ? ─") {
		t.Errorf("the title should end in the blocked marker: %q", lines[0])
	}
	if !strings.HasPrefix(lines[28], "╰─ Allow rm -rf build? ─") {
		t.Errorf("the question should be on the bottom border: %q", lines[28])
	}
	if !strings.Contains(tm.statusLine(), " 1 sh ?  2 sh ") || !strings.Contains(tm.statusLine(), "?1") {
		t.Errorf("the tab and the count should show it: %q", tm.statusLine())
	}
	if got := tm.fg(0, 10); !sameColor(got, violetWarn) {
		t.Errorf("the blocked window's border is %v, want the warning color", got)
	}

	// Answered and back at work: the window calms down.
	tm.reportAgent(1, "working", "claude", "")
	tm.waitUntil("the working marker", func(string) bool {
		return strings.HasPrefix(tm.lines()[0], "╭─ 1 sh • ─") && strings.Contains(tm.statusLine(), "•1")
	})
	if got := tm.fg(0, 10); sameColor(got, violetWarn) {
		t.Error("a working agent's window should lose the warning color")
	}
	if strings.Contains(tm.lines()[28], "Allow") {
		t.Errorf("the question should go: %q", tm.lines()[28])
	}

	// Finished while no one looked.
	tm.reportAgent(1, "idle", "claude", "")
	tm.waitUntil("the done marker", func(string) bool {
		return strings.HasPrefix(tm.lines()[0], "╭─ 1 sh ✓ ─") && strings.Contains(tm.statusLine(), "✓1")
	})
	tm.waitNotification("floe: claude in 1:1 is done")

	// Looking at it clears it, and an agent at rest is a plain window.
	tm.prefix("h")
	tm.waitUntil("the done marker to go", func(string) bool {
		return strings.HasPrefix(tm.lines()[0], "╭─ 1 sh ─") && !strings.Contains(tm.statusLine(), "✓")
	})
	if n := len(tm.shownNotifications()); n != 2 {
		t.Errorf("want one notification per agent that wanted someone, got %q", tm.shownNotifications())
	}
}

func TestNextAgentJumpsAcrossSessions(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("C")
	tm.waitBadge("2")
	tm.waitPrompts(1)

	tm.prefix("g")
	tm.waitStatus("no agent is waiting for you")

	tm.reportAgent(1, "blocked", "claude", "Continue?")
	tm.waitStatus("claude in 1:1 needs you")
	tm.prefix("g")
	tm.waitBadge("1")
	tm.waitFor("Continue?")
	if !tm.focusedTab("1 sh ?") {
		t.Errorf("the agent's window should have focus:\n%s", tm.screen())
	}

	tm.reportAgent(0, "working", "claude", "")
	tm.waitStatus("•1")
	tm.prefix("g")
	tm.waitStatus("no agent is waiting for you")
}

func TestAgentListSwitchesToTheAgentPicked(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.reportAgent(0, "working", "codex", "")
	tm.waitStatus("•1")
	tm.prefix("C")
	tm.waitBadge("2")
	tm.waitPrompts(1)
	tm.reportAgent(0, "blocked", "claude", "Run the tests?")
	tm.waitStatus("?1 •1")

	tm.prefix("w")
	tm.waitFor("Agents · 2")
	t.Logf("agents:\n%s", tm.screen())
	blockedX, blockedY := tm.find("? blocked  2:1")
	workingX, workingY := tm.find("• working  1:1")
	if workingY <= blockedY || blockedX != workingX {
		t.Errorf("the blocked agent should come first, lined up with the rest:\n%s", tm.screen())
	}
	tm.find("Run the tests?")

	tm.send("j")
	tm.send("\r")
	tm.waitBadge("1")
	tm.waitUntil("the list to close", func(s string) bool { return !strings.Contains(s, "Agents · 2") })

	// A click on an agent goes there too.
	tm.prefix("w")
	tm.waitFor("Agents · 2")
	x, y := tm.find("? blocked  2:1")
	tm.click(x+4, y)
	tm.waitBadge("2")
	tm.waitUntil("the list to close", func(s string) bool { return !strings.Contains(s, "Agents · 2") })
}

func TestSwitcherShowsEachSessionsAgents(t *testing.T) {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("C")
	tm.waitBadge("2")
	tm.waitPrompts(1)
	tm.reportAgent(1, "blocked", "claude", "")
	tm.waitStatus("?1")

	tm.prefix("s")
	tm.waitFor("enter switch")
	tm.waitUntil("session 1 to count its agent", func(s string) bool {
		for _, l := range strings.Split(s, "\n") {
			if strings.Contains(l, " 1  ") && strings.Contains(l, "1 window  ?1") {
				return true
			}
		}
		return false
	})
}

func TestNotifyOffKeepsNotificationsOffTheDesktop(t *testing.T) {
	config := t.TempDir()
	writeConfig(t, config, "animations off\nnotify off\n")
	tm := launchWith(t, options{w: 100, h: 30, config: config, animate: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)

	tm.reportAgent(1, "blocked", "claude", "")
	tm.waitStatus("claude in 1:1 needs you")
	// Anything written after the alert comes after its notification too.
	tm.typeLine("echo after-$((1+1))")
	tm.waitFor("after-2")
	if got := tm.shownNotifications(); len(got) > 0 {
		t.Fatalf("notify is off, yet the desktop got %q", got)
	}
}
