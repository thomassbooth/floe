package domain

import "fmt"

// Scripted is a command from a script rather than from someone at a
// screen. It acts on the session showing Pane and, where the command takes
// a window and names none, on Pane's window. A zero Pane means the most
// recently used session and its focused window. Commands that would
// change what the sender is looking at, such as attaching, are refused.
type Scripted struct {
	Pane    PaneID
	Command Command
}

// Aimed returns the script's command pointed at its window, win, when the
// command takes a window and names none. A zero win leaves the focused
// window. Commands a script may not send are refused here, so a new
// command is refused until someone decides what it means from a script.
func (s Scripted) Aimed(win WindowID) (Command, error) {
	fill := func(id *WindowID) {
		if *id == 0 {
			*id = win
		}
	}
	switch c := s.Command.(type) {
	case SplitWindow:
		fill(&c.ID)
		return c, nil
	case FocusDirection:
		fill(&c.ID)
		return c, nil
	case ResizeWindow:
		fill(&c.ID)
		return c, nil
	case MoveWindow:
		fill(&c.ID)
		return c, nil
	case TogglePin:
		fill(&c.ID)
		return c, nil
	case ToggleMaximize:
		fill(&c.ID)
		return c, nil
	case MinimizeWindow:
		fill(&c.ID)
		return c, nil
	case RenameWindow:
		fill(&c.ID)
		return c, nil
	case CloseWindow:
		fill(&c.ID)
		return c, nil
	case SendKey:
		fill(&c.Window)
		return c, nil
	case RenameSession, KillSession, NewWindow,
		FocusWindow, CycleFocus, PlaceWindow,
		ResizeWindowEdge, SnapWindow, Tidy,
		RestoreMinimized:
		return c, nil
	}
	return nil, fmt.Errorf("%T cannot be sent from a script", s.Command)
}
