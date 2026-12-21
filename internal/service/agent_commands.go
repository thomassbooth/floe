package service

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/thomassbooth/floe/internal/domain"
)

var (
	// errNoAgentWaiting answers FocusAgent when no agent wants anyone.
	errNoAgentWaiting = errors.New("no agent is waiting for you")
	// errNoProgram refuses StartAgent without an absolute program path:
	// the server's PATH is not the caller's, so the caller looks it up.
	errNoProgram = errors.New("start an agent: the program must be an absolute path")
)

// startAgent opens a window running an agent, or any program, and returns
// it.
func (s *Service) startAgent(c domain.StartAgent) (domain.WindowInfo, error) {
	if c.Program.IsShell() || !filepath.IsAbs(c.Program.Args[0]) {
		return domain.WindowInfo{}, errNoProgram
	}
	var (
		sess *domain.Session
		ok   bool
	)
	switch {
	case c.Session != "":
		if sess, ok = s.server.SessionByName(c.Session); !ok {
			return domain.WindowInfo{}, fmt.Errorf("session %q: %w", c.Session, domain.ErrUnknownSession)
		}
	case c.From != 0:
		sess, ok = s.server.SessionForPane(c.From)
	}
	if !ok {
		if sess, ok = s.server.MostRecentSession(0); !ok {
			return domain.WindowInfo{}, errNoSession
		}
	}
	if sess.Area().Empty() {
		return domain.WindowInfo{}, fmt.Errorf("session %q has not been shown yet, so it has no room for a window", sess.Name())
	}
	like := c.From
	if like == 0 {
		if w, ok := sess.Focused(); ok {
			like = w.Pane
		}
	}
	win, err := s.windows.openProgram(sess, c.Dir, like, c.Program)
	if err != nil {
		return domain.WindowInfo{}, err
	}
	if c.Name != "" {
		sess.RenameWindow(win.ID, c.Name)
	}
	s.markDirty(sess.ID())
	for _, w := range s.server.Windows() {
		if w.Pane == win.Pane {
			return w, nil
		}
	}
	return domain.WindowInfo{}, errWindowGone
}

// promptAgent types a prompt into a pane and presses enter, unless its
// agent is waiting for an answer.
func (s *Service) promptAgent(c domain.PromptAgent) error {
	sess, ok := s.server.SessionForPane(c.Pane)
	if !ok {
		return errWindowGone
	}
	w, _ := sess.WindowForPane(c.Pane)
	if w.Agent.State == domain.AgentBlocked {
		return domain.ErrAgentBlocked
	}
	s.activity.typed(c.Pane)
	s.host.Paste(c.Pane, c.Text)
	s.host.SendKey(c.Pane, domain.Key{Code: domain.KeyEnter})
	return nil
}

// focusAgent shows a client the agent that most needs someone.
func (s *Service) focusAgent(client domain.ClientID) error {
	var current domain.PaneID
	if sess, ok := s.clients.session(client); ok {
		if w, ok := sess.Focused(); ok {
			current = w.Pane
		}
	}
	next, ok := s.server.NextAgent(current)
	if !ok {
		return errNoAgentWaiting
	}
	return s.showWindow(client, next.Session, next.Window)
}

// showWindow switches a client to a session, if it is not there already,
// and focuses one of its windows.
func (s *Service) showWindow(client domain.ClientID, session domain.SessionID, window domain.WindowID) error {
	sess, ok := s.server.Session(session)
	if !ok {
		return fmt.Errorf("show session %d: %w", session, domain.ErrUnknownSession)
	}
	if _, ok := sess.Window(window); !ok {
		return fmt.Errorf("show window %d: %w", window, domain.ErrUnknownWindow)
	}
	if cur, ok := s.clients.session(client); !ok || cur != sess {
		if err := s.attach(client, sess); err != nil {
			return err
		}
	}
	if sess.Focus(window) {
		s.markDirty(sess.ID())
	}
	return nil
}
