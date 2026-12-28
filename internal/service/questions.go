package service

import (
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/agentscreen"
	"github.com/thomassbooth/floe/internal/domain"
)

// questionGrace is how long floe has to read what an agent asks, before that is the
// user's to answer in its window. A dialog takes a moment to show.
const questionGrace = 2 * time.Second

// questionService has what agents ask about their tasks go to the agents that lead them,
// and says which of those still have to be told. It keeps nothing that is needed to find a
// question again: whose it is follows anew from what the windows show, in every round.
type questionService struct {
	server *domain.Server
	agents *agentService
	jobs   *domain.Jobs
	now    func() time.Time
	wake   func(time.Time)
	// changed takes the sessions whose windows did.
	changed func(domain.SessionID)

	// with has the leader that the question in each pane is with.
	with map[domain.PaneID]domain.PaneID
	told map[domain.PaneID]toldQuestion
	// unread is since when an agent asks what floe has yet to read, and away since when a
	// leader's pane shows no agent.
	unread, away map[domain.PaneID]time.Time
}

// toldQuestion is one that a leader knows of, as long as it is in the same conversation.
type toldQuestion struct {
	id     string
	leader domain.PaneID
	by     agentTurn
}

func newQuestionService(server *domain.Server, agents *agentService, jobs *domain.Jobs, now func() time.Time, wake func(time.Time)) *questionService {
	return &questionService{
		server: server, agents: agents, jobs: jobs, now: now, wake: wake,
		with: make(map[domain.PaneID]domain.PaneID), told: make(map[domain.PaneID]toldQuestion),
		unread: make(map[domain.PaneID]time.Time), away: make(map[domain.PaneID]time.Time),
	}
}

// route has each question be its leader's or the user's.
func (s *questionService) route() {
	with := make(map[domain.PaneID]domain.PaneID)
	for _, t := range s.jobs.InHand() {
		pane, leader := t.Agent.Pane, s.jobs.AsksWhom(t)
		if !leader.IsUser() && s.goesTo(leader.Pane, pane) {
			with[pane] = leader.Pane
		}
	}
	for pane := range s.with {
		if _, still := with[pane]; !still {
			s.mark(pane, false)
		}
	}
	for pane := range with {
		s.mark(pane, true)
	}
	s.with = with
}

func (s *questionService) mark(pane domain.PaneID, leader bool) {
	if sess, ok := s.server.SessionForPane(pane); ok && sess.AskLeader(pane, leader) {
		s.changed(sess.ID())
	}
}

// goesTo reports whether the agent in pane asks something that its leader is to answer.
func (s *questionService) goesTo(leader, pane domain.PaneID) bool {
	w, ok := s.server.WindowOfPane(pane)
	if !ok || w.Agent.State != domain.AgentBlocked {
		delete(s.unread, pane)
		return false
	}
	if !s.takes(leader, pane) {
		return false
	}
	switch s.agents.asked(pane) {
	case askedChoice:
		delete(s.unread, pane)
		return true
	case askedUnread:
		since, ok := s.unread[pane]
		if !ok {
			since = s.now()
			s.unread[pane] = since
		}
		if until := since.Add(questionGrace); s.now().Before(until) {
			s.wake(until)
			return true
		}
	}
	return false
}

// takes reports whether a leader can deal with a question, now or once it comes to rest.
// One that asks something itself can: the user is called for that, and then it goes on.
func (s *questionService) takes(leader, pane domain.PaneID) bool {
	w, ok := s.server.WindowOfPane(leader)
	if !ok {
		return false
	}
	if !w.Agent.Active() {
		// A new conversation can take an agent away for a moment.
		since, ok := s.away[leader]
		if !ok {
			since = s.now()
			s.away[leader] = since
		}
		until := since.Add(taskGrace)
		if !s.now().Before(until) {
			return false
		}
		s.wake(until)
		return true
	}
	delete(s.away, leader)
	switch {
	case w.Agent.Failed:
		// It may not have taken in what it was told.
		delete(s.told, pane)
		return false
	case w.Agent.State == domain.AgentQuiet:
		// floe types nothing into it, as it may be asking something.
		return s.knows(leader, pane)
	}
	return true
}

func (s *questionService) knows(leader, pane domain.PaneID) bool {
	told, ok := s.told[pane]
	w, _ := s.server.WindowOfPane(pane)
	return ok && told.leader == leader && w.Agent.Question != nil && w.Agent.Question.ID == told.id &&
		s.agents.turn(leader).follows(told.by)
}

// of returns the questions that are with a leader, or only those that it was not told of.
func (s *questionService) of(leader domain.PaneID, untold bool) []domain.Asked {
	var out []domain.Asked
	for _, t := range s.jobs.InHand() {
		pane := t.Agent.Pane
		if s.with[pane] != leader || untold && s.knows(leader, pane) {
			continue
		}
		// While floe has yet to read it there is nothing to tell.
		if w, ok := s.server.WindowOfPane(pane); ok && s.agents.asked(pane) == askedChoice {
			out = append(out, domain.Asked{Task: t, Question: w.Agent.Question})
		}
	}
	return out
}

func (s *questionService) tell(leader domain.PaneID, asked []domain.Asked) {
	for _, a := range asked {
		s.told[a.Task.Agent.Pane] = toldQuestion{id: a.Question.ID, leader: leader, by: s.agents.turn(leader)}
	}
}

func (s *questionService) forget(pane domain.PaneID) {
	delete(s.with, pane)
	delete(s.told, pane)
	delete(s.unread, pane)
	delete(s.away, pane)
}

// follows reports whether a turn is of the same agent and conversation as an earlier one.
func (t agentTurn) follows(earlier agentTurn) bool {
	return t.id.Execution.Agent == earlier.id.Execution.Agent &&
		(t.conversation == earlier.conversation || earlier.conversation == "")
}

type askedKind int

const (
	// askedUnsure may be a permission, or what floe cannot read.
	askedUnsure askedKind = iota
	// askedChoice is a question that can be answered from outside, and is no permission.
	askedChoice
	// askedUnread is no permission as far as is known, and floe may yet read it.
	askedUnread
)

// asked says what kind of thing the blocked agent in a pane asks. Agents may answer only
// what is an askedChoice.
func (a *agentService) asked(pane domain.PaneID) askedKind {
	s := a.shows[pane]
	w, ok := a.server.WindowOfPane(pane)
	if s == nil || !ok || w.Agent.State != domain.AgentBlocked {
		return askedUnsure
	}
	needs := a.life.life.TeamStatus(s.lead).Needs
	inputs := 0
	for _, n := range needs {
		switch n.Request.Kind {
		case agent.Permission:
			return askedUnsure
		case agent.Input:
			inputs++
		}
	}
	q := w.Agent.Question
	_, reads := agentscreen.DriverFor(s.seen.kind)
	switch {
	case len(needs) > 1 && inputs < len(needs), q != nil && q.Kind != domain.QuestionChoice:
		return askedUnsure
	case q != nil:
		return askedChoice
	case inputs > 0 || reads:
		return askedUnread
	}
	return askedUnsure
}
