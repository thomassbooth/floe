package domain

import (
	"slices"
	"strings"
)

// This file holds what a session knows about each window apart from where
// it is: focus, minimizing, pinning, titles, names and the busy and bell
// marks.

// SetTitle changes a window's title. It reports whether it changed.
func (s *Session) SetTitle(id WindowID, title string) bool {
	w, ok := s.windows[id]
	if !ok || w.Title == title {
		return false
	}
	w.Title = title
	return true
}

// RenameWindow gives a window a name, which is shown instead of its title
// until it is cleared with an empty name. Space around the name is dropped.
// It reports whether the name changed.
func (s *Session) RenameWindow(id WindowID, name string) bool {
	id, ok := s.pick(id)
	w := s.windows[id]
	name = strings.TrimSpace(name)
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

// Focus gives a window focus and brings it to the front, restoring it if it
// was minimized. It reports whether anything changed.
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

// Background puts a window behind the one that had focus before it, prev,
// and gives prev focus again, for a window opened without taking focus.
// The window stays above the rest, as close to the front as it can be
// without covering prev, and is the last that focus falls back to. It
// reports whether anything changed.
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

// Minimize hides a window, leaving its program running. Focus goes to the
// most recently focused window still shown. It reports whether the window
// changed.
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

// RestoreMinimized shows and focuses the most recently minimized window. It
// reports whether there was one.
func (s *Session) RestoreMinimized() bool {
	if len(s.minimized) == 0 {
		return false
	}
	return s.Focus(s.minimized[len(s.minimized)-1])
}

// TogglePin keeps a window above unpinned ones even when another has
// focus, or stops doing so. It reports whether there was a window to pin.
func (s *Session) TogglePin(id WindowID) bool {
	id, ok := s.pick(id)
	if !ok {
		return false
	}
	s.windows[id].Pinned = !s.windows[id].Pinned
	return true
}

// SetBusy marks whether a pane's program is busy printing. It reports
// whether the window changed.
func (s *Session) SetBusy(pane PaneID, busy bool) bool {
	id, ok := s.panes[pane]
	if !ok || s.windows[id].Busy == busy {
		return false
	}
	s.windows[id].Busy = busy
	return true
}

// MarkBell notes that a pane rang the bell. Only windows without focus are
// marked. It reports whether the window changed.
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

// FocusDirection moves focus to the neighbor of window from in direction
// dir, preferring recently focused windows on ties. It reports whether
// focus changed.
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

// CycleFocus moves focus delta windows along in window order, wrapping
// around: 1 is the next window, -1 the previous. It reports whether focus
// changed.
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
