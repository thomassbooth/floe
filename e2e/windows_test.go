package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// ctrlBit is what holding ctrl adds to a button code in SGR mouse reports.
const ctrlBit = 16

func (tm *term) press(x, y int) {
	tm.t.Helper()
	tm.pressWith(0, x, y)
}

func (tm *term) pressWith(mod, x, y int) {
	tm.t.Helper()
	tm.send(fmt.Sprintf("\x1b[<%d;%d;%dM", mod, x+1, y+1))
}

func (tm *term) moveTo(x, y int) {
	tm.t.Helper()
	tm.moveToWith(0, x, y)
}

func (tm *term) moveToWith(mod, x, y int) {
	tm.t.Helper()
	tm.send(fmt.Sprintf("\x1b[<%d;%d;%dM", 32+mod, x+1, y+1))
}

func (tm *term) release(x, y int) {
	tm.t.Helper()
	tm.releaseWith(0, x, y)
}

func (tm *term) releaseWith(mod, x, y int) {
	tm.t.Helper()
	tm.send(fmt.Sprintf("\x1b[<%d;%d;%dm", mod, x+1, y+1))
}

func (tm *term) drag(fromX, fromY, toX, toY int) {
	tm.t.Helper()
	tm.dragWith(0, fromX, fromY, toX, toY)
}

func (tm *term) ctrlDrag(fromX, fromY, toX, toY int) {
	tm.t.Helper()
	tm.dragWith(ctrlBit, fromX, fromY, toX, toY)
}

func (tm *term) dragWith(mod, fromX, fromY, toX, toY int) {
	tm.t.Helper()
	tm.pressWith(mod, fromX, fromY)
	for i := 1; i <= 3; i++ {
		tm.moveToWith(mod, fromX+(toX-fromX)*i/3, fromY+(toY-fromY)*i/3)
	}
	tm.releaseWith(mod, toX, toY)
}

func (tm *term) cell(x, y int) string {
	return tm.Cell(x, y).Content
}

func (tm *term) waitCell(x, y int, want string) {
	tm.t.Helper()
	tm.waitUntil(fmt.Sprintf("%q at (%d,%d)", want, x, y), func(string) bool { return tm.cell(x, y) == want })
}

func (tm *term) arrange() {
	tm.t.Helper()
	tm.prefix("A")
	tm.waitFor("ARRANGE")
}

func (tm *term) leaveArrange() {
	tm.t.Helper()
	tm.send("\x1b")
	tm.waitUntil("arrange mode to end", func(s string) bool { return !strings.Contains(s, "ARRANGE") })
}

// twoWindows starts floe at 100x30 with window 1 on the left half and
// window 2 on the right half, focused.
func twoWindows(t *testing.T) *term {
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	tm.waitCell(50, 0, "┬")
	return tm
}

func TestASplitWithNoRoomLeavesTheOldWindowInSight(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	for _, title := range []string{" 2 sh ", " 3 sh ", " 4 sh ", " 5 sh "} {
		tm.prefix("|")
		tm.waitFor(title)
	}
	if s := tm.screen(); !strings.Contains(s, " 4 sh ") {
		t.Errorf("window 5 is all over window 4, which it should be offset from:\n%s", s)
	}
}

func TestClosingASplitUnderAFloatingWindowUndoesIt(t *testing.T) {
	t.Parallel()
	tm := twoWindows(t)
	tm.prefix("c")
	tm.waitFor(" 3 sh ")
	tm.click(90, 3)
	tm.waitUntil("window 2 to have focus", func(string) bool { return tm.hasFocus(2) })
	tm.prefix("|")
	tm.waitFor(" 4 sh ")
	tm.waitCell(75, 0, "┬")
	tm.prefix("x")
	tm.waitUntil("window 2 to have its half back", func(s string) bool {
		return !strings.Contains(s, " 4 sh ") && tm.cell(99, 28) == "╯" && tm.cell(75, 28) == "─"
	})
}

func TestShrinkingTheTerminalAndBackLeavesWindowsWhereTheyWere(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.prefix("c")
	tm.waitCell(25, 7, "╭")
	tm.ctrlDrag(40, 7, 46, 10) // off the round numbers that scale without loss
	tm.waitCell(31, 10, "╭")
	tm.waitCell(80, 23, "╯")

	for _, size := range [][2]int{{47, 13}, {93, 28}, {61, 17}} {
		tm.resize(size[0], size[1])
		tm.waitCell(size[0]-1, 0, "╮") // window 1 fills the screen
		tm.waitCell(size[0]-1, size[1]-2, "╯")
	}
	tm.resize(100, 30)
	tm.waitCell(99, 28, "╯")
	tm.waitCell(31, 10, "╭")
	tm.waitCell(80, 23, "╯")
}

func TestDragTitleMovesWindow(t *testing.T) {
	t.Parallel()
	tm := twoWindows(t)
	tm.arrange()
	// Window 2 is full height, so shorten it first to give it room to move
	// down: drag its bottom edge from row 28 up to row 18.
	tm.drag(75, 28, 75, 18)
	tm.waitCell(50, 18, "├") // on the border it shares with window 1

	// Grab window 2's title 10 cells in and drop it at (30, 5).
	tm.press(60, 0)
	tm.moveTo(45, 3)
	tm.waitCell(35, 3, "┏") // heavy border while dragging
	tm.moveTo(30, 5)
	tm.release(30, 5)

	tm.waitCell(20, 5, "╭")
	if l := tm.lines()[5]; column(l, "╭┄ 2 sh ") != 20 {
		t.Fatalf("window 2 should start at column 20: %q", l)
	}
	t.Logf("after move:\n%s", tm.screen())
}

