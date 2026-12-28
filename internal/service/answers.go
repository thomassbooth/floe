package service

import (
	"errors"
	"fmt"
	"time"

	"github.com/thomassbooth/floe/internal/agentscreen"
	"github.com/thomassbooth/floe/internal/domain"
)

const (
	// answerSettle is how long a dialog has to look the same before floe types
	// into it, so a program that is just turning to another one, or still
	// drawing it, gets to finish.
	answerSettle = 100 * time.Millisecond
	// answerStart and answerStep bound the wait for the question to show and
	// for each thing typed to take effect. answerStep leaves room for a busy
	// machine, as giving up halfway leaves the rest to a person.
	answerStart = time.Second
	answerStep  = 3 * time.Second
	// typingQuiet is how recent a key counts as someone typing in the window.
	typingQuiet = time.Second
)

var (
	errAnswering  = errors.New("the question is being answered already")
	errTyping     = errors.New("someone is typing in the window")
	errNoEffect   = errors.New("the agent did not take the answer")
	errStillAsked = errors.New("the answer was typed, but the agent still shows the question")
)

// answerService types answers into agents' dialogs. It never waits: each key
// goes out when a change of the screen, or a timer, finds that the window shows
// exactly what the last one should have led to.
type answerService struct {
	server   *domain.Server
	host     PaneHost
	agents   *agentService
	replies  *replyService
	activity *activityService
	now      func() time.Time
	after    func(time.Duration) <-chan time.Time
	open     map[domain.PaneID]*answering
	timer    <-chan time.Time
	timerAt  time.Time
	// answered is told of each answer that an agent gave and that the asking agent took.
	answered func(c domain.AnswerAgent, q *domain.Question)
}

type answering struct {
	// call is the tool call that asks.
	call  string
	plan  agentscreen.Plan
	reply func(domain.Result)
	begun time.Time
	// deadline ends it, with a reason that depends on how far it got.
	deadline time.Time
	// typed is set once anything went to the window; done waits for the last
	// thing typed, and submitted means that was the end of the answer.
	typed     bool
	done      func(domain.Dialog) bool
	submitted bool
	// steady is the dialog last seen, unchanged since steadyAt.
	steady   *domain.Dialog
	steadyAt time.Time
}

func newAnswerService(server *domain.Server, host PaneHost, agents *agentService, replies *replyService, activity *activityService, now func() time.Time, after func(time.Duration) <-chan time.Time) *answerService {
	return &answerService{
		server: server, host: host, agents: agents, replies: replies, activity: activity,
		now: now, after: after, open: make(map[domain.PaneID]*answering),
	}
}

// start begins an answer, by the request's ID where that can be done and else by
// typing it; reply gets the result, maybe later.
func (s *answerService) start(c domain.AnswerAgent, reply func(domain.Result)) {
	fail := func(err error) { reply(domain.Result{Err: err}) }
	sess, ok := s.server.SessionForPane(c.Pane)
	if !ok {
		fail(errWindowGone)
		return
	}
	if s.open[c.Pane] != nil || s.replies.open[c.Pane] != nil {
		fail(errAnswering)
		return
	}
	w, _ := sess.WindowForPane(c.Pane)
	q := w.Agent.Question
	if q == nil || q.ID != c.Question {
		fail(domain.ErrQuestionGone)
		return
	}
	if s.agents.asked(c.Pane) != askedChoice && runsAgent(s.server, c.From) {
		fail(domain.ErrOnlyUser)
		return
	}
	if err := q.Check(c.Answers); err != nil {
		fail(err)
		return
	}
	if s.answered != nil && runsAgent(s.server, c.From) {
		taken := reply
		reply = func(r domain.Result) {
			if r.Err == nil {
				s.answered(c, q)
			}
			taken(r)
		}
	}
	if r := s.agents.request(c.Pane); r != nil {
		if r.question.ID != c.Question {
			fail(domain.ErrQuestionGone)
			return
		}
		// Whatever they have filled in would be lost.
		if s.typing(c.Pane, s.now()) {
			fail(errTyping)
			return
		}
		s.replies.start(c.Pane, r, c.Answers, reply)
		return
	}
	driver, ok := s.agents.driver(c.Pane)
	if !ok {
		fail(domain.ErrQuestionGone)
		return
	}
	_, call := s.agents.question(c.Pane)
	now := s.now()
	s.open[c.Pane] = &answering{
		call: call, plan: driver.Plan(q, c.Answers), reply: reply,
		begun: now, deadline: now.Add(answerStart),
	}
	s.advance(c.Pane)
}

