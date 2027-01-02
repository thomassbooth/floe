package domain

import (
	"slices"

	"github.com/thomassbooth/floe/internal/heard"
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

// maxWindowName is longer than any border or status bar shows.
const maxWindowName = 80

// RenameWindow names a window, shown instead of its title; empty clears it.
// The name is kept as one line of what shows, since it is printed in the
// terminals of whoever lists the windows.
func (s *Session) RenameWindow(id WindowID, name string) bool {
	id, ok := s.pick(id)
	w := s.windows[id]
	name = CleanAgentText(name, maxWindowName)
	if !ok || w.Name == name && w.NameFrom == heard.Nowhere {
		return false
	}
	w.Name, w.NameFrom = name, heard.Nowhere
	return true
}

// NameHeard notes that the name of a window comes from a sandbox.
func (s *Session) NameHeard(id WindowID, from heard.Sandbox) {
	if w, ok := s.windows[id]; ok {
		w.NameFrom = from
	}
}

// TitleHeard notes which sandbox the title of a pane's window may come from, and reports
// whether that changed. It holds until the window is titled again, as a title stays after
// whoever set it.
func (s *Session) TitleHeard(pane PaneID, from heard.Sandbox) bool {
	id, ok := s.panes[pane]
	if !ok || s.windows[id].TitleFrom == from {
		return false
	}
	s.windows[id].TitleFrom = from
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

// Focus focuses and raises a window, restoring it if minimized. The page it is on
// becomes the current one.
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
	cur, _ := s.focused()
	s.page = w.Page
	s.touch(id)
	return cur != id || raised || cleared
}

// Background puts a window opened without taking focus just behind the one that
// comes first on its page, and makes it the last that focus falls back to. The
// session shows page again, and prev has focus, both as before the window opened.
// Zero for prev means that nothing had focus, and then a window on that same page
// keeps it.
func (s *Session) Background(id, prev WindowID, page PageID) bool {
	w, ok := s.windows[id]
	if _, okPrev := s.windows[prev]; !ok || id == prev || prev != 0 && !okPrev {
		return false
	}
	if !s.hasPage(page) || prev == 0 && w.Page == page {
		return false
	}
	s.recedes(id)
	s.page = page
	if prev != 0 {
		s.touch(prev)
	}
	if first, ok := s.focusedOn(w.Page); ok {
		s.stack.Lower(id, first)
	}
	return true
}

// recedes makes a window the last that focus falls back to.
func (s *Session) recedes(id WindowID) {
	s.history = slices.DeleteFunc(s.history, func(h WindowID) bool { return h == id })
	s.history = append([]WindowID{id}, s.history...)
}

// Minimize hides a window, leaving its program running, and focuses the
// previous window.
func (s *Session) Minimize(id WindowID) bool {
	id, ok := s.pick(id)
	if !ok || s.isMinimized(id) {
		return false
	}
	s.minimized = append(s.minimized, id)
	s.focusFell()
	return true
}

// StartMinimized hides a window just opened, showing page again, as before it
// opened, and giving focus back to the one that had it. Those the user minimized
// are restored before it.
func (s *Session) StartMinimized(id WindowID, page PageID) bool {
	if _, ok := s.windows[id]; !ok || s.isMinimized(id) {
		return false
	}
	s.recedes(id)
	s.minimized = append([]WindowID{id}, s.minimized...)
	if s.hasPage(page) {
		s.page = page
	}
	if cur, ok := s.focused(); ok {
		s.stack.Raise(cur)
	}
	return true
}

// RestoreMinimized shows and focuses the most recently minimized window of the
// current page.
func (s *Session) RestoreMinimized() bool {
	for _, id := range slices.Backward(s.minimized) {
		if s.windows[id].Page == s.page {
			return s.Focus(id)
		}
	}
	return false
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
	next, ok := Neighbor(s.placements(s.windows[from].Page), from, dir, s.recency)
	if !ok {
		return false
	}
	return s.Focus(next)
}

// CycleFocus moves focus delta windows along the current page in window order,
// wrapping around.
func (s *Session) CycleFocus(delta int) bool {
	cur, ok := s.focused()
	if !ok {
		return false
	}
	ids := slices.Sorted(slices.Values(s.visible(s.page)))
	i := slices.Index(ids, cur)
	n := len(ids)
	return s.Focus(ids[((i+delta)%n+n)%n])
}
