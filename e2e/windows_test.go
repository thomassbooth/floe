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
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if c := tm.emu.CellAt(x, y); c != nil {
		return c.Content
	}
	return ""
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
	if l := tm.lines()[5]; column(l, "╭┄ sh ") != 20 {
		t.Fatalf("window 2 should start at column 20: %q", l)
	}
	t.Logf("after move:\n%s", tm.screen())
}

func TestDragWindowStaysOnScreen(t *testing.T) {
	t.Parallel()
	tm := twoWindows(t)
	tm.arrange()
	// Window 2 is 50x29, so it cannot move at all down or right. Neither drag ends
	// at an edge of the screen, which would snap it.
	tm.drag(60, 0, 95, 20)
	// So its title is still where it was, to be dragged too far to the left.
	tm.drag(60, 0, 5, 10)
	tm.waitUntil("window 2 at the left edge", func(string) bool {
		top := tm.lines()[0]
		// Its × is 3 cells left of its corner, now at 49.
		return strings.HasPrefix(top, "╭┄ sh ") && column(top, "×") == 46
	})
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

func TestCloseButton(t *testing.T) {
	t.Parallel()
	tm := twoWindows(t)
	// " □ × ─╮": the × of window 2 is 3 cells left of its corner at 99.
	tm.press(96, 0)
	tm.release(96, 0)
	tm.waitUntil("window 2 to close", func(s string) bool { return !strings.Contains(s, " 2 sh ") })
	// Window 1 takes the space back.
	tm.waitCell(99, 0, "╮")
}

func TestMaximizeButton(t *testing.T) {
	t.Parallel()
	tm := twoWindows(t)
	tm.press(94, 0) // the □ of window 2
	tm.release(94, 0)
	tm.waitUntil("window 2 to fill the screen", func(string) bool {
		return !strings.Contains(tm.lines()[0], "┬─ sh ")
	})
	tm.press(94, 0)
	tm.release(94, 0)
	tm.waitCell(50, 0, "┬")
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

func TestNewWindowOpensCenteredAtHalfTheWindowArea(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)

	// Windows have the 100x29 above the status bar. Half of that is 50x14,
	// centered: columns 25-74, rows 7-20.
	tm.prefix("c")
	tm.waitFor(" 2 sh ")
	tm.waitCell(25, 7, "╭")
	tm.waitCell(74, 20, "╯")
	t.Logf("new window:\n%s", tm.screen())
	if l := tm.lines()[0]; !strings.HasPrefix(l, "╭─ sh ") || !strings.HasSuffix(l, "╮") {
		t.Fatalf("window 1 should still fill the screen: %q", l)
	}

	tm.waitPrompts(2)
	tm.typeLine("stty size")
	tm.waitFor("12 48")

	// Another one steps aside rather than covering it exactly.
	tm.prefix("c")
	tm.waitFor(" 3 sh ")
	tm.waitCell(27, 8, "╭")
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

	// Clicking the gap after the tabs changes nothing. The tabs are clicked from
	// the right, as one whose window prints can get a dot, which moves those
	// after it.
	tm.click(60, 29)
	tm.click(column(tm.lines()[29], "2 sh"), 29)
	tm.typeLine("echo second-tab-$((1+1))")
	tm.waitFor("second-tab-2")
	for i, l := range tm.lines() {
		if c := column(l, "second-tab-2"); c >= 0 && (c < 50 || i > 14) {
			t.Fatalf("typing should land in window 2 (top right): row %d %q", i, l)
		}
	}

	bar := tm.lines()[29]
	tab := column(bar, "1 sh")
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
	tm.middleClick(column(tm.lines()[29], "1 sh"), 29)
	tm.waitUntil("window 1 to close", func(s string) bool { return !strings.Contains(s, " 1 sh ") })
	// Window 2 takes the space back.
	tm.waitUntil("window 2 to fill the screen", func(string) bool {
		return strings.HasPrefix(tm.lines()[0], "╭─ sh ")
	})
	if bar := tm.lines()[29]; strings.Contains(bar, "1 sh") || !strings.Contains(bar, "2 sh") {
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
