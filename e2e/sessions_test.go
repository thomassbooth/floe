package e2e

import (
	"fmt"
	"strings"
	"testing"
)

func (tm *term) badge() string {
	lines := tm.lines()
	bar := lines[len(lines)-1]
	fields := strings.Fields(bar)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func (tm *term) waitBadge(name string) {
	tm.t.Helper()
	tm.waitUntil("session "+name+" in the status bar", func(string) bool { return tm.badge() == name })
}

func TestCreateAndCycleSessions(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("echo in-first")
	tm.waitFor("in-first")

	tm.prefix("C")
	tm.waitBadge("2")
	tm.waitUntil("a fresh screen", func(s string) bool { return !strings.Contains(s, "in-first") })
	tm.waitPrompts(1)
	tm.typeLine("echo in-second")
	tm.waitFor("in-second")

	tm.prefix("(")
	tm.waitBadge("1")
	tm.waitFor("in-first")
	if strings.Contains(tm.screen(), "in-second") {
		t.Fatal("session 2's output leaked into session 1")
	}

	tm.prefix(")")
	tm.waitBadge("2")
	tm.waitFor("in-second")
}

func TestSessionSwitcher(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.prefix("C")
	tm.waitBadge("2")

	tm.prefix("s")
	tm.waitFor("enter switch")
	t.Logf("switcher:\n%s", tm.screen())
	screen := tm.screen()
	if !strings.Contains(screen, "● 2") || !strings.Contains(screen, "1 window") {
		t.Fatalf("switcher should list both sessions with the current one marked:\n%s", screen)
	}

	tm.send("k")
	tm.send("\r")
	tm.waitBadge("1")
	tm.waitUntil("switcher to close", func(s string) bool { return !strings.Contains(s, "enter switch") })

	// Kill session 2 from the switcher; only session 1 remains.
	tm.prefix("s")
	tm.waitFor("enter switch")
	tm.send("j")
	tm.send("x")
	tm.waitUntil("session 2 to disappear", func(s string) bool {
		return !strings.Contains(s, "  2  ") && !strings.Contains(s, "● 2") && strings.Count(s, "window") == 1
	})
	tm.send("\x1b")
	tm.waitUntil("switcher to close", func(s string) bool { return !strings.Contains(s, "enter switch") })
	tm.waitBadge("1")
}

func TestRenameSession(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")

	tm.prefix("$")
	tm.waitFor("rename session")
	tm.send("\x15") // ctrl+u clears the current name
	tm.send("work")
	tm.waitFor("rename session  work")
	tm.send("\r")
	tm.waitBadge("work")

	// Escape cancels without renaming.
	tm.prefix("$")
	tm.waitFor("rename session")
	tm.send("X\x1b")
	tm.waitUntil("prompt to close", func(s string) bool { return !strings.Contains(s, "rename session") })
	if tm.badge() != "work" {
		t.Fatalf("badge = %q", tm.badge())
	}
}

func TestRenameToATakenNameKeepsThePromptOpen(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.prefix("C")
	tm.waitBadge("2")

	tm.prefix("$")
	tm.waitFor("rename session")
	tm.send("\x15") // ctrl+u clears the current name
	tm.send("1\r")
	tm.waitFor("session already exists")
	if !strings.Contains(tm.screen(), "rename session  1") {
		t.Fatalf("the prompt should stay open with the name typed:\n%s", tm.screen())
	}

	// Typing clears the error, and a free name goes through.
	tm.send("x")
	tm.waitUntil("error to clear", func(s string) bool { return !strings.Contains(s, "session already exists") })
	tm.send("\r")
	tm.waitBadge("1x")
	tm.waitUntil("prompt to close", func(s string) bool { return !strings.Contains(s, "rename session") })
}

func TestKillingCurrentSessionMovesToAnother(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.prefix("C")
	tm.waitBadge("2")

	tm.prefix("q")
	tm.waitBadge("1")
	tm.prefix("q")
	tm.waitExit()
}

// A click in a desktop widget goes to an agent in a session no terminal
// shows: the terminal in use should show it, rather than need a second one.
func TestFocusWindowCanSwitchTheTerminalToItsSession(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.mustFloe("new", "-d", "-s", "work")
	tm.mustFloe("new-window", "-t", "work", "--no-focus", "--name", "agent")

	// Without --switch, no one's screen changes session.
	tm.mustFloe("focus-window", "-t", "work:1")
	if out := tm.mustFloe("ls", "--json"); !strings.Contains(strings.Join(strings.Fields(out), ""), `"name":"work","windows":2,"clients":0`) {
		t.Fatalf("no terminal should show work yet: %s", out)
	}

	tm.mustFloe("focus-window", "--switch", "-t", "work:agent")
	tm.waitBadge("work")
	tm.waitFor(" 2 agent")
	if out := tm.mustFloe("ls", "--json"); !strings.Contains(strings.Join(strings.Fields(out), ""), `"name":"work","windows":2,"clients":1`) {
		t.Fatalf("the terminal should show work: %s", out)
	}

	// And back again.
	tm.mustFloe("focus-window", "--switch", "-t", "1:1")
	tm.waitBadge("1")
}

// A widget raises the terminal that shows the window, so floe has to say
// which that is, out of several.
func TestFocusWindowSaysWhichClientShowsTheWindow(t *testing.T) {
	t.Parallel()
	o := options{w: 100, h: 30, config: t.TempDir(), state: t.TempDir(), runtime: runtimeDir(t)}
	first := launchWith(t, o)
	first.waitFor(" 1 sh ")
	o.args = []string{"new", "-s", "other"}
	second := launchWith(t, o)
	second.waitBadge("other")
	first.mustFloe("new", "-d", "-s", "random")

	focus := func(target string, flags ...string) string {
		t.Helper()
		return strings.TrimSpace(first.mustFloe(append([]string{"focus-window", "--json", "-t", target}, flags...)...))
	}
	shownBy := func(tm *term) string { return fmt.Sprintf(`{"client_pid":%d}`, tm.cmd.Process.Pid) }

	if got := focus("random:1"); got != `{"client_pid":null}` {
		t.Fatalf("no terminal shows random, but got %s", got)
	}
	// A session on screen is pointed at where it is, and moves no one.
	if got := focus("1:1", "--switch"); got != shownBy(first) {
		t.Fatalf("got %s, want the first terminal, %s", got, shownBy(first))
	}
	if got := focus("other:1", "--switch"); got != shownBy(second) {
		t.Fatalf("got %s, want the second terminal, %s", got, shownBy(second))
	}
	if first.badge() != "1" || second.badge() != "other" {
		t.Fatalf("the terminals moved to %q and %q", first.badge(), second.badge())
	}

	// The terminal used last goes to a session that none shows.
	first.typeLine("echo used-last")
	first.waitFor("used-last")
	if got := focus("random:1", "--switch"); got != shownBy(first) {
		t.Fatalf("got %s, want the terminal used last, %s", got, shownBy(first))
	}
	first.waitBadge("random")
	if second.badge() != "other" {
		t.Fatalf("the second terminal moved to %q", second.badge())
	}
}
