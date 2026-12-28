package e2e

import (
	"strings"
	"testing"
)

// waitPages waits for the start of the status bar, after the name of session 1.
func (tm *term) waitPages(pages string) {
	tm.t.Helper()
	tm.waitUntil("the bar to say "+pages, func(string) bool {
		return strings.HasPrefix(tm.statusLine()+" ", "  1   "+pages+"  ")
	})
}

// threeOnTwoPages has windows 1 and 2 side by side on the page on screen and window 3
// on another, each saying which it is.
func threeOnTwoPages(t *testing.T, o options) *term {
	t.Helper()
	tm := launchWith(t, o)
	tm.waitPrompts(1)
	tm.typeLine("clear; echo in-$((0+1))")
	tm.waitFor("in-1")
	tm.prefix("|")
	tm.waitPrompts(2)
	tm.typeLine("clear; echo in-$((1+1))")
	tm.waitFor("in-2")
	tm.prefix("c")
	tm.waitPrompts(3)
	tm.typeLine("clear; echo in-$((1+2))")
	tm.waitFor("in-3")
	tm.waitPages("1  2  3")

	tm.prefix("!")
	tm.waitPages("1  2  │  3")
	return tm
}

// waitDrawn waits for the windows on screen to be these and no others.
func (tm *term) waitDrawn(drawn ...string) {
	tm.t.Helper()
	tm.waitUntil("only "+strings.Join(drawn, ", "), func(s string) bool {
		for _, w := range []string{"1", "2", "3"} {
			want := strings.Contains(strings.Join(drawn, " "), w)
			if strings.Contains(s, "─ "+w+" sh ") != want || strings.Contains(s, "in-"+w) != want {
				return false
			}
		}
		return true
	})
}

func TestPagesShowOneAtATime(t *testing.T) {
	t.Parallel()
	tm := threeOnTwoPages(t, options{w: 100, h: 30})
	t.Logf("the first page:\n%s", tm.screen())
	tm.waitDrawn("1", "2")
	if !tm.hasFocus(2) {
		t.Errorf("focus should go back to window 2:\n%s", tm.screen())
	}

	// Its window kept its place, with focus there.
	tm.prefix(">")
	tm.waitPages("3  │  1 2")
	tm.waitDrawn("3")
	t.Logf("the second page:\n%s", tm.screen())
	if !tm.hasFocus(3) {
		t.Errorf("window 3 should have focus:\n%s", tm.screen())
	}
	tm.typeLine("echo typed-$((1+2))")
	tm.waitFor("typed-3")

	// Past the last page comes the first, and back.
	tm.prefix(">")
	tm.waitPages("1  2  │  3")
	tm.waitDrawn("1", "2")
	tm.prefix("<")
	tm.waitPages("3  │  1 2")
	tm.waitDrawn("3")

	// Back onto the page of the others: this one goes with its last window.
	tm.prefix("{")
	tm.waitPages("1  2  3")
	tm.waitDrawn("1", "2", "3")
}

func TestPagesGoWithTheirLastWindow(t *testing.T) {
	t.Parallel()
	tm := threeOnTwoPages(t, options{w: 100, h: 30})
	tm.prefix(">")
	tm.waitPages("3  │  1 2")
	tm.prefix("x")
	tm.waitPages("1  2")
	tm.waitDrawn("1", "2")
	if strings.Contains(tm.statusLine(), "│") {
		t.Errorf("one page needs no line: %q", tm.statusLine())
	}
}

func TestPagesAreGoneToFromTheBar(t *testing.T) {
	t.Parallel()
	tm := threeOnTwoPages(t, options{w: 100, h: 30})
	tm.click(tm.numberAt(3), 29)
	tm.waitPages("3  │  1 2")
	tm.click(tm.numberAt(1), 29)
	tm.waitPages("1  2  │  3")
	tm.waitUntil("window 1 to have focus", func(string) bool { return tm.hasFocus(1) })

	// Beside the numbers, the page is what is clicked.
	tm.click(tm.numberAt(3)+1, 29)
	tm.waitPages("3  │  1 2")
	tm.click(tm.numberAt(1)+1, 29)
	tm.waitPages("1  2  │  3")
	tm.waitUntil("window 1 to have focus still", func(string) bool { return tm.hasFocus(1) })

	// A minimized window has its name in the bar, but only on its own page.
	tm.prefix("m")
	tm.waitPages("1 sh  2  │  3")
	tm.prefix(">")
	tm.waitPages("3  │  1 2")
}

func TestPagesAreThereAgainAfterARestart(t *testing.T) {
	t.Parallel()
	o := options{w: 100, h: 30, state: t.TempDir(), runtime: runtimeDir(t)}
	tm := threeOnTwoPages(t, o)
	tm.prefix(">")
	tm.waitPages("3  │  1 2")
	tm.killServer()
	tm.waitExit()

	again := launchWith(t, o)
	again.waitPages("3  │  1 2")
	again.waitFor("─ 3 sh ")
	if s := again.screen(); strings.Contains(s, "─ 1 sh ") || strings.Contains(s, "─ 2 sh ") {
		t.Fatalf("only window 3 is on this page:\n%s", s)
	}
	again.prefix("<")
	again.waitPages("1  2  │  3")
	again.waitFor("─ 1 sh ")
	again.waitFor("─ 2 sh ")
	if s := again.screen(); strings.Contains(s, "─ 3 sh ") {
		t.Fatalf("window 3 is on the other page:\n%s", s)
	}
}
