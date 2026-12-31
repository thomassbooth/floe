package domain

// Spot is where a window was put. Each edge remembers the cell its border was
// put at and the size of the area then, so its cell in another area is always
// worked out from there. Scaling the last result instead would add up rounding,
// and a terminal made small for a moment would leave its windows out of place.
// Right and Bottom are the last cells of the frame, not the ones past it, so
// two windows that share a border have the same edge there and keep sharing
// it in any area.
type Spot struct {
	Left, Top, Right, Bottom Edge
}

// Edge is cell At of an area of Of cells.
type Edge struct {
	At, Of int
}

// in keeps the first and the last cell of the area the first and the last.
func (e Edge) in(size int) int {
	if e.Of <= 1 {
		return e.At
	}
	last := e.Of - 1
	return (2*e.At*max(size-1, 0) + last) / (2 * last) // rounded to the nearest
}

// compare orders edges by where they are in an area of any size.
func (e Edge) compare(o Edge) int { return e.At*max(o.Of-1, 1) - o.At*max(e.Of-1, 1) }

// linesUp reports whether two edges are at the same cell, in an area of size cells and
// also where they were put. In a smaller area edges that are apart can round to one cell.
func linesUp(a, b Edge, size int) bool {
	of := min(a.Of, b.Of)
	return a.in(of) == b.in(of) && a.in(size) == b.in(size)
}

// meets is linesUp for the last edge of one window and the first of the next, which share
// the border there. Windows laid out before borders were shared lie side by side instead,
// and count as well.
func meets(end, start Edge, size int) bool {
	near := func(size int) bool {
		apart := start.in(size) - end.in(size)
		return apart == 0 || apart == 1
	}
	return near(min(end.Of, start.Of)) && near(size)
}

// grow extends s across gone, which has it on side.
func (s Spot) grow(gone Spot, side Direction) Spot {
	switch side {
	case Left:
		s.Right = gone.Right
	case Right:
		s.Left = gone.Left
	case Up:
		s.Bottom = gone.Bottom
	case Down:
		s.Top = gone.Top
	}
	return s
}

// spotAt returns the spot for r in area. An edge where one of from has its
// own takes that one, so an edge nobody moved keeps where it came from.
func spotAt(r, area Rect, from ...Spot) Spot {
	take := func(at, of int, side func(Spot) Edge) Edge {
		for _, f := range from {
			if e := side(f); e.in(of) == at {
				return e
			}
		}
		return Edge{at, of}
	}
	return Spot{
		Left:   take(r.X-area.X, area.W, func(s Spot) Edge { return s.Left }),
		Top:    take(r.Y-area.Y, area.H, func(s Spot) Edge { return s.Top }),
		Right:  take(r.Right()-1-area.X, area.W, func(s Spot) Edge { return s.Right }),
		Bottom: take(r.Bottom()-1-area.Y, area.H, func(s Spot) Edge { return s.Bottom }),
	}
}

// in returns the spot's frame in area. In a small area it can be too small
// for a window, or off the edge; fit mends that.
func (s Spot) in(area Rect) Rect {
	x, y := s.Left.in(area.W), s.Top.in(area.H)
	return Rect{X: area.X + x, Y: area.Y + y, W: s.Right.in(area.W) - x + 1, H: s.Bottom.in(area.H) - y + 1}
}
