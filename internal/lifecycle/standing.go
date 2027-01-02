package lifecycle

import (
	"errors"
	"fmt"
	"slices"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/observed"
)

// Standing returns how it stands with every agent that runs, for another lifecycle to go
// on from, and how many agents there have been.
func (l *Lifecycle) Standing() (agents []observed.Standing, made int) {
	for _, id := range l.agents.Live() {
		agents = append(agents, l.standing(id))
	}
	return agents, l.whose.made
}

func (l *Lifecycle) standing(id agent.ID) observed.Standing {
	r, t, p := l.whose.runs[id], l.turns[id], l.prompts[id]
	a, _ := l.agents.Agent(id)
	who := l.Origin(id)
	who.Child = r.child.child
	s := observed.Standing{
		Agent: id, Execution: r.id.Number, Name: a.Name, Inside: r.inside, Who: who,
		Lead: r.child.lead, Details: l.details[id], Tells: observed.Tells(r.reports),
		Turn: observed.StandingTurn{
			Number: t.last, State: a.Execution.Turn.State, Failure: a.Execution.Turn.Failure,
			Name: t.name, Conversation: t.conversation, Lively: t.lively, Ended: t.ended, Waits: t.waits,
		},
		Answered: t.answered, Said: t.said,
		Prompt: observed.LastPrompt{Text: p.text, Conversation: p.conversation, At: p.at}, Made: t.made,
	}
	if r.isChild() {
		s.Parent = l.whose.answersFor(r).id.Agent // who started it may be gone
	}
	for _, c := range t.tools {
		s.Tools = append(s.Tools, observed.OpenTool{ID: c.id, Call: c.call, Tool: c.tool, Marks: slices.Clone(c.marks), Began: c.began})
	}
	for _, k := range t.asks {
		inTurn := slices.ContainsFunc(a.Execution.Requests, func(q agent.Request) bool { return q.ID == k.id && q.Turn != 0 })
		s.Requests = append(s.Requests, observed.OpenRequest{ID: k.id, Asked: k.what, At: k.at, Seen: k.seen, InTurn: inTurn})
	}
	return s
}

// GoOn has a new lifecycle go on from where another stood, with the same IDs. After an
// error it is not to be used.
//
// What happened in between may have gone unheard. So an agent counts as one that may not
// say when the turn that it is in ends, nor when what it asked is answered, and its
// screen tells as well.
func (l *Lifecycle) GoOn(agents []observed.Standing, made int) error {
	s := &step{Lifecycle: l}
	// What an agent runs inside has to be there first, and can have come later.
	for left := agents; len(left) > 0; {
		var later []observed.Standing
		for _, a := range left {
			if in := a.Inside.Execution.Agent; in != "" && l.whose.runs[in] == nil {
				later = append(later, a)
				continue
			}
			if err := s.goOn(a); err != nil {
				return fmt.Errorf("agent %s: %w", a.Agent, err)
			}
		}
		if len(later) == len(left) {
			return errors.New("some agents run inside one that is not there")
		}
		left = later
	}
	for _, a := range agents {
		if a.Lead != "" && (l.whose.runs[a.Lead] == nil || l.whose.runs[a.Parent] == nil) {
			return fmt.Errorf("agent %s is a child of one that is not there", a.Agent)
		}
	}
	l.whose.made = made
	return nil
}

func (s *step) goOn(a observed.Standing) error {
	r := &run{
		id: agent.ExecutionID{Agent: a.Agent, Number: a.Execution}, window: a.Who.Window, harness: a.Who.Harness,
		inside: a.Inside, reports: Reports(a.Tells), worked: a.Turn.Number > 0,
	}
	if a.Lead != "" {
		r.child, r.parent = childKey{lead: a.Lead, child: a.Who.Child}, a.Parent
	}
	if err := s.apply(agent.AgentStarted{Execution: r.id, Name: a.Name, Harness: r.harness, Inside: r.inside}); err != nil {
		return err
	}
	t := newTurnTracker()
	s.turns[a.Agent], s.announced[a.Agent] = t, &announcements{}
	r.came = s.agents.Came(r.id.Agent)
	s.whose.started(r)
	if !r.isChild() {
		s.whose.learn(r, a.Who)
	}
	if a.Details != (observed.Details{}) {
		s.details[a.Agent] = a.Details
	}
	if a.Prompt.Text != "" {
		s.prompts[a.Agent] = prompt{text: a.Prompt.Text, conversation: a.Prompt.Conversation, at: a.Prompt.At}
	}
	if err := s.goOnTurn(r, a.Turn); err != nil {
		return err
	}
	for _, c := range a.Tools {
		if err := s.apply(agent.ToolStarted{Turn: s.turn(r), Call: agent.ToolCall{ID: c.ID, Tool: c.Tool}}); err != nil {
			return err
		}
		t.tools = append(t.tools, &toolCall{call: c.Call, id: c.ID, tool: c.Tool, marks: c.Marks, began: c.Began})
	}
	for _, q := range a.Requests {
		k, turn := &ask{id: q.ID, what: q.Asked, at: q.At, seen: q.Seen}, 0
		if q.InTurn {
			turn = t.last
		}
		if err := s.apply(requestIn(r, k, turn)); err != nil {
			return err
		}
		t.asks = append(t.asks, k)
	}
	t.answered, t.said, t.made = a.Answered, a.Said, a.Made
	r.reports.EndsUnsaid = r.reports.EndsUnsaid || t.active
	r.reports.AnswersUnsaid = r.reports.AnswersUnsaid || len(t.asks) > 0
	return nil
}

func (s *step) goOnTurn(r *run, was observed.StandingTurn) error {
	t := s.turns[r.id.Agent]
	if was.Number > 0 {
		id := agent.TurnID{Execution: r.id, Number: was.Number}
		s.at = was.Lively
		if err := s.apply(agent.TurnStarted{Turn: id}); err != nil {
			return err
		}
		t.live(observed.Observation{Who: observed.Origin{Conversation: was.Conversation}, Turn: was.Name, At: was.Lively})
		if was.State != agent.Active {
			ev := turnEnd(id, was.State, was.Failure)
			if ev == nil {
				return ErrInvalid
			}
			s.at = was.Ended
			if err := s.apply(ev); err != nil {
				return err
			}
		}
	}
	t.ended, t.waits = was.Ended, was.Waits
	return nil
}
