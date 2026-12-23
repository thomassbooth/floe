package service

import (
	"errors"
	"fmt"
	"time"

	"github.com/thomassbooth/floe/internal/agentdialog"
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
	activity *activityService
	now      func() time.Time
	after    func(time.Duration) <-chan time.Time
	open     map[domain.PaneID]*answering
	timer    <-chan time.Time
	timerAt  time.Time
}

type answering struct {
	kind string
	// call is the tool call that asks.
	call  string
	plan  agentdialog.Plan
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

func newAnswerService(server *domain.Server, host PaneHost, agents *agentService, activity *activityService, now func() time.Time, after func(time.Duration) <-chan time.Time) *answerService {
	return &answerService{
		server: server, host: host, agents: agents, activity: activity,
		now: now, after: after, open: make(map[domain.PaneID]*answering),
	}
}

// start begins an answer; reply gets the result, maybe later. It returns the
// session whose window changed, if one did.
func (s *answerService) start(c domain.AnswerAgent, reply func(domain.Result)) *domain.Session {
	fail := func(err error) *domain.Session {
		reply(domain.Result{Err: err})
		return nil
	}
	sess, ok := s.server.SessionForPane(c.Pane)
	if !ok {
		return fail(errWindowGone)
	}
	if s.open[c.Pane] != nil {
		return fail(errAnswering)
	}
	w, _ := sess.WindowForPane(c.Pane)
	q := w.Agent.Question
	if q == nil || q.ID != c.Question {
		return fail(domain.ErrQuestionGone)
	}
	if err := q.Check(c.Answers); err != nil {
		return fail(err)
	}
	driver, ok := s.agents.driver(c.Pane)
	if !ok {
		return fail(domain.ErrQuestionGone)
	}
	_, call := s.agents.question(c.Pane)
	now := s.now()
	s.open[c.Pane] = &answering{
		kind: w.Agent.Kind, call: call, plan: driver.Plan(q, c.Answers), reply: reply,
		begun: now, deadline: now.Add(answerStart),
	}
	return s.advance(c.Pane)
}

// advance types the next key of the pane's answer if its window is ready for
// it. It returns the session whose window changed, if one did.
func (s *answerService) advance(pane domain.PaneID) *domain.Session {
	a := s.open[pane]
	if a == nil {
		return nil
	}
	d, version, shown := s.host.Dialog(pane, a.kind)
	asked := s.agents.hasCall(pane, a.call)
	if a.submitted {
		if !asked || !shown || !a.plan.Shows(d) {
			return s.finish(pane, nil)
		}
		return s.expire(pane, a, errStillAsked)
	}
	switch last := s.activity.keyed[pane]; {
	case !asked:
		return s.finish(pane, domain.ErrQuestionGone)
	case !last.IsZero() && last.After(a.begun.Add(-typingQuiet)):
		return s.finish(pane, errTyping)
	}
	if atPrompt, _ := s.host.AtPrompt(pane); atPrompt {
		return s.finish(pane, errNoAgentRunning)
	}
	if !shown {
		a.steady = nil
		return s.expire(pane, a, agentdialog.ErrOtherScreen)
	}
	if !d.Equal(a.steady) {
		a.steady, a.steadyAt = &d, s.now()
	}
	if a.done != nil {
		if !a.done(d) {
			return s.expire(pane, a, errNoEffect)
		}
		a.done = nil
	}
	step, err := a.plan.Next(d)
	switch {
	case errors.Is(err, agentdialog.ErrOtherScreen):
		return s.expire(pane, a, err)
	case err != nil:
		return s.finish(pane, err)
	}
	if settled := a.steadyAt.Add(answerSettle); s.now().Before(settled) {
		s.wake(settled)
		return s.expire(pane, a, agentdialog.ErrOtherScreen)
	}
	if !s.host.TypeAt(pane, version, step.Key, step.Text) {
		// The screen has changed since, which brings advance back.
		return s.expire(pane, a, agentdialog.ErrOtherScreen)
	}
	s.activity.typed(pane)
	a.typed, a.done, a.submitted = true, step.Done, step.Final
	a.deadline = s.now().Add(answerStep)
	s.wake(a.deadline)
	return nil
}

// expire fails the answer once its deadline has passed.
func (s *answerService) expire(pane domain.PaneID, a *answering, err error) *domain.Session {
	if s.now().Before(a.deadline) {
		s.wake(a.deadline)
		return nil
	}
	return s.finish(pane, err)
}

func (s *answerService) finish(pane domain.PaneID, err error) *domain.Session {
	a := s.open[pane]
	delete(s.open, pane)
	if err != nil {
		if a.typed && !a.submitted {
			err = fmt.Errorf("%w; the answer is only partly filled in, and was not submitted", err)
		}
		a.reply(domain.Result{Err: err})
		return nil
	}
	a.reply(domain.Result{})
	if sess, changed := s.agents.answered(pane, a.call); changed {
		return sess
	}
	return nil
}

func (s *answerService) due() <-chan time.Time { return s.timer }

func (s *answerService) wake(at time.Time) {
	if s.timer == nil || at.Before(s.timerAt) {
		s.timer, s.timerAt = s.after(at.Sub(s.now())), at
	}
}

// tick looks at every open answer again, returning the sessions whose windows
// changed.
func (s *answerService) tick() []*domain.Session {
	s.timer = nil
	var changed []*domain.Session
	for pane := range s.open {
		if sess := s.advance(pane); sess != nil {
			changed = append(changed, sess)
		}
	}
	return changed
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
