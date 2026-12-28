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
	tm.mustFloe("rename-window", "-t", "1:1", "a-rather-long-name")
	tm.prefix("|")
	tm.waitPrompts(2)
	tm.mustFloe("minimize", "-t", "1:1")
	tm.waitStatus(" 1 a-rather-long-name  2 ")

	bar := tm.copyWord()
	if !strings.Contains(bar, " 1 a-rather-long-name  2 ") {
		t.Fatalf("a message there is room for should move nothing: %q", bar)
	}
	tm.middleClick(column(bar, "✓"), 19)
	tm.waitMessageGone()
	tm.prefix("c") // done after the click, so that has had its effect
	tm.waitStatus(" 1 a-rather-long-name  2  3 ")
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
