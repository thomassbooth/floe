package service

import (
	"errors"
	"fmt"
	"slices"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

var (
	errNoAgentWaiting = errors.New("no agent is waiting for you")
	errNoAgentHere    = errors.New("the window has no agent to describe")
	errNoAgentRunning = errors.New("no agent is running in the window, as its shell is at its prompt; floe run types a command there")
)

// observeAgent has what came of it on the agent's window before it answers.
func (s *Service) observeAgent(client domain.ClientID, c domain.ObserveAgent) domain.Result {
	return s.observeIn(client, c, true)
}

// observeIn takes the word of whoever says so for which conversation is in the pane only with
// trusted. Agents that share a process find their windows by that, so one in a sandbox could
// pass its window off as theirs.
func (s *Service) observeIn(client domain.ClientID, c domain.ObserveAgent, trusted bool) domain.Result {
	c.Observations = slices.Clone(c.Observations)
	for i := range c.Observations {
		o := &c.Observations[i]
		o.At = s.agentClock.heard(o.At)
		if c.Pane != 0 {
			// Whatever they say of it, or one window's could change another's.
			o.Who.Window = paneWindow(c.Pane)
		}
	}
	knows := c.Pane != 0
	if !knows {
		if c.Pane, c.Observations = s.place.find(c.Observations, c.Call); c.Pane == 0 {
			return domain.Result{}
		}
	}
	if _, ok := s.server.SessionForPane(c.Pane); !ok {
		return domain.Result{Err: errWindowGone}
	}
	if knows && trusted {
		for _, o := range c.Observations {
			s.place.tell(c.Pane, o.Who)
		}
	}
	news := s.life.observe(c.Observations)
	s.agents.observed(c, news, client)
	s.replies.pass(c.Pane)
	res := domain.Result{RunByAnother: s.life.runByAnother(c.Observations)}
	if c.Dir != "" && !res.RunByAnother {
		s.host.SetAgentDir(c.Pane, c.Dir)
	}
	s.followAgents()
	return res
}

// followAgents puts what came of the latest news of agents on their windows, and
// then passes it on.
func (s *Service) followAgents() {
	s.reconcile.check()
	for _, sess := range s.agents.refresh() {
		s.markDirty(sess.ID())
	}
	happened := s.life.takeHappened()
	s.steps.tell(happened)
	s.promptTurns.take(happened)
	s.promptTurns.refresh()
}

// mindTasks comes before anything is published, so a failure that is to be tried again
// never shows, nor the rest of an agent whose task floe checks.
func (s *Service) mindTasks() {
	// A failure that comes to show can make way for the agent's next task, which hides it
	// again. That settles at once, and the bound is only in case it ever does not.
	for range 4 {
		s.jobs.refresh()
		if !s.agents.hold(s.jobs.jobs.Minded(), s.jobs.jobs.Awaited()) {
			return
		}
		s.followAgents()
	}
}

// notePrompt keeps what was typed into an agent, and has the client told what becomes of
// it if follow is set. It reports whether it is, which it cannot be for an agent that is
// not known to report its turns.
func (s *Service) notePrompt(client domain.ClientID, pane domain.PaneID, p typedPrompt, follow bool) bool {
	lead := s.agents.lead(pane)
	if lead == "" || !s.life.life.Reports(lead).Events || s.place.lost(pane) {
		return false
	}
	typed := s.promptTurns.typed(lead, p)
	if follow {
		s.promptTurns.follow(client, pane, lead, typed)
	}
	return follow
}

// promptsOpen is how many prompts to the agents in the sandbox of a pane are yet to be typed or
// dealt with.
func (s *Service) promptsOpen(pane domain.PaneID) int {
	n, windows := 0, make(map[string]bool)
	for _, p := range s.confined.beside(pane) {
		n += len(s.prompts.held[p])
		windows[paneWindow(p)] = true
	}
	// An agent can have gone to the background with what it was typed.
	for lead, l := range s.promptTurns.logs {
		if len(l.typed) > 0 && windows[s.life.life.Origin(lead).Window] {
			n += len(l.typed)
		}
	}
	return n
}

// noteEntered keeps that the user typed into an agent, which may not tell of it.
func (s *Service) noteEntered(pane domain.PaneID) {
	if s.confined.source(pane) != heard.Nowhere && s.promptsOpen(pane) >= maxConfinedPrompts {
		return // others in the sandbox can type there too
	}
	if lead := s.agents.lead(pane); lead != "" {
		s.notePrompt(0, pane, typedPrompt{at: s.agentClock.Now(), byUser: true}, false)
	}
}

func (s *Service) findConversation(c domain.Conversation) (res domain.Result) {
	pane := s.place.of(talk{c.Kind, c.ID})
	for _, w := range s.server.Windows() {
		if pane == 0 && w.Agent.Kind == c.Kind && s.life.hasChild(w.Pane, c.ID) {
			pane = w.Pane
		}
		if pane != 0 && w.Pane == pane {
			res.Windows = append(res.Windows, w)
		}
	}
	return res
}

func (s *Service) describeAgent(c domain.DescribeAgent, from heard.Sandbox) error {
	sess, ok := s.server.SessionForPane(c.Pane)
	if !ok {
		return errWindowGone
	}
	if w, _ := sess.WindowForPane(c.Pane); !w.Agent.Active() {
		return errNoAgentHere
	}
	if sess.DescribeAgent(c.Pane, heard.From(from, c.Text)) {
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
	// Focus first: attaching marks the focused window seen, which must not be
	// one the user never asked for.
	if sess.Focus(window) {
		s.markDirty(sess.ID())
	}
	if cur, ok := s.clients.session(client); !ok || cur != sess {
		return s.attach(client, sess)
	}
	return nil
}
