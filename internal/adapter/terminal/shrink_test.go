package terminal

import (
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// The rows that leave a screen made lower are its oldest, and they go to the
// history whole, wide characters included, where scrolling back finds them.
func TestRowsThatLeaveALowerScreenGoToItsHistory(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 40, H: 10}, "", 0, domain.Program{})
	t.Cleanup(func() { h.Kill(1) })
	h.Paste(1, "clear; for i in 1 2 3 4 5 6 7; do echo \"row-$i-宽-end\"; done; echo all-printed\r")
	waitForRow(t, h, "all-printed")

	h.Resize(1, domain.Size{W: 40, H: 4})

	g, _, _ := h.View(1, domain.Live)
	if now := rows(g); !strings.Contains(now, "row-7-宽-end\nall-printed\n") {
		t.Fatalf("the newest rows left the screen:\n%s", now)
	}
	back, _, _ := h.View(1, 0)
	if top := rows(back); !strings.HasPrefix(top, "row-1-宽-end\nrow-2-宽-end\nrow-3-宽-end") {
		t.Fatalf("history after %d rows left = \n%s", history(h), top)
	}
}

func TestALowerScreenThatStillHoldsTheCursorKeepsItsRows(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 40, H: 10}, "", 0, domain.Program{})
	t.Cleanup(func() { h.Kill(1) })
	h.Paste(1, "clear; echo only-row\r")
	waitForRow(t, h, "only-row")
	before := history(h)

	h.Resize(1, domain.Size{W: 40, H: 6})

	g, _, _ := h.View(1, domain.Live)
	if history(h) != before || !strings.HasPrefix(rows(g), "only-row\n") {
		t.Fatalf("history went from %d to %d rows, screen:\n%s", before, history(h), gridText(g))
	}
}

// A full-screen program draws itself again at the new size, and none of what
// it showed is history.
func TestAFullScreenProgramsRowsAreNotMadeHistory(t *testing.T) {
	t.Parallel()
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 40, H: 10}, "", 0, domain.Program{})
	t.Cleanup(func() { h.Kill(1) })
	h.Paste(1, "clear; printf '\\033[?1049h\\033[9;1Hat-the-bottom'; read x\r")
	waitForRow(t, h, "at-the-bottom")
	before := history(h)

	h.Resize(1, domain.Size{W: 40, H: 4})

	if history(h) != before {
		t.Fatalf("history went from %d to %d rows", before, history(h))
	}
}

// What a program prints as it gives the screen back comes right after what was
// there before it, in the same write too.
func TestRowsBehindAFullScreenProgramOutliveItInALowerWindow(t *testing.T) {
	t.Parallel()
	for name, heights := range map[string][]int{"lower": {3}, "lower and back": {3, 6}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := quietPane(domain.Size{W: 20, H: 6})
			p.print("one\r\ntwo\r\n宽\r\nfour\r\nfive\r\n$ vim")
			p.print("\x1b[?1049h\x1b[2J\x1b[Hfull")
			for _, height := range heights {
				p.resize(domain.Size{W: 20, H: height})
			}

			p.print("\x1b[?1049l, done\r\n$")

			const want = "one\ntwo\n宽\nfour\nfive\n$ vim, done\n$"
			if got := everyLine(p); got != want {
				t.Errorf("after the program there is\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// A reset clears the screen behind the program as well.
func TestRowsClearedBehindAFullScreenProgramStayAway(t *testing.T) {
	t.Parallel()
	p := quietPane(domain.Size{W: 20, H: 6})
	p.print("cleared\x1b[?1049h\x1bc")
	p.resize(domain.Size{W: 20, H: 3})
	p.print("\x1b[?1049lnew")
	if got := strings.TrimRight(everyLine(p), "\n"); got != "new" {
		t.Errorf("after the program there is\n%s\nwant only new", got)
	}
}

func history(h *Host) int {
	state, _ := h.State(1)
	return state.Scrollback
}

// rows is the screen with each row ending where its text does.
func rows(g domain.Grid) string {
	var b strings.Builder
	for row := range strings.Lines(gridText(g)) {
		b.WriteString(strings.TrimRight(row, " \n") + "\n")
	}
	return b.String()
}

// waitForRow waits for a row that is want and no more, which the command
// that prints it, as it was typed, is not.
func waitForRow(t *testing.T, h *Host, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		g, _, _ := h.View(1, domain.Live)
		if strings.Contains("\n"+rows(g), "\n"+want+"\n") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no row became %q:\n%s", want, rows(g))
		}
		time.Sleep(10 * time.Millisecond)
	}
}
