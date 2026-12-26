package terminal

import (
	"strings"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/thomassbooth/floe/internal/domain"
)

// countLines keeps p.printed. The emulator's history has no such count, and
// its length says nothing once it is full or has been cleared. A sink gets each
// line in place of the history, so this one steps aside to hand it on.
func (p *pane) countLines() {
	history := p.emu.Scrollback()
	var count func(uv.Line)
	count = func(line uv.Line) {
		p.printed++
		history.SetSink(nil)
		history.Push(line)
		history.SetSink(count)
	}
	history.SetSink(count)
}

// text returns the text from one place to another, both included, as it runs
// on the screen, or with lines all of the rows they are on. The rows end where
// their text does. Lines that are no longer kept are left out.
func (p *pane) text(from, to domain.Place, lines bool) string {
	if to.Before(from) {
		from, to = to, from
	}
	var b strings.Builder
	first := true
	p.readLines(from.Line, to.Line, func(line, width int, at func(x int) *uv.Cell) {
		if !first {
			b.WriteByte('\n')
		}
		first = false
		start, end := 0, width-1
		if line == from.Line && !lines {
			start = from.X
		}
		if line == to.Line && !lines {
			end = min(end, to.X)
		}
		blanks := 0
		for x := range width {
			c := at(x)
			switch {
			case c != nil && c.Width == 0, x > end, x+cellWidth(c)-1 < start:
			case c == nil || c.Content == "" || c.Content == " ":
				blanks++
			default:
				for ; blanks > 0; blanks-- {
					b.WriteByte(' ')
				}
				b.WriteString(c.Content)
			}
		}
	})
	return b.String()
}

func cellWidth(c *uv.Cell) int {
	if c == nil {
		return 1
	}
	return c.Width
}

// readLines calls read for each line from one to another that is kept, with
// its cells up to the width of the screen, of which those past the end of a
// line can be nil. It lets go of the pane every maxHold, so lines can go
// meanwhile. read is called with p.mu held.
func (p *pane) readLines(from, to int, read func(line, width int, at func(x int) *uv.Cell)) {
	for from <= to {
		from, to = p.readSomeLines(from, to, read)
	}
}

// readSomeLines returns the lines that are left to read.
func (p *pane) readSomeLines(from, to int, read func(line, width int, at func(x int) *uv.Cell)) (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.stateNow()
	width := p.emu.Width()
	from, to = max(from, state.Dropped), min(to, state.LiveTop()+p.emu.Height()-1)
	for start := time.Now(); from <= to && time.Since(start) < maxHold; from++ {
		row := from - state.Dropped
		at := func(x int) *uv.Cell { return p.emu.ScrollbackCellAt(x, row) }
		if row >= state.Scrollback {
			at = func(x int) *uv.Cell { return p.emu.CellAt(x, row-state.Scrollback) }
		}
		read(from, width, at)
	}
	return from, to
}
