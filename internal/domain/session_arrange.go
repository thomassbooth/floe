package domain

import (
	"cmp"
	"slices"
)

// Place moves and sizes a window, kept on screen, and reports whether it changed.
func (s *Session) Place(id WindowID, frame Rect) bool {
	id, ok := s.pick(id)
	if !ok {
		return false
	}
	frame = fit(frame, s.area)
	if f, _ := s.frame(id); f == frame {
		return false // so a maximized window keeps its way back
	}
	delete(s.restore, id)
	return s.put(id, frame, s.spots[id])
}

// Move shifts a window amount cells toward dir, kept on screen.
func (s *Session) Move(id WindowID, dir Direction, amount int) bool {
	id, ok := s.pick(id)
	if !ok {
		return false
	}
	f, _ := s.frame(id)
	switch dir {
	case Left:
		f.X -= amount
	case Right:
		f.X += amount
	case Up:
		f.Y -= amount
	case Down:
		f.Y += amount
	}
	return s.Place(id, f)
}

// ResizeEdge moves one edge of a window to pos, as ResizeWindowEdge
// describes, keeping it at least MinWindow and on screen.
func (s *Session) ResizeEdge(id WindowID, edge Direction, pos int) bool {
	id, ok := s.pick(id)
	if !ok {
		return false
	}
	f, _ := s.frame(id)
	a := s.area
	switch edge {
	case Left:
		x := clamp(pos, a.X, f.Right()-MinWindow.W)
		f = Rect{X: x, Y: f.Y, W: f.Right() - x, H: f.H}
	case Right:
		f.W = clamp(pos, f.X+MinWindow.W, a.Right()) - f.X
	case Up:
		y := clamp(pos, a.Y, f.Bottom()-MinWindow.H)
		f = Rect{X: f.X, Y: y, W: f.W, H: f.Bottom() - y}
	case Down:
		f.H = clamp(pos, f.Y+MinWindow.H, a.Bottom()) - f.Y
	}
	return s.Place(id, f)
}

// Resize grows (Right, Down) or shrinks (Left, Up) a window by amount cells.
// A window against the screen edge grows the other way.
func (s *Session) Resize(id WindowID, dir Direction, amount int) bool {
	id, ok := s.pick(id)
	if !ok {
		return false
	}
	f, _ := s.frame(id)
	switch dir {
	case Right:
		if f.Right() >= s.area.Right() {
			return s.ResizeEdge(id, Left, f.X-amount)
		}
		return s.ResizeEdge(id, Right, f.Right()+amount)
	case Left:
		return s.ResizeEdge(id, Right, f.Right()-amount)
	case Down:
		if f.Bottom() >= s.area.Bottom() {
			return s.ResizeEdge(id, Up, f.Y-amount)
		}
		return s.ResizeEdge(id, Down, f.Bottom()+amount)
	case Up:
		return s.ResizeEdge(id, Down, f.Bottom()-amount)
	}
	return false
}

// ToggleMaximize makes a window fill the screen, or puts a maximized window
// back where it was before it was maximized or snapped.
func (s *Session) ToggleMaximize(id WindowID) bool {
	id, ok := s.pick(id)
	if !ok {
		return false
	}
	f, _ := s.frame(id)
	if prev, held := s.restore[id]; held && f == s.area {
		delete(s.restore, id)
		return s.put(id, fit(prev.in(s.area), s.area), prev)
	}
	return s.snapTo(id, s.area)
}

// Snap moves a window into a zone, remembering its free frame for later.
func (s *Session) Snap(id WindowID, zone Zone) bool {
	id, ok := s.pick(id)
	if !ok || zone == ZoneNone {
		return false
	}
	return s.snapTo(id, zone.Rect(s.area))
}

// Tidy is TidyPage for the current page.
func (s *Session) Tidy() bool { return s.TidyPage(s.page) }

// TidyPage snaps every unpinned window that a page shows into Tile's layout, each
// to the nearest free spot so a rough arrangement keeps its shape.
func (s *Session) TidyPage(page PageID) bool {
	ids := slices.DeleteFunc(s.visible(page), func(id WindowID) bool { return s.windows[id].Pinned })
	spots := Tile(len(ids), s.area)

	type pair struct {
		window, spot, dist int
	}
	var pairs []pair
	for wi, id := range ids {
		f, _ := s.frame(id)
		for si, spot := range spots {
			pairs = append(pairs, pair{wi, si, centerDistance(f, spot)})
		}
	}
	slices.SortStableFunc(pairs, func(a, b pair) int { return a.dist - b.dist })

	usedWindow := make([]bool, len(ids))
	usedSpot := make([]bool, len(spots))
	changed := false
	for _, p := range pairs {
		if usedWindow[p.window] || usedSpot[p.spot] {
			continue
		}
		usedWindow[p.window], usedSpot[p.spot] = true, true
		changed = s.snapTo(ids[p.window], spots[p.spot]) || changed
	}
	return changed
}

// TileWith lays out the unpinned windows that the page of window id shows so that none
// hides another: in the order that they are in there, and then id. These become their own
// places, so a maximized one stays that and goes back to its new place.
func (s *Session) TileWith(id WindowID) {
	w, ok := s.windows[id]
	if !ok {
		return
	}
	ids := slices.DeleteFunc(s.visible(w.Page), func(o WindowID) bool { return o == id || s.windows[o].Pinned })
	place := func(id WindowID) Rect {
		if s.maximized(id) {
			return s.restore[id].in(s.area)
		}
		return s.spots[id].in(s.area)
	}
	slices.SortFunc(ids, func(a, b WindowID) int {
		pa, pb := place(a), place(b)
		return cmp.Or(pa.Y-pb.Y, pa.X-pb.X, int(a-b))
	})
	ids = append(ids, id)
	for i, tile := range Tile(len(ids), s.area) {
		if s.maximized(ids[i]) {
			s.restore[ids[i]] = spotAt(tile, s.area)
			continue
		}
		delete(s.restore, ids[i])
		s.put(ids[i], tile)
	}
}

// snapTo moves a window to target, remembering its free frame unless it is
// already maximized or snapped.
func (s *Session) snapTo(id WindowID, target Rect) bool {
	f, ok := s.frame(id)
	if !ok || f == target {
		return false
	}
	if _, held := s.restore[id]; !held {
		s.restore[id] = spotAt(f, s.area, s.spots[id])
	}
	return s.put(id, target)
}
