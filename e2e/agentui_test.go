package e2e

import (
	"fmt"
	"image/color"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// reportAgent reports from the focused window's shell, as an agent's hooks
// would. Pane 0 is the focused window's own.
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

// hold keeps a program running in the focused window, and waits for its title to say
// so. An agent is only reported there after this: with a shell at its prompt, floe
// takes it as gone once it looks.
func (tm *term) hold() {
	tm.t.Helper()
	tm.typeLine("clear; sleep 600")
	tm.waitUntil("the title of what runs", sleeps.MatchString)
}

func (tm *term) statusLine() string {
	lines := tm.lines()
	return lines[len(lines)-1]
}

func (tm *term) waitStatus(text string) {
	tm.t.Helper()
	tm.waitUntil(fmt.Sprintf("status bar to show %q", text), func(string) bool {
		return strings.Contains(tm.statusLine(), text)
	})
}

func (tm *term) shownNotifications() []string {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return slices.Clone(tm.notifications)
}

func (tm *term) waitNotification(text string) {
	tm.t.Helper()
	tm.waitUntil(fmt.Sprintf("a notification of %q", text), func(string) bool {
		return slices.ContainsFunc(tm.shownNotifications(), func(n string) bool { return strings.Contains(n, text) })
	})
}

// violetWarn is the default theme's Warn color.
var violetWarn = color.RGBA{R: 0xFB, G: 0xBF, B: 0x24, A: 0xFF}

var violetError = color.RGBA{R: 0xF8, G: 0x71, B: 0x71, A: 0xFF}

var violetAccent = color.RGBA{R: 0x8B, G: 0x5C, B: 0xF6, A: 0xFF}

// sleeps is the title of a window that hold keeps busy.
var sleeps = regexp.MustCompile(`─ \d+ ([?✓✗~] )?sleep `)

func TestAgentStatesShowOnWindowsAndTabs(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.hold()
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(1)

	// Window 1's agent asks something while window 2 has focus.
	tm.reportAgent(1, "blocked", "claude", "Allow rm -rf build?")
	tm.waitStatus("claude in 1:1 needs you · ctrl+b g")
	tm.waitNotification("floe: claude in 1:1 needs you: Allow rm -rf build?")
	// Window 2 is named after the command that reported it until that is done.
	tm.waitFor(" 2 sh ")
	t.Logf("blocked:\n%s", tm.screen())
	lines := tm.lines()
	if !strings.HasPrefix(lines[0], "╭─ 1 ? sleep claude ─") {
		t.Errorf("the title should have the blocked marker after its number: %q", lines[0])
	}
	if !strings.HasPrefix(lines[28], "╰─ waiting ") {
		t.Errorf("how long it has waited should be on the bottom border: %q", lines[28])
	}
	if !strings.Contains(tm.statusLine(), "1 needs you") {
		t.Errorf("the bar should show it: %q", tm.statusLine())
	}
	if x := tm.numberAt(1); x < 0 || !sameColor(tm.fg(x, 29), violetWarn) {
		t.Errorf("the number of the window should have the warning color: %q", tm.statusLine())
	}
	if got := tm.fg(0, 10); sameColor(got, violetWarn) {
		t.Error("only the title and what is on the border should have the warning color")
	}

	// Answered and back at work: the window calms down.
	tm.reportAgent(1, "working", "claude", "")
	tm.waitUntil("the marker to go", func(string) bool {
		return strings.HasPrefix(tm.lines()[0], "╭─ 1 sleep claude ─") && !strings.Contains(tm.statusLine(), "needs you")
	})
	if strings.Contains(tm.lines()[28], "waiting") {
		t.Errorf("nothing waits now: %q", tm.lines()[28])
	}

	// Finished while no one looked.
	tm.reportAgent(1, "idle", "claude", "")
	tm.waitUntil("the done marker", func(string) bool {
		return strings.HasPrefix(tm.lines()[0], "╭─ 1 ✓ sleep claude ─")
	})
	tm.waitNotification("floe: claude in 1:1 is done")

	// Looking at it clears it, and an agent at rest is a plain window.
	tm.prefix("h")
	tm.waitUntil("the done marker to go", func(string) bool {
		return strings.HasPrefix(tm.lines()[0], "╭─ 1 sleep claude ─")
	})
	if n := len(tm.shownNotifications()); n != 2 {
		t.Errorf("want one notification per agent that wanted someone, got %q", tm.shownNotifications())
	}
}

func TestNextAgentJumpsAcrossSessions(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.hold()
	tm.prefix("C")
	tm.waitBadge("2")
	tm.waitPrompts(1)

	tm.prefix("g")
	tm.waitStatus("no agent is waiting for you")

	tm.reportAgent(1, "blocked", "claude", "Continue?")
	tm.waitStatus("claude in 1:1 needs you")
	tm.prefix("g")
	tm.waitBadge("1")
	tm.waitAsks("Continue?")
	tm.waitFor("─ waiting ")
	if _, y := tm.find("− □ ×"); y != 0 {
		t.Errorf("the agent's window should have focus:\n%s", tm.screen())
	}

	tm.reportFrom(1, "working", "claude", "")
	tm.waitAgent("working")
	tm.prefix("g")
	tm.waitStatus("no agent is waiting for you")
}

func TestAgentListSwitchesToTheAgentPicked(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.hold()
	tm.report(1, "working", "--kind", "codex")
	tm.waitUntil("the agent to be at work", func(string) bool { return strings.Contains(tm.mustFloe("agent", "list"), "codex  working") })
	tm.prefix("C")
	tm.waitBadge("2")
	tm.waitPrompts(1)
	tm.hold()
	tm.report(2, "blocked", "--kind", "claude", "--message", "Run the tests?")
	tm.waitStatus("  1 needs you")

	tm.prefix("w")
	tm.waitFor("Agents  2")
	t.Logf("agents:\n%s", tm.screen())
	blockedX, blockedY := tm.find("2:1 · claude")
	workingX, workingY := tm.find("1:1 · codex")
	if workingY <= blockedY || blockedX != workingX {
		t.Errorf("the blocked agent should come first, lined up with the rest:\n%s", tm.screen())
	}
	tm.find("Run the tests?")

	tm.send("j")
	tm.send("\r")
	tm.waitBadge("1")
	tm.waitUntil("the list to close", func(s string) bool { return !strings.Contains(s, "Agents  2") })

	// A click on an agent goes there too.
	tm.prefix("w")
	tm.waitFor("Agents  2")
	x, y := tm.find("2:1 · claude")
	tm.click(x+4, y)
	tm.waitBadge("2")
	tm.waitUntil("the list to close", func(s string) bool { return !strings.Contains(s, "Agents  2") })
}

func TestSwitcherShowsEachSessionsAgents(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.hold()
	tm.prefix("C")
	tm.waitBadge("2")
	tm.waitPrompts(1)
	tm.reportAgent(1, "blocked", "claude", "")
	tm.waitStatus("  1 needs you")

	tm.prefix("s")
	tm.waitFor("enter switch")
	tm.waitUntil("session 1 to count its agent", func(s string) bool {
		for _, l := range strings.Split(s, "\n") {
			if strings.Contains(l, " 1  ") && strings.Contains(l, "1 window  ? 1") {
				return true
			}
		}
		return false
	})
}

func TestNotifyOffKeepsNotificationsOffTheDesktop(t *testing.T) {
	t.Parallel()
	config := t.TempDir()
	writeConfig(t, config, "animations off\nnotify off\n")
	tm := launchWith(t, options{w: 100, h: 30, config: config, animate: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.hold()
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(1)

	tm.reportAgent(1, "blocked", "claude", "")
	tm.waitStatus("claude in 1:1 needs you")
	// Anything written after the alert comes after its notification too.
	tm.typeLine("echo after-$((1+1))")
	tm.waitFor("after-2")
	if got := tm.shownNotifications(); len(got) > 0 {
		t.Fatalf("notify is off, yet the desktop got %q", got)
	}
}
