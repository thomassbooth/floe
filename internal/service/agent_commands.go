package service

import (
	"errors"
	"fmt"

	"github.com/thomassbooth/floe/internal/domain"
)

var (
	errNoAgentWaiting = errors.New("no agent is waiting for you")
	errNoAgentHere    = errors.New("the window has no agent to describe")
	errNoAgentRunning = errors.New("no agent is running in the window, as its shell is at its prompt; floe run types a command there")
)

func (s *Service) describeAgent(c domain.DescribeAgent) error {
	sess, ok := s.server.SessionForPane(c.Pane)
	if !ok {
		return errWindowGone
	}
	if w, _ := sess.WindowForPane(c.Pane); !w.Agent.Active() {
		return errNoAgentHere
	}
	if sess.DescribeAgent(c.Pane, c.Text) {
		s.markDirty(sess.ID())
	}
	return nil
}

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
