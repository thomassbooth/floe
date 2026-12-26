package terminal

import (
	"bytes"
	"context"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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
	p.readLines(from.Line, to.Line, func(line, width int, at func(x int) *uv.Cell) bool {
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
		return true
	})
	return b.String()
}

func cellWidth(c *uv.Cell) int {
	if c == nil {
		return 1
	}
	return c.Width
}

// search returns where query is on the lines that are kept, or of a full-screen
// program on its screen, until ctx ends. Case is ignored unless query has a
// capital.
func (p *pane) search(ctx context.Context, query string) (matches []domain.Match, more bool) {
	fold := !strings.ContainsFunc(query, unicode.IsUpper)
	if fold {
		query = strings.Map(unicode.ToLower, query)
	}
	if query == "" {
		return nil, false
	}
	oldest := 0
	if state := p.state(); state.AltScreen {
		oldest = state.LiveTop()
	}
	var row searchRow
	// Newest first, as those are the ones to keep of too many.
	p.readLines(math.MaxInt, oldest, func(line, width int, at func(x int) *uv.Cell) bool {
		row.fill(width, at, fold)
		found := row.find(line, query)
		slices.Reverse(found)
		matches = append(matches, found...)
		more = len(matches) > domain.MaxMatches
		return !more && ctx.Err() == nil
	})
	if more {
		matches = matches[:domain.MaxMatches]
	}
	slices.Reverse(matches)
	return matches, more
}

// searchRow is the text of a row, and for each byte of it the first and last
// cell of the character it is from.
type searchRow struct {
	text  []byte
	cells [][2]int
	found []domain.Match
}

func (r *searchRow) fill(width int, at func(x int) *uv.Cell, fold bool) {
	r.text, r.cells = r.text[:0], r.cells[:0]
	end := 0
	for x := range width {
		c := at(x)
		switch {
		case c != nil && c.Width == 0:
			continue
		case c == nil || c.Content == "" || c.Content == " ":
			r.text = append(r.text, ' ')
		case fold:
			for _, char := range c.Content {
				r.text = utf8.AppendRune(r.text, unicode.ToLower(char))
			}
			end = len(r.text)
		default:
			r.text = append(r.text, c.Content...)
			end = len(r.text)
		}
		for len(r.cells) < len(r.text) {
			r.cells = append(r.cells, [2]int{x, x + cellWidth(c) - 1})
		}
	}
	r.text = r.text[:end]
}

// find returns matches that are only good until the next find.
func (r *searchRow) find(line int, query string) []domain.Match {
	r.found = r.found[:0]
	for from := 0; ; {
		i := bytes.Index(r.text[from:], []byte(query))
		if i < 0 {
			return r.found
		}
		first, last := from+i, from+i+len(query)-1
		r.found = append(r.found, domain.Match{Line: line, From: r.cells[first][0], To: r.cells[last][1]})
		from = last + 1
	}
}

// readLines calls read for each line from one to another that is kept, or
// backwards if the first is the later one, until it returns false. read gets
// the line's cells up to the width of the screen, of which those past the end
// of a line can be nil. It is called with p.mu held, which readLines lets go of
// every maxHold, so lines can go meanwhile.
func (p *pane) readLines(from, to int, read func(line, width int, at func(x int) *uv.Cell) bool) {
	step := 1
	if to < from {
		step = -1
	}
	for left := true; left; {
		from, left = p.readSomeLines(from, to, step, read)
	}
}

// readSomeLines returns the line to go on from, and whether there is one.
func (p *pane) readSomeLines(from, to, step int, read func(line, width int, at func(x int) *uv.Cell) bool) (next int, left bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state, width := p.stateNow(), p.emu.Width()
	oldest, newest := state.Dropped, state.LiveTop()+p.emu.Height()-1
	if step > 0 {
		from, to = max(from, oldest), min(to, newest)
	} else {
		from, to = min(from, newest), max(to, oldest)
	}
	start := time.Now()
	for line := from; (to-line)*step >= 0; line += step {
		if time.Since(start) >= maxHold {
			return line, true
		}
		row := line - state.Dropped
		at := func(x int) *uv.Cell { return p.emu.ScrollbackCellAt(x, row) }
		if row >= state.Scrollback {
			at = func(x int) *uv.Cell { return p.emu.CellAt(x, row-state.Scrollback) }
		}
		if !read(line, width, at) {
			break
		}
	}
	return 0, false
}
