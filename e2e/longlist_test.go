package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// waitWholeBox waits for the overlay with title to show row, and checks that
// none of its edges are cut off.
func (tm *term) waitWholeBox(title, row, help string) {
	tm.t.Helper()
	tm.waitFor(title)
	tm.waitFor(row)
	lines := tm.lines()
	at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, title) })
	left := column(lines[at], title) - 2
	end := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, help) })
	if end < 0 || tm.cell(left, at-1) != "╭" || tm.cell(left, end+1) != "╰" {
		tm.t.Fatalf("the list is cut off:\n%s", tm.screen())
	}
}

func TestALongSessionListScrolls(t *testing.T) {
	tm := launch(t, 80, 14)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	for i := 2; i <= 12; i++ {
		tm.prefix("C")
		tm.waitBadge(fmt.Sprint(i))
	}
	tm.prefix("s")
	// It opens on the current session, the last.
	tm.waitWholeBox("Sessions", "● 12 ", "enter switch")
	t.Logf("last:\n%s", tm.screen())
	tm.waitFor("5 more · ")

	tm.send(strings.Repeat("k", 11))
	tm.waitWholeBox("Sessions", "  1   ", "enter switch")
	t.Logf("first:\n%s", tm.screen())
	if s := tm.screen(); strings.Contains(s, "● 12") {
		t.Fatalf("the list should have scrolled:\n%s", s)
	}

	for range 7 {
		tm.wheel(40, 6, false)
	}
	tm.waitWholeBox("Sessions", "  8   ", "enter switch")
	tm.send("\r")
	tm.waitBadge("8")
}

func TestALongThemeListScrolls(t *testing.T) {
	tm := launch(t, 80, 12)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("t")
	tm.waitWholeBox("Themes", "●", "enter keep")
	t.Logf("open:\n%s", tm.screen())
	tm.send(strings.Repeat("j", 40)) // stops at the last
	tm.waitUntil("the list to scroll", func(s string) bool { return !strings.Contains(s, "●") })
	tm.waitWholeBox("Themes", " more · ", "enter keep")
	t.Logf("last:\n%s", tm.screen())
}
