package e2e

import (
	"strings"
	"testing"
)

// copyWord has the bar show that it copied a word, and returns the bar.
func (tm *term) copyWord() string {
	tm.t.Helper()
	tm.typeLine("clear; echo wo''rd")
	tm.waitFor("word")
	x, y := tm.find("word")
	tm.click(x, y)
	tm.click(x, y)
	tm.waitFor("✓ copied 4 characters")
	return tm.statusLine()
}

func (tm *term) waitMessageGone() {
	tm.t.Helper()
	tm.waitUntil("the message to go", func(string) bool { return !strings.Contains(tm.statusLine(), "copied") })
}

func TestMiddleClickingAMessageClosesNoWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 60, 20)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	rename := func(name string) {
		t.Helper()
		tm.prefix(",")
		tm.waitFor("rename window")
		tm.typeLine(name)
		tm.waitStatus(name) // the tab, or the prompt still open
		tm.waitUntil("the prompt to close", func(string) bool { return !strings.Contains(tm.statusLine(), "rename window") })
	}
	rename("a-rather-long-name")
	tm.prefix("|")
	tm.waitPrompts(2)
	rename("another-long-name")
	x := column(tm.statusLine(), "another-long-name") + 14 // near the end of the tab

	bar := tm.copyWord()
	if on := column(bar, "✓"); on > x || !strings.Contains(bar, "2 a") {
		t.Fatalf("the message should cover the end of the second tab, column %d: %q", x, bar)
	}
	tm.middleClick(x, 19)
	tm.waitMessageGone()
	tm.prefix("c") // done after the click, so that has had its effect
	tm.waitFor("─ sh ")
	if !strings.Contains(tm.statusLine(), "2 another") {
		t.Fatalf("a middle click on the message closed the window whose tab it covers:\n%s", tm.screen())
	}
}

func TestClickingAMessageDoesNotPressTheButtonUnderIt(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	x := column(tm.statusLine(), "arrange") + 4
	if bar := tm.copyWord(); column(bar, "✓") > x {
		t.Fatalf("the message should cover the arrange button, column %d: %q", x, bar)
	}
	tm.click(x, 23)
	tm.waitMessageGone()
	if bar := tm.statusLine(); strings.Contains(bar, "ARRANGE") {
		t.Fatalf("clicking the message arranged the windows: %q", bar)
	}
}
