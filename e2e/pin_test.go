package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

func (tm *term) cursorHidden() bool {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.emu.CursorHidden()
}

// numberAt is the column of a window's number in the status bar, or -1.
func (tm *term) numberAt(window int) int {
	bar := tm.statusLine()
	name := len(bar) - len(strings.TrimLeft(bar, " "))
	end := strings.Index(bar[name:], "  ") // of the session's name, which can be a number too
	if end < 0 {
		return -1
	}
	start := name + end
	at := regexp.MustCompile(fmt.Sprintf(` %d( |$)`, window)).FindStringIndex(bar[start:])
	if at == nil {
		return -1
	}
	return len([]rune(bar[:start+at[0]+1]))
}

// hasFocus relies on the status bar drawing the number of the focused window in the
// accent color.
func (tm *term) hasFocus(window int) bool {
	x := tm.numberAt(window)
	return x >= 0 && tm.attrsAt(x, 29)&uv.AttrBold != 0 && sameColor(tm.fg(x, 29), violetAccent)
}

// pinnedOverOne pins a small focused window over a full-screen window 1
// and returns where its title is.
func pinnedOverOne(t *testing.T) (tm *term, x, y int) {
	t.Helper()
	tm = launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("c")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	tm.prefix("p")
	x, y = tm.waitPinned()
	return tm, x, y
}

// pinnedAt is where the corner of the pinned window is, or -1 while the screen does not
// have all of its title. It looks at the screen once, as that can change in between.
func (tm *term) pinnedAt() (x, y int) {
	for y, line := range tm.lines() {
		if before, _, ok := strings.Cut(line, " pinned "); ok {
			if corner := strings.LastIndex(before, "╭"); corner >= 0 {
				return len([]rune(before[:corner])), y
			}
		}
	}
	return -1, -1
}

// waitPinned waits for a pinned window and returns where it is.
func (tm *term) waitPinned() (x, y int) {
	tm.t.Helper()
	tm.waitUntil("a pinned window", func(string) bool {
		x, y = tm.pinnedAt()
		return x >= 0
	})
	return x, y
}

func TestPinnedWindowStaysOnTopOfTheFocusedOne(t *testing.T) {
	t.Parallel()
	tm, x, y := pinnedOverOne(t)

	// Focusing window 1 would normally bring it over window 2.
	tm.click(tm.numberAt(1), 29)
	tm.typeLine("echo typed-$((1+1))")
	tm.waitFor("typed-2")
	if lx, _ := tm.find("typed-2"); lx >= x {
		t.Fatalf("typing should go to window 1:\n%s", tm.screen())
	}
	if got, gy := tm.pinnedAt(); got != x || gy != y {
		t.Fatalf("window 2 should stay where it was, on top:\n%s", tm.screen())
	}

	// Clicking the pinned window gets to it, even though it has lost focus.
	tm.click(x+5, y+3)
	tm.typeLine("echo pinned-$((1+1))")
	tm.waitFor("pinned-2")
	if lx, _ := tm.find("pinned-2"); lx <= x {
		t.Fatalf("typing should go to window 2:\n%s", tm.screen())
	}
}

func TestPinnedWindowFloatsOverAMaximizedOne(t *testing.T) {
	t.Parallel()
	tm := twoWindows(t)
	tm.prefix("c")
	tm.waitFor(" 3 sh ")
	tm.waitPrompts(3)
	tm.prefix("p")
	tm.waitFor(" pinned ")
	tm.click(tm.numberAt(2), 29)
	tm.waitUntil("window 2 to get focus", func(string) bool { return tm.hasFocus(2) })

	tm.prefix("z")
	tm.waitFor(" 2 sh ")
	tm.waitCell(0, 0, "╭")
	if !strings.Contains(tm.screen(), " pinned ") {
		t.Fatalf("the pinned window should stay in view:\n%s", tm.screen())
	}
}

func TestMaximizedPinnedWindowLetsOthersBeSeen(t *testing.T) {
	t.Parallel()
	tm, _, _ := pinnedOverOne(t)
	tm.prefix("z")
	tm.waitCell(0, 0, "╭")
	tm.waitFor(" pinned ")

	// Otherwise it would hide window 1 for as long as it stays maximized.
	tm.click(tm.numberAt(1), 29)
	tm.waitFor(" 1 sh ")
}