// runsAgent reports whether an agent runs in the pane, so that what comes from
// there is the agent's doing and not the user's.
func runsAgent(server *domain.Server, pane domain.PaneID) bool {
	sess, ok := server.SessionForPane(pane)
	if !ok {
		return false
	}
	w, _ := sess.WindowForPane(pane)
	return w.Agent.State != domain.AgentNone
}

// typing reports whether anyone typed in the pane since shortly before a time.
func (s *answerService) typing(pane domain.PaneID, since time.Time) bool {
	last := s.activity.keyed[pane]
	return !last.IsZero() && last.After(since.Add(-typingQuiet))
}

// advance types the next key of the pane's answer if its window is ready for
// it.
func (s *answerService) advance(pane domain.PaneID) {
	a := s.open[pane]
	if a == nil {
		return
	}
	d, version, shown := s.host.Dialog(pane)
	asked := s.agents.hasCall(pane, a.call)
	if a.submitted {
		if !asked || !shown || !a.plan.Shows(d) {
			s.finish(pane, nil)
			return
		}
		s.expire(pane, a, errStillAsked)
		return
	}
	switch {
	case !asked:
		s.finish(pane, domain.ErrQuestionGone)
		return
	case s.typing(pane, a.begun):
		s.finish(pane, errTyping)
		return
	}
	if atPrompt, _ := s.host.AtPrompt(pane); atPrompt {
		s.finish(pane, errNoAgentRunning)
		return
	}
	if !shown {
		a.steady = nil
		s.expire(pane, a, agentscreen.ErrOtherScreen)
		return
	}
	if !d.Equal(a.steady) {
		a.steady, a.steadyAt = &d, s.now()
	}
	if a.done != nil {
		if !a.done(d) {
			s.expire(pane, a, errNoEffect)
			return
		}
		a.done = nil
	}
	step, err := a.plan.Next(d)
	switch {
	case errors.Is(err, agentscreen.ErrOtherScreen):
		s.expire(pane, a, err)
		return
	case err != nil:
		s.finish(pane, err)
		return
	}
	if settled := a.steadyAt.Add(answerSettle); s.now().Before(settled) {
		s.wake(settled)
		s.expire(pane, a, agentscreen.ErrOtherScreen)
		return
	}
	if _, call := s.agents.question(pane); !a.typed && call != a.call {
		// A call has come since whose dialog can look the same.
		s.expire(pane, a, agentscreen.ErrOtherScreen)
		return
	}
	if !s.host.TypeAt(pane, version, step.Key, step.Text) {
		// The screen has changed since, which brings advance back.
		s.expire(pane, a, agentscreen.ErrOtherScreen)
		return
	}
	s.activity.typed(pane)
	a.typed, a.done, a.submitted = true, step.Done, step.Final
	a.deadline = s.now().Add(answerStep)
	s.wake(a.deadline)
}

// expire fails the answer once its deadline has passed.
func (s *answerService) expire(pane domain.PaneID, a *answering, err error) {
	if s.now().Before(a.deadline) {
		s.wake(a.deadline)
		return
	}
	s.finish(pane, err)
}

func (s *answerService) finish(pane domain.PaneID, err error) {
	a := s.open[pane]
	delete(s.open, pane)
	if err != nil {
		if a.typed && !a.submitted {
			err = fmt.Errorf("%w; the answer is only partly filled in, and was not submitted", err)
		}
		a.reply(domain.Result{Err: err})
		return
	}
	s.agents.answered(pane, a.call)
	a.reply(domain.Result{})
}

func (s *answerService) due() <-chan time.Time { return s.timer }

func (s *answerService) wake(at time.Time) {
	if s.timer == nil || at.Before(s.timerAt) {
		s.timer, s.timerAt = s.after(at.Sub(s.now())), at
	}
}

// tick looks at every open answer again.
func (s *answerService) tick() {
	s.timer = nil
	for pane := range s.open {
		s.advance(pane)
	}
}

func (s *answerService) forget(pane domain.PaneID) {
	if s.open[pane] != nil {
		s.finish(pane, errWindowGone)
	}
}

// stop answers whoever still waits when the server ends.
func (s *answerService) stop() {
	for pane := range s.open {
		s.finish(pane, errStopped)
	}
}
