package domain

import "math"

// Attr is a set of text attributes.
type Attr uint8

const (
	AttrBold Attr = 1 << iota
	AttrFaint
	AttrItalic
	AttrBlink
	AttrReverse
	AttrConceal
	AttrStrikethrough
)

// Underline is the shape of a cell's underline.
type Underline uint8

const (
	UnderlineNone Underline = iota
	UnderlineSingle
	UnderlineDouble
	UnderlineCurly
	UnderlineDotted
	UnderlineDashed
)

// Style describes how a cell is drawn.
type Style struct {
	Fg, Bg         Color
	UnderlineColor Color
	Underline      Underline
	Attrs          Attr
}

// Cell is one cell of a terminal screen. A wide character occupies its own
// cell with Width 2 followed by a cell with Width 0 that should be skipped
// when drawing.
type Cell struct {
	Content string
	Width   int
	Style   Style
	// Link indexes the grid's Links from 1, or is 0 for none, so a long URL
	// spanning many cells is stored once.
	Link int
}

// PaneState is what a client needs to know about a pane to scroll it and
// route input to it.
type PaneState struct {
	// Scrollback is how many lines of history sit above the screen, and
	// Dropped how many older ones are no longer kept. A pane's lines are
	// numbered for good, from 0 for the first that left its screen, so the
	// oldest one kept is line Dropped.
	Scrollback, Dropped int
	// AltScreen is set while a full-screen program uses the alternate
	// screen, which has no history.
	AltScreen bool
	Mouse     MouseReport
}

// LiveTop is the line that the first row of the screen is.
func (s PaneState) LiveTop() int { return s.Dropped + s.Scrollback }

// Live asks for a pane's screen as it is now, rather than from a line on.
const Live = math.MaxInt

// Grid is a copy of as many of a pane's lines as fit its screen.
type Grid struct {
	Size Size
	// Top is the line that the first row is.
	Top           int
	Cells         []Cell // row-major, len == Size.W * Size.H
	Cursor        Point
	CursorVisible bool
	Links         []Link
}

// LinkOf returns the hyperlink on a cell of the grid, if it has one.
func (g Grid) LinkOf(c Cell) (Link, bool) {
	if c.Link < 1 || c.Link > len(g.Links) {
		return Link{}, false
	}
	return g.Links[c.Link-1], true
}

// At returns the cell at x, y. Out-of-range positions return a blank cell.
func (g Grid) At(x, y int) Cell {
	if x < 0 || y < 0 || x >= g.Size.W || y >= g.Size.H {
		return Cell{Content: " ", Width: 1}
	}
	return g.Cells[y*g.Size.W+x]
}
