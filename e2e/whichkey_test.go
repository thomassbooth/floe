package e2e

import (
	"strings"
	"testing"
)

func TestPrefixShowsCommandList(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")

	tm.send("\x02")
	tm.waitFor("Name and close")
	tm.waitFor("ctrl+b then a key") // the last line, so all of it is drawn
	t.Logf("which-key:\n%s", tm.screen())
	screen := tm.screen()
	for _, want := range []string{"Go to", "split right", "hjkl", "window that way", "HJKL", "resize", "kill session"} {
		if !strings.Contains(screen, want) {
			t.Errorf("command list is missing %q", want)
		}
	}
	// The groups sit side by side on the same rows.
	for _, l := range tm.lines() {
		if strings.Contains(l, "Go to") && !strings.Contains(l, "Name and close") {
			t.Errorf("groups should share a row: %q", l)
		}
	}
	if bar := tm.lines()[29]; !strings.Contains(bar, "ctrl+b then a key") || strings.Contains(bar, "split right") {
		t.Errorf("status bar should only say that a key is next: %q", bar)
	}

	tm.send("\x1b")
	tm.waitUntil("command list to close", func(s string) bool { return !strings.Contains(s, "Name and close") })
}

func TestCommandListClosesAfterACommand(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.send("\x02")
	tm.waitFor("Name and close")
	tm.send("|")
	tm.waitFor(" 2 sh ")
	tm.waitUntil("command list to close", func(s string) bool { return !strings.Contains(s, "Name and close") })
}

func TestCommandListStacksWhenNarrow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 40, 40)
	tm.waitFor(" 1 sh ")
	tm.send("\x02")
	tm.waitFor("Name and close")
	t.Logf("narrow which-key:\n%s", tm.screen())
	for _, l := range tm.lines() {
		if strings.Contains(l, "Go to") && strings.Contains(l, "Name and close") {
			t.Fatalf("groups should stack when narrow: %q", l)
		}
	}
}

func TestCommandListStacksOnlyWhatDoesNotFitSideBySide(t *testing.T) {
	t.Parallel()
	tm := launch(t, 64, 24)
	tm.waitFor(" 1 sh ")
	tm.send("\x02")
	tm.waitFor("esc cancel")
	t.Logf("which-key:\n%s", tm.screen())
	_, first := tm.find("Go to")
	_, last := tm.find("Floe")
	tm.find("all agents")
	tm.find("kill session")
	tm.find("copy ")
	if last <= first {
		t.Errorf("the last group should be under another:\n%s", tm.screen())
	}
	beside := false
	for _, group := range []string{"Open", "Arrange", "Name and close"} {
		_, y := tm.find(group)
		beside = beside || y == first
	}
	if !beside {
		t.Errorf("nothing sits beside the first group:\n%s", tm.screen())
	}
}
