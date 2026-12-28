package domain

import "fmt"

// Apply carries out a command that rearranges or relabels the session's
// windows and reports whether anything changed. Commands that start or stop
// programs or reach beyond the session are the service's, and refused here.
func (s *Session) Apply(cmd Command) (bool, error) {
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
	case CyclePage:
		return s.CyclePage(c.Delta), nil
	case MoveToPage:
		return s.MoveToPage(c.ID, c.Page)
	case Tidy:
		return s.Tidy(), nil
	case RestoreMinimized:
		return s.RestoreMinimized(), nil
	}
	return false, fmt.Errorf("unsupported command %T", cmd)
}
