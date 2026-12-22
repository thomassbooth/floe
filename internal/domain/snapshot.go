package domain

// Snapshot is a read-only copy of a session's state, ready for drawing.
type Snapshot struct {
	Session SessionID
	Name    string
	Area    Rect
	// Windows are in draw order, back to front. Minimized windows come
	// first and are not drawn.
	Windows []WindowView
	// Focused is zero when the session has no windows.
	Focused WindowID
}

// WindowView is one window as it appears on screen.
type WindowView struct {
	ID    WindowID
	Pane  PaneID
	Title string
	// Name, Busy, Bell and Pinned are as in Window.
	Name       string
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
}

// WindowAt returns the front-most window whose frame contains x, y.
func (s Snapshot) WindowAt(x, y int) (WindowView, bool) {
	for i := len(s.Windows) - 1; i >= 0; i-- {
		if !s.Windows[i].Minimized && s.Windows[i].Frame.Contains(x, y) {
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