func TestUnpinningPutsAWindowBackInTheStack(t *testing.T) {
	t.Parallel()
	tm, _, _ := pinnedOverOne(t)

	tm.prefix("p")
	tm.waitFor(" 2 sh ")
	tm.waitUntil("the title to lose its mark", func(s string) bool { return !strings.Contains(s, " pinned ") })
	tm.click(tm.numberAt(1), 29)
	tm.waitUntil("window 1 to cover window 2", func(s string) bool { return strings.Count(s, "╭─ ") == 1 })
}

func TestTheTabOfAPinnedWindowGoesToIt(t *testing.T) {
	t.Parallel()
	tm, _, _ := pinnedOverOne(t)
	tm.click(tm.numberAt(1), 29)
	tm.waitUntil("window 1 to get focus", func(string) bool { return tm.hasFocus(1) })
	tm.click(tm.numberAt(2), 29)
	tm.waitUntil("window 2 to get focus", func(string) bool { return tm.hasFocus(2) })
	tm.typeLine("echo in-two-$((1+1))")
	tm.waitFor("in-two-2")
}

func TestCursorHidesBehindAPinnedWindow(t *testing.T) {
	t.Parallel()
	tm, _, y := pinnedOverOne(t)
	tm.click(tm.numberAt(1), 29)

	tm.waitUntil("window 1 to get focus", func(string) bool { return tm.hasFocus(1) })
	if tm.cursorHidden() {
		t.Fatalf("window 1's cursor should show while it is clear of window 2:\n%s", tm.screen())
	}

	// Print until window 1's prompt, and so its cursor, is under window 2.
	tm.typeLine(fmt.Sprintf("clear; i=0; while [ $i -lt %d ]; do echo; i=$((i+1)); done; printf '%%50s' ''", y+3))
	tm.waitUntil("the cursor to hide under window 2", func(string) bool { return tm.cursorHidden() })

	// It comes back once window 1 is drawn over window 2.
	tm.click(tm.numberAt(2), 29)
	tm.waitUntil("window 2 to get focus", func(string) bool { return tm.hasFocus(2) })
	tm.prefix("p")
	tm.waitFor(" 2 sh ")
	tm.click(tm.numberAt(1), 29)
	tm.waitUntil("the cursor to come back", func(string) bool { return !tm.cursorHidden() })
}

func TestTidyLeavesAPinnedWindowWhereItIs(t *testing.T) {
	t.Parallel()
	tm := twoWindows(t)
	tm.prefix("c")
	tm.waitFor(" 3 sh ")
	tm.waitPrompts(3)
	tm.prefix("p")
	tm.waitFor(" pinned ")
	x, y := tm.waitPinned()

	tm.prefix("=")
	tm.typeLine("echo tidied-$((1+1))")
	tm.waitFor("tidied-2")
	if got, gy := tm.pinnedAt(); got != x || gy != y {
		t.Fatalf("the pinned window should not move:\n%s", tm.screen())
	}
	// The other two keep sharing the whole screen, underneath it.
	tm.waitCell(50, 0, "┬")
	tm.waitCell(99, 0, "╮")
}

func TestPinnedWindowMovesInArrangeMode(t *testing.T) {
	t.Parallel()
	tm, x, y := pinnedOverOne(t)

	tm.prefix("A")
	tm.waitFor("ARRANGE")
	tm.send("l")
	tm.send("j")
	tm.waitUntil("window 2 to move", func(string) bool {
		gx, gy := tm.pinnedAt()
		return gx == x+2 && gy == y+1
	})

	// Arrange mode reaches it from another window with tab, and can pin
	// and unpin from there.
	tm.send("\t")
	tm.waitUntil("window 1 to get focus", func(string) bool { return tm.hasFocus(1) })
	tm.send("\t")
	tm.waitUntil("window 2 to get focus", func(string) bool { return tm.hasFocus(2) })
	tm.send("p")
	tm.waitUntil("window 2 to be unpinned", func(s string) bool { return !strings.Contains(s, " pinned ") })
}

func TestPinIsRememberedAfterARestart(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	tm := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	tm.waitPrompts(1)
	tm.prefix("c")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	tm.prefix("p")
	tm.waitFor(" pinned ")
	tm.click(tm.numberAt(1), 29)
	tm.waitUntil("window 1 to get focus", func(string) bool { return tm.hasFocus(1) })

	tm.killServer()
	tm.waitExit()

	again := launchWith(t, options{w: 100, h: 30, state: state, runtime: runtime})
	again.waitFor(" pinned ")
	again.waitUntil("window 1 to keep focus", func(string) bool { return again.hasFocus(1) })
}