func TestDragCornerResizesWindow(t *testing.T) {
	t.Parallel()
	tm := twoWindows(t)
	tm.arrange()
	// Move window 2 left by 20; at full height it stays on row 0.
	tm.drag(60, 0, 40, 2)
	tm.waitCell(30, 0, "┬") // on the top border of window 1
	// Drag its bottom-right corner (79, 28) in by 10 and up by 10.
	tm.drag(79, 28, 69, 18)
	tm.waitCell(69, 18, "╯")

	tm.leaveArrange()
	tm.typeLine("stty size")
	tm.waitFor("17 38") // 40x19 frame -> 38x17 terminal
}

func TestClickBringsWindowToFront(t *testing.T) {
	t.Parallel()
	tm := twoWindows(t)
	tm.arrange()
	// Drag window 2 so it overlaps window 1, then click the part of window
	// 1 still showing.
	tm.drag(60, 0, 40, 0) // window 2 now starts at column 30
	tm.waitCell(30, 0, "┬")

	tm.press(5, 5)
	tm.release(5, 5)
	// Window 1 is on top: its right border at column 50 is drawn over
	// window 2, and branches off the top border that the two share.
	tm.waitCell(50, 5, "┆")
	if got := tm.cell(50, 0); got != "┬" {
		t.Fatalf("window 1's corner should be on top, got %q", got)
	}
}

func TestClickingStatusBarTabFocusesWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	tm.prefix("-")
	tm.waitFor(" 3 sh ")
	tm.waitPrompts(3)
	// Window 1 is the left half; window 3, bottom right, has focus.

	// Clicking the gap after the numbers changes nothing.
	tm.click(60, 29)
	tm.click(tm.numberAt(2), 29)
	tm.typeLine("echo second-tab-$((1+1))")
	tm.waitFor("second-tab-2")
	for i, l := range tm.lines() {
		if c := column(l, "second-tab-2"); c >= 0 && (c < 50 || i > 14) {
			t.Fatalf("typing should land in window 2 (top right): row %d %q", i, l)
		}
	}

	bar := tm.lines()[29]
	tab := tm.numberAt(1)
	if tab < 0 {
		t.Fatalf("no tab for window 1 in %q", bar)
	}
	tm.click(tab, 29)
	tm.typeLine("echo via-tab-$((1+1))")
	tm.waitFor("via-tab-2")
	for _, l := range tm.lines() {
		if i := column(l, "via-tab-2"); i > 50 {
			t.Fatalf("typing went to the wrong window: %q", l)
		}
	}
}

func (tm *term) middleClick(x, y int) {
	tm.t.Helper()
	tm.send(fmt.Sprintf("\x1b[<1;%d;%dM\x1b[<1;%d;%dm", x+1, y+1, x+1, y+1))
}

func TestMiddleClickingTabClosesWindow(t *testing.T) {
	t.Parallel()
	tm := twoWindows(t)
	tm.middleClick(tm.numberAt(1), 29)
	tm.waitUntil("window 1 to close", func(s string) bool { return !strings.Contains(s, " 1 sh ") })
	// Window 2 takes the space back.
	tm.waitUntil("window 2 to fill the screen", func(string) bool {
		return strings.HasPrefix(tm.lines()[0], "╭─ 2 sh ")
	})
	if bar := tm.lines()[29]; tm.numberAt(1) >= 0 || tm.numberAt(2) < 0 {
		t.Fatalf("status bar = %q", bar)
	}
}

func TestClickingSessionBadgeOpensSwitcher(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.prefix("C")
	tm.waitBadge("2")

	tm.click(1, 29)
	tm.waitFor("enter switch")
	tm.send("k\r")
	tm.waitBadge("1")
	tm.waitUntil("switcher to close", func(s string) bool { return !strings.Contains(s, "enter switch") })
}

// A drag sends mouse steps faster than a large screen can be drawn for
// each, so the window must not replay them after the mouse stops.
func TestResizeKeepsUpWithTheMouseOnALargeScreen(t *testing.T) {
	tm := launch(t, 380, 100)
	tm.waitFor(" 1 sh ")
	tm.prefix("c") // window 2 is 190x49 at (95, 25)
	tm.waitCell(284, 73, "╯")
	tm.waitPrompts(2)
	tm.typeLine("seq 1 3000")
	tm.waitFor("3000")

	tm.pressWith(ctrlBit, 284, 73)
	for x := 283; x >= 160; x-- {
		tm.moveToWith(ctrlBit, x, 73)
	}
	tm.releaseWith(ctrlBit, 160, 73)
	stopped := time.Now()
	tm.waitCell(160, 73, "╯")
	if lag := time.Since(stopped); lag > 300*time.Millisecond {
		t.Fatalf("the window caught up with the mouse %v after it stopped", lag.Round(time.Millisecond))
	}
}

// One goroutine runs every session, so input for a program that stops
// reading must back up for its window alone, not freeze every window.
func TestAWindowThatStopsReadingDoesNotFreezeTheOthers(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("stty raw -echo; echo stopped-$((1+1)); sleep 1000")
	tm.waitFor("stopped-2")
	// Far more than a terminal holds for a program that is not reading.
	tm.send("\x1b[200~" + strings.Repeat("x", 64<<10) + "\x1b[201~")

	tm.prefix("c")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	tm.typeLine("echo still-$((40+2))")
	tm.waitFor("still-42")
}
