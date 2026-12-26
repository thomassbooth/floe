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
