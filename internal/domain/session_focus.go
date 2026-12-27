package domain

import (
	"slices"
)

// SetTitle changes a window's title and reports whether it changed.
func (s *Session) SetTitle(id WindowID, title string) bool {
	w, ok := s.windows[id]
	if !ok || w.Title == title {
		return false
	}
	w.Title = title
	return true
}

// maxWindowName is longer than any border or tab shows.
const maxWindowName = 80

// RenameWindow names a window, shown instead of its title; empty clears it.
// The name is kept as one line of what shows, since it is printed in the
// terminals of whoever lists the windows.
func (s *Session) RenameWindow(id WindowID, name string) bool {
	id, ok := s.pick(id)
	w := s.windows[id]
	name = CleanAgentText(name, maxWindowName)
	if !ok || w.Name == name {
		return false
	}
	w.Name = name
	return true
}

// Focused returns the window with focus.
func (s *Session) Focused() (Window, bool) {
	id, ok := s.focused()
	if !ok {
		return Window{}, false
	}
	return *s.windows[id], true
}

// Focus focuses and raises a window, restoring it if minimized.
func (s *Session) Focus(id WindowID) bool {
	id, ok := s.pick(id)
	if !ok {
		return false
	}
	restored := s.isMinimized(id)
	s.minimized = slices.DeleteFunc(s.minimized, func(m WindowID) bool { return m == id })
	raised := s.stack.Raise(id) || restored
	w := s.windows[id]
	cleared := w.Bell || w.Agent.Unseen
	w.Bell = false
	w.Agent.Unseen = false
	if cur, _ := s.focused(); cur == id {
		return raised || cleared
	}
	s.touch(id)
	return true
}

// Background puts a window opened without taking focus just behind prev,
// refocuses prev, and makes the window the last that focus falls back to.
func (s *Session) Background(id, prev WindowID) bool {
	_, okID := s.windows[id]
	_, okPrev := s.windows[prev]
	if !okID || !okPrev || id == prev {
		return false
	}
	s.history = slices.DeleteFunc(s.history, func(h WindowID) bool { return h == id })
	s.history = append([]WindowID{id}, s.history...)
	s.touch(prev)
	s.stack.Lower(id, prev)
	return true
}

// Minimize hides a window, leaving its program running, and focuses the
// previous window.
func (s *Session) Minimize(id WindowID) bool {
	id, ok := s.pick(id)
	if !ok || s.isMinimized(id) {
		return false
	}
	s.minimized = append(s.minimized, id)
	if cur, ok := s.focused(); ok {
		s.stack.Raise(cur)
	}
	return true
}

// StartMinimized hides a window just opened, giving focus back to the one that
// had it. Those the user minimized are restored before it.
func (s *Session) StartMinimized(id WindowID) bool {
	if _, ok := s.windows[id]; !ok || s.isMinimized(id) {
		return false
	}
	s.history = slices.DeleteFunc(s.history, func(h WindowID) bool { return h == id })
	s.history = append([]WindowID{id}, s.history...)
	s.minimized = append([]WindowID{id}, s.minimized...)
	if cur, ok := s.focused(); ok {
		s.stack.Raise(cur)
	}
	return true
}

// RestoreMinimized shows and focuses the most recently minimized window.
func (s *Session) RestoreMinimized() bool {
	if len(s.minimized) == 0 {
		return false
	}
	return s.Focus(s.minimized[len(s.minimized)-1])
}

// TogglePin toggles keeping a window above unpinned ones.
func (s *Session) TogglePin(id WindowID) bool {
	id, ok := s.pick(id)
	if !ok {
		return false
	}
	s.windows[id].Pinned = !s.windows[id].Pinned
	return true
}

// SetBusy marks whether a pane's program is busy printing.
func (s *Session) SetBusy(pane PaneID, busy bool) bool {
	id, ok := s.panes[pane]
	if !ok || s.windows[id].Busy == busy {
		return false
	}
	s.windows[id].Busy = busy
	return true
}

// MarkBell marks a pane's window as having rung the bell, unless it has focus.
func (s *Session) MarkBell(pane PaneID) bool {
	w, ok := s.unfocusedWindowFor(pane)
	if !ok || w.Bell {
		return false
	}
	w.Bell = true
	return true
}

func (s *Session) unfocusedWindowFor(pane PaneID) (*Window, bool) {
	id, ok := s.panes[pane]
	if !ok {
		return nil, false
	}
	if cur, _ := s.focused(); cur == id {
		return nil, false
	}
	return s.windows[id], true
}

// FocusDirection focuses the neighbor of from toward dir, preferring
// recently focused windows on ties.
func (s *Session) FocusDirection(from WindowID, dir Direction) bool {
	from, ok := s.pick(from)
	if !ok {
		return false
	}
	next, ok := Neighbor(s.placements(), from, dir, s.recency)
	if !ok {
		return false
	}
	return s.Focus(next)
}

// CycleFocus moves focus delta windows along in window order, wrapping around.
func (s *Session) CycleFocus(delta int) bool {
	cur, ok := s.focused()
	if !ok {
		return false
	}
	ids := slices.Sorted(slices.Values(s.visible()))
	i := slices.Index(ids, cur)
	n := len(ids)
	return s.Focus(ids[((i+delta)%n+n)%n])
}
