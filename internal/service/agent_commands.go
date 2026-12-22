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

// promptAgent types a prompt into a pane and presses enter, unless its
// agent is waiting for an answer or a shell would run the prompt as a command.
// A program floe does not recognise may still be an agent, so it gets the
// prompt, as does a pane the system will not tell about.
func (s *Service) promptAgent(c domain.PromptAgent) error {
	sess, ok := s.server.SessionForPane(c.Pane)
	if !ok {
		return errWindowGone
	}
	w, _ := sess.WindowForPane(c.Pane)
	if w.Agent.State == domain.AgentBlocked {
		return domain.ErrAgentBlocked
	}
	if atPrompt, known := s.host.AtPrompt(c.Pane); known && atPrompt {
		return errNoAgentRunning
	}
	s.activity.typedKeys(c.Pane)
	s.host.Paste(c.Pane, c.Text)
	s.host.SendKey(c.Pane, domain.Key{Code: domain.KeyEnter})
	return nil
}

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
