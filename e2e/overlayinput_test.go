package e2e

import (
	"strings"
	"testing"
)

func (tm *term) paste(s string) {
	tm.t.Helper()
	tm.send("\x1b[200~" + s + "\x1b[201~")
}

func TestPastingIntoThePromptEditsTheName(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix(",")
	tm.waitFor("rename window")

	// A line copied whole brings its line break along, which must neither
	// save the name nor reach the shell.
	tm.send("my ")
	tm.paste("api\r\nserver\r")
	tm.waitFor(" my api server ")
	tm.send("s\r")
	tm.waitFor(" 1 my api servers ")
	if s := tm.screen(); strings.Contains(s, "not found") || strings.Count(s, "$ ") != 1 {
		t.Fatalf("the paste reached the shell:\n%s", s)
	}

	tm.paste("echo back-in-the-shell")
	tm.waitFor("$ echo back-in-the-shell")
}

func TestAnOpenListKeepsPastesAndTheWheelFromTheWindow(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]struct{ key, title string }{
		"sessions": {"s", "Sessions"},
		"themes":   {"t", "Themes"},
		"agents":   {"w", "No coding agents"},
	} {
		t.Run(name, func(t *testing.T) {
			tm := launch(t, 100, 30)
			tm.waitFor(" 1 sh ")
			tm.waitPrompts(1)
			tm.typeLine("seq 1 100")
			tm.waitFor("│100 ")
			tm.prefix(open.key)
			tm.waitFor(open.title)
			tm.paste("leaked")
			for range 3 {
				tm.wheel(5, 5, true)
			}
			tm.send("\x1b")
			tm.waitUntil("the list to close", func(s string) bool { return !strings.Contains(s, open.title) })
			if s := tm.screen(); strings.Contains(s, "↑") {
				t.Fatalf("the wheel scrolled the window behind:\n%s", s)
			}
			// Typed after the paste, so it shows once that was dealt with.
			tm.send("typed")
			tm.waitFor("$ typed")
		})
	}
}

func TestPastingReturnsToTheBottomOfTheHistory(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("seq 1 100")
	tm.waitFor("│100 ")
	tm.wheel(20, 10, true)
	tm.waitFor("↑ 3")
	tm.paste("pasted")
	tm.waitFor("$ pasted")
}
