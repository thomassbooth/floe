package domain

import "fmt"

// Apply carries out a command that rearranges or relabels the session's
// windows: focus, layout, pinning and names. The window a command names is
// found with Target, so zero means the focused one. It reports whether
// anything changed. Commands that start or stop programs, or reach beyond
// this session, are the service's to carry out, and are refused here.
func (s *Session) Apply(cmd Command) (bool, error) {
	// on runs f on the window id means, if there is one.
	on := func(id WindowID, f func(WindowID) bool) (bool, error) {
		w, ok, err := s.Target(id)
		if !ok {
			return false, err
		}
		return f(w.ID), nil
	}
	switch c := cmd.(type) {
	case FocusWindow:
		return on(c.ID, s.Focus)
	case FocusDirection:
		return on(c.ID, func(id WindowID) bool { return s.FocusDirection(id, c.Dir) })
	case CycleFocus:
		return s.CycleFocus(c.Delta), nil
	case MoveWindow:
		return on(c.ID, func(id WindowID) bool { return s.Move(id, c.Dir, c.Amount) })
	case ResizeWindow:
		return on(c.ID, func(id WindowID) bool { return s.Resize(id, c.Dir, c.Amount) })
	case PlaceWindow:
		return on(c.ID, func(id WindowID) bool { return s.Place(id, c.Frame) })
	case ResizeWindowEdge:
		return on(c.ID, func(id WindowID) bool { return s.ResizeEdge(id, c.Edge, c.Position) })
	case SnapWindow:
		return on(c.ID, func(id WindowID) bool { return s.Snap(id, c.Zone) })
	case ToggleMaximize:
		return on(c.ID, s.ToggleMaximize)
	case MinimizeWindow:
		return on(c.ID, s.Minimize)
	case TogglePin:
		return on(c.ID, s.TogglePin)
	case RenameWindow:
		return on(c.ID, func(id WindowID) bool { return s.RenameWindow(id, c.Name) })
	case Tidy:
		return s.Tidy(), nil
	case RestoreMinimized:
		return s.RestoreMinimized(), nil
	}
	return false, fmt.Errorf("unsupported command %T", cmd)
}
