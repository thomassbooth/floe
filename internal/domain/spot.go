package domain

// spot is where a window was put. Each edge remembers the cell it was put at
// and the size of the area then, so its cell in another area is always worked
// out from there. Scaling the last result instead would add up rounding, and
// a terminal made small for a moment would leave its windows out of place.
type spot struct {
	left, top, right, bottom edgeSpot
}

// edgeSpot is cell at of an area of cells.
type edgeSpot struct {
	at, of int
}

func (e edgeSpot) in(size int) int {
	if e.of <= 0 {
		return e.at
	}
	return (2*e.at*size + e.of) / (2 * e.of) // rounded to the nearest
}

// spotAt returns the spot for r in area. An edge where one of from has its
// own takes that one, so an edge nobody moved keeps where it came from.
func spotAt(r, area Rect, from ...spot) spot {
	take := func(at, of int, side func(spot) edgeSpot) edgeSpot {
		for _, f := range from {
			if e := side(f); e.in(of) == at {
				return e
			}
		}
		return edgeSpot{at, of}
	}
	return spot{
		left:   take(r.X-area.X, area.W, func(s spot) edgeSpot { return s.left }),
		top:    take(r.Y-area.Y, area.H, func(s spot) edgeSpot { return s.top }),
		right:  take(r.Right()-area.X, area.W, func(s spot) edgeSpot { return s.right }),
		bottom: take(r.Bottom()-area.Y, area.H, func(s spot) edgeSpot { return s.bottom }),
	}
}

// in returns the spot's frame in area. In a small area it can be too small
// for a window, or off the edge; fit mends that.
func (s spot) in(area Rect) Rect {
	x, y := s.left.in(area.W), s.top.in(area.H)
	return Rect{X: area.X + x, Y: area.Y + y, W: s.right.in(area.W) - x, H: s.bottom.in(area.H) - y}
}
