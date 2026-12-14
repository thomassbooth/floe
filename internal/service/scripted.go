package service

import (
	"errors"
	"fmt"

	"github.com/thomassbooth/floe/internal/domain"
)

var (
	// errWindowGone answers a script whose window has closed since it
	// started.
	errWindowGone = errors.New("the window this script ran in has closed")
	// errNoSession answers a script run outside floe when there is no
	// session to act on.
	errNoSession = errors.New("there is no floe session")
)

// applyScripted carries out a command from a script: in the session of the
// pane it ran in, on that pane's window where the command takes one.
func (s *Service) applyScripted(c domain.Scripted) error {
	var (
		sess *domain.Session
		win  domain.WindowID
		ok   bool
	)
	if c.Pane != 0 {
		if sess, ok = s.server.SessionForPane(c.Pane); !ok {
			return errWindowGone
		}
		w, _ := sess.WindowForPane(c.Pane)
		win = w.ID
	} else if sess, ok = s.server.MostRecentSession(0); !ok {
		return errNoSession
	}

	cmd, err := aim(c.Command, win)
	if err != nil {
		return err
	}
	if k, ok := cmd.(domain.KillSession); ok {
		if k.ID == 0 {
			k.ID = sess.ID()
		}
		return s.killSession(k.ID)
	}
	return s.applyTo(sess, cmd)
}

// aim points a script's command at its window, win, when the command takes
// a window and names none. A zero win leaves the focused window. Commands a
// script may not send are refused here: those that would change what
// someone is looking at, such as attaching, and any new command until
// someone decides what it means from a script.
func aim(cmd domain.Command, win domain.WindowID) (domain.Command, error) {
	fill := func(id *domain.WindowID) {
		if *id == 0 {
			*id = win
		}
	}
	switch c := cmd.(type) {
	case domain.SplitWindow:
		fill(&c.ID)
		return c, nil
	case domain.FocusDirection:
		fill(&c.ID)
		return c, nil
	case domain.ResizeWindow:
		fill(&c.ID)
		return c, nil
	case domain.MoveWindow:
		fill(&c.ID)
		return c, nil
	case domain.TogglePin:
		fill(&c.ID)
		return c, nil
	case domain.ToggleMaximize:
		fill(&c.ID)
		return c, nil
	case domain.MinimizeWindow:
		fill(&c.ID)
		return c, nil
	case domain.RenameWindow:
		fill(&c.ID)
		return c, nil
	case domain.CloseWindow:
		fill(&c.ID)
		return c, nil
	case domain.SendKey:
		fill(&c.Window)
		return c, nil
	case domain.RenameSession, domain.KillSession, domain.NewWindow,
		domain.FocusWindow, domain.CycleFocus, domain.PlaceWindow,
		domain.ResizeWindowEdge, domain.SnapWindow, domain.Tidy,
		domain.RestoreMinimized:
		return c, nil
	}
	return nil, fmt.Errorf("%T cannot be sent from a script", cmd)
}
