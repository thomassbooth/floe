package domain

import "slices"

// Neighbor finds the window next to from in direction dir: past from's edge,
// or sharing that border, and beside it for more than a corner on the other
// axis. Ties go to the closest,
// then the longest shared edge, then the lowest rank.
func Neighbor(placements []Placement, from WindowID, dir Direction, rank func(WindowID) int) (WindowID, bool) {
	var cur Rect
	found := false
	for _, p := range placements {
		if p.Window == from {
			cur, found = p.Frame, true
			break
		}
	}
	if !found {
		return 0, false
	}

	type candidate struct {
		window              WindowID
		dist, overlap, rank int
	}
	var beside []candidate
	for _, p := range placements {
		if p.Window == from {
			continue
		}
		r := p.Frame
		var dist, overlap int
		switch dir {
		case Left:
			dist, overlap = cur.X-r.Right(), span(cur.Y, cur.Bottom(), r.Y, r.Bottom())
		case Right:
			dist, overlap = r.X-cur.Right(), span(cur.Y, cur.Bottom(), r.Y, r.Bottom())
		case Up:
			dist, overlap = cur.Y-r.Bottom(), span(cur.X, cur.Right(), r.X, r.Right())
		case Down:
			dist, overlap = r.Y-cur.Bottom(), span(cur.X, cur.Right(), r.X, r.Right())
		}
		if dist < -1 || overlap <= 1 {
			continue
		}
		beside = append(beside, candidate{p.Window, max(dist, 0), overlap, rank(p.Window)})
	}
	if len(beside) == 0 {
		return 0, false
	}
	closest := slices.MinFunc(beside, func(a, b candidate) int { return a.dist - b.dist }).dist
	beside = slices.DeleteFunc(beside, func(c candidate) bool { return c.dist != closest })
	longest := slices.MaxFunc(beside, func(a, b candidate) int { return a.overlap - b.overlap }).overlap
	// The halves of a split differ by a cell, and count as equal.
	beside = slices.DeleteFunc(beside, func(c candidate) bool { return c.overlap < longest-1 })
	return slices.MinFunc(beside, func(a, b candidate) int { return a.rank - b.rank }).window, true
}

// span returns how long the ranges [a0, a1) and [b0, b1) overlap.
func span(a0, a1, b0, b1 int) int {
	return min(a1, b1) - max(a0, b0)
}
