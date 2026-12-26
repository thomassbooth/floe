package ui

import "github.com/thomassbooth/floe/internal/domain"

// The cells next to it that a border cell reaches.
const (
	armUp uint8 = 1 << iota
	armDown
	armLeft
	armRight
)

// The sides of its window's frame that a border cell is on. A corner is on two.
const (
	sideTop uint8 = 1 << iota
	sideBottom
	sideLeft
	sideRight

	sidesAcross = sideTop | sideBottom
	sidesAlong  = sideLeft | sideRight
)

// joint is what is known of a border cell painted so far.
type joint struct {
	arms, sides uint8
	// line is which border it was drawn with, or zero for none.
	line   uint8
	accent bool
	// label is set where a title or a marker is written over the border.
	label bool
}

// meets reports whether a border cell on sides of a frame drawn with line lies
// along the border that is there, and not across it.
func (j joint) meets(line, sides uint8) bool {
	return j.line == line && (j.sides&sidesAcross != 0 && sides&sidesAcross != 0 || j.sides&sidesAlong != 0 && sides&sidesAlong != 0)
}

// inward is the arms that, from a border cell on sides of a frame, reach into
// the frame. What they led to is under it.
func inward(sides uint8) uint8 {
	switch sides {
	case sideTop:
		return armDown
	case sideBottom:
		return armUp
	case sideLeft:
		return armRight
	case sideRight:
		return armLeft
	}
	return 0
}

// keeps reports whether what is written on the border there stays when a
// border on sides is drawn along it: the title of the window below a bottom
// border, or what the window above says at its bottom.
func (j joint) keeps(sides uint8) bool {
	return j.label && (sides&sideBottom != 0 && j.sides&sideTop != 0 || sides&sideTop != 0 && j.sides&sideBottom != 0)
}

// joints remembers the borders of the windows painted so far, so that two
// frames with a border on the same cells get one line, which branches where
// one of them turns away.
type joints struct {
	w, h  int
	cells []joint
}

func (j *joints) reset(w, h int) {
	j.w, j.h = w, h
	if n := w * h; cap(j.cells) < n {
		j.cells = make([]joint, n)
	} else {
		j.cells = j.cells[:n]
		clear(j.cells)
	}
}

func (j *joints) at(x, y int) *joint {
	if x < 0 || y < 0 || x >= j.w || y >= j.h {
		return nil
	}
	return &j.cells[y*j.w+x]
}

// cover forgets the borders under r, which a window hides.
func (j *joints) cover(r domain.Rect) {
	for y := r.Y; y < r.Bottom(); y++ {
		for x := r.X; x < r.Right(); x++ {
			if c := j.at(x, y); c != nil {
				*c = joint{}
			}
		}
	}
}

// label notes that width cells from x are written over the border.
func (j *joints) label(x, y, width int) {
	for ; width > 0; x, width = x+1, width-1 {
		if c := j.at(x, y); c != nil {
			c.label = true
		}
	}
}

type border struct {
	topLeft, topRight, bottomLeft, bottomRight, horizontal, vertical string
	// These are for where another border branches off: to the right, to the
	// left, down, up and all ways.
	fromLeft, fromRight, fromTop, fromBottom, cross string
}

var (
	roundedBorder = border{"╭", "╮", "╰", "╯", "─", "│", "├", "┤", "┬", "┴", "┼"}
	// dashedBorder is for arrange mode.
	dashedBorder = border{"╭", "╮", "╰", "╯", "┄", "┆", "├", "┤", "┬", "┴", "┼"}
	// heavyBorder is for the window being dragged.
	heavyBorder = border{"┏", "┓", "┗", "┛", "━", "┃", "┣", "┫", "┳", "┻", "╋"}
	// snapBorder outlines the zone a dragged window will snap to.
	snapBorder = border{"╔", "╗", "╚", "╝", "═", "║", "╠", "╣", "╦", "╩", "╬"}
)

// glyph is the border cell that reaches arms.
func (b border) glyph(arms uint8) string {
	switch arms {
	case armLeft | armRight:
		return b.horizontal
	case armUp | armDown:
		return b.vertical
	case armDown | armRight:
		return b.topLeft
	case armDown | armLeft:
		return b.topRight
	case armUp | armRight:
		return b.bottomLeft
	case armUp | armLeft:
		return b.bottomRight
	case armUp | armDown | armRight:
		return b.fromLeft
	case armUp | armDown | armLeft:
		return b.fromRight
	case armLeft | armRight | armDown:
		return b.fromTop
	case armLeft | armRight | armUp:
		return b.fromBottom
	}
	return b.cross
}
