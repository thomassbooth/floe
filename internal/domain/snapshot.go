package domain

import "slices"

// Snapshot is a read-only copy of a session's state, ready for drawing.
type Snapshot struct {
	Session SessionID
	Name    string
	Area    Rect
	// Windows are those of all pages, in draw order, back to front. Those that
	// are not drawn, as Shows says, come first.
	Windows []WindowView
	// Focused is zero when the current page shows no window.
	Focused WindowID
	// Page is the current page, the one on screen.
	Page PageID
}

// Shows reports whether a window of the snapshot is on screen: it is on the current
// page and not minimized.
func (s Snapshot) Shows(w WindowView) bool { return w.Page == s.Page && !w.Minimized }

// WithFocus is the snapshot as it will be once window id has the focus, apart from
// which window is in front of which.
func (s Snapshot) WithFocus(id WindowID) Snapshot {
	i := slices.IndexFunc(s.Windows, func(w WindowView) bool { return w.ID == id })
	if i < 0 {
		return s
	}
	s.Windows = slices.Clone(s.Windows)
	s.Focused, s.Page = id, s.Windows[i].Page
	s.Windows[i].Minimized = false
	for j := range s.Windows {
		s.Windows[j].Focused = j == i
	}
	return s
}

// WindowView is one window as it appears on screen.
type WindowView struct {
	ID    WindowID
	Pane  PaneID
	Title string
	// Name, Page, Busy, Bell and Pinned are as in Window.
	Name       string
	Page       PageID
	Busy, Bell bool
	Frame      Rect
	Content    Rect
	Focused    bool
	// Maximized is set while the window fills the screen and remembers
	// where to go back to.
	Maximized bool
	Minimized bool
	Pinned    bool
	// Restore is where a maximized or snapped window goes back to; empty
	// for a free window.
	Restore Rect
	Agent   Agent
	// Sandbox is what the window shows of its sandbox.
	Sandbox SandboxMark
}

// WindowAt returns the front-most window whose frame contains x, y.
func (s Snapshot) WindowAt(x, y int) (WindowView, bool) {
	for i := len(s.Windows) - 1; i >= 0; i-- {
		if s.Shows(s.Windows[i]) && s.Windows[i].Frame.Contains(x, y) {
			return s.Windows[i], true
		}
	}
	return WindowView{}, false
}

// FocusedWindow returns the window with focus.
func (s Snapshot) FocusedWindow() (WindowView, bool) {
	for _, w := range s.Windows {
		if w.Focused {
			return w, true
		}
	}
	return WindowView{}, false
}
