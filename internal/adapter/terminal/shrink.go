package terminal

import (
	"fmt"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// coveredScreen is what a pane showed before the full-screen program that
// covers it. The emulator cuts that screen too when the window is resized, and
// gives no way to reach it until the program ends.
type coveredScreen struct {
	rows *cvt.Scrollback
	// resized is set once the emulator may have cut the screen.
	resized bool
}

// watchCovers keeps p.covered.
func (p *pane) watchCovers() {
	p.emu.RegisterCsiHandler(ansi.Command('?', 0, 'h'), func(params ansi.Params) bool {
		if switchesScreen(params) && !p.emu.IsAltScreen() {
			p.covered = &coveredScreen{rows: p.copyRows()}
		}
		return false
	})
	// A full reset clears both screens but leaves the emulator on the one it
	// was on.
	p.emu.RegisterEscHandler('c', func() bool {
		p.covered = nil
		return false
	})
}

// switchesScreen reports whether setting or resetting these private modes is
// how a full-screen program gets a screen of its own or gives it back.
func switchesScreen(params ansi.Params) bool {
	for _, param := range params {
		switch ansi.DECMode(param.Param(-1)) {
		case ansi.ModeAltScreen, ansi.ModeAltScreenSaveCursor:
			return true
		}
	}
	return false
}

// uncover puts back the rows that the emulator cut off behind a full-screen
// program that has ended, as if the window had got its size without it. It
// writes a sequence, so the program must not have one half sent.
func (p *pane) uncover() {
	covered := p.covered
	p.covered = nil
	if !covered.resized {
		return
	}
	cursor := p.emu.CursorPosition()
	n := p.scrollOff(covered.rows, cursor.Y-p.emu.Height()+1)
	_, _ = fmt.Fprintf(p.emu, "\x1b[%d;%dH", cursor.Y-n+1, cursor.X+1)
}

// keepNewest makes room for a screen of another size by moving the oldest rows
// into the history, as a terminal does, when the cursor would otherwise be
// left below the new bottom. The emulator cuts rows off the bottom, which are
// the newest and hold the prompt. A full-screen program draws itself again,
// so its screen is left as it is.
//
// The rows are moved cell by cell and not by writing a scroll sequence, which
// would land in the middle of one the program has half sent.
func (p *pane) keepNewest(width, height int) {
	if p.emu.IsAltScreen() {
		if p.covered != nil && (width != p.emu.Width() || height != p.emu.Height()) {
			p.covered.resized = true
		}
		return
	}
	if n := p.emu.CursorPosition().Y - height + 1; n > 0 {
		p.scrollOff(p.copyRows(), n)
	}
}

// scrollOff moves the first n of rows into the history, shows the rest from
// the top of the screen on and returns how many it moved.
func (p *pane) scrollOff(rows *cvt.Scrollback, n int) int {
	n = min(max(n, 0), rows.Len())
	for y := range n {
		p.emu.Scrollback().Push(rows.Line(y))
	}
	for y := range p.emu.Height() {
		p.blank(y)
		line := rows.Line(n + y)
		for x := range line {
			if line[x].Width > 0 {
				p.emu.SetCell(x, y, &line[x])
			}
		}
	}
	return n
}

// copyRows returns the rows of the screen, without the blank ends that the
// history leaves out too.
func (p *pane) copyRows() *cvt.Scrollback {
	w, h := p.emu.Width(), p.emu.Height()
	rows := cvt.NewScrollback(h)
	line := make(uv.Line, w)
	for y := range h {
		for x := range line {
			line[x] = uv.Cell{}
			if c := p.emu.CellAt(x, y); c != nil {
				line[x] = *c
			}
		}
		rows.Push(line)
	}
	return rows
}

func (p *pane) blank(y int) {
	for x := range p.emu.Width() {
		p.emu.SetCell(x, y, nil)
	}
}
