package service

import (
	"errors"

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

	cmd, err := c.Aimed(win)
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
