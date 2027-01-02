package service

import (
	"maps"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// promptTurnService finds the turn that a prompt started, for whoever waits for
// it, and tells when that is over. It goes by when things happened, as what an
// agent says can come seconds late, and in any order.
type promptTurnService struct {
	server  *domain.Server
	clients *clientService
	life    *lifecycle.Lifecycle
	now     func() time.Time
	after   func(time.Duration) <-chan time.Time
	// logs are of all agents that had a turn, as what went on before a prompt is typed
	// can tell what is about something else.
	logs    map[agent.ID]*promptLog
	prompts []*followedPrompt
	timer   <-chan time.Time
	timerAt time.Time
	source  func(domain.PaneID) heard.Sandbox
}

type followedPrompt struct {
	*typedPrompt
	client domain.ClientID
	pane   domain.PaneID
	agent  agent.ID
	// from is the sandbox that the agent was last known in, which is forgotten of its window
	// once it has exited.
	from heard.Sandbox
	// told is what the client was last told.
	told domain.PromptFollowed
}

func newPromptTurnService(server *domain.Server, clients *clientService, life *lifecycle.Lifecycle, now func() time.Time, after func(time.Duration) <-chan time.Time) *promptTurnService {
	return &promptTurnService{source: func(domain.PaneID) heard.Sandbox { return heard.Nowhere }, server: server, clients: clients, life: life, now: now, after: after, logs: make(map[agent.ID]*promptLog)}
}

// typed notes what was typed into an agent, by whomever.
func (s *promptTurnService) typed(lead agent.ID, p typedPrompt) *typedPrompt {
	l := s.log(lead)
	p.heard = s.life.LastTaken(lead)
	l.typed = append(l.typed, &p)
	return &p
}

func (s *promptTurnService) log(lead agent.ID) *promptLog {
	if s.logs[lead] == nil {
		l := &promptLog{children: make(map[agent.ID]*promptChild)}
		if a, _ := s.life.Agent(lead); a.Execution.Turn.State == agent.Active {
			l.turn(agent.TurnID{Execution: a.Execution.ID, Number: a.Execution.Turn.Number})
		}
		s.logs[lead] = l
	}
	return s.logs[lead]
}

func (s *promptTurnService) follow(client domain.ClientID, pane domain.PaneID, lead agent.ID, p *typedPrompt) {
	s.prompts = append(s.prompts, &followedPrompt{typedPrompt: p, client: client, pane: pane, agent: lead, from: s.source(pane), told: domain.PromptFollowed{Pane: pane}})
}

func (s *promptTurnService) take(happened []lifecycle.Happening) {
	for _, h := range happened {
		if h.Child == "" && s.life.Reports(h.Agent).Events {
			s.log(h.Agent)
		}
		for lead, l := range s.logs {
			if h.Agent == lead || h.Child != "" && s.below(h.Parent, lead, l) {
				l.take(h, s.life.Details(h.Agent).Background, s.now())
			}
		}
	}
}

// below reports whether a subagent of parent is one of lead's, at any depth.
func (s *promptTurnService) below(parent, lead agent.ID, l *promptLog) bool {
	return parent == lead || l.children[parent] != nil || slices.Contains(s.life.Children(lead), parent)
}

// refresh tells clients what became of their prompts, by what the windows show
// now. What the turn left running counts as part of the work.
func (s *promptTurnService) refresh() {
	now := s.now()
	for lead, l := range s.logs {
		if len(l.typed) == 0 {
			continue
		}
		l.match(s.life.Taken(lead), s.life.TellsPrompts(lead))
	}
	kept := s.prompts[:0]
	for _, p := range s.prompts {
		sess, ok := s.server.SessionForPane(p.pane)
		if !ok {
			continue // which the client hears as well
		}
		w, _ := sess.WindowForPane(p.pane)
		out := s.logs[p.agent].outcome(p.typedPrompt, now)
		if !out.at.IsZero() {
			s.wake(out.at)
		}
		if from := s.source(p.pane); from != heard.Nowhere {
			p.from = from
		}
		next := out.told(p.pane, p.from, w.Agent)
		if next.Started != p.told.Started || next.Over {
			p.told = next
			s.clients.send(p.client, next)
		}
		if !next.Over {
			kept = append(kept, p)
		}
	}
	clear(s.prompts[len(kept):])
	s.prompts = kept
	for lead, l := range s.logs {
		followed := func(t *typedPrompt) bool {
			return slices.ContainsFunc(s.prompts, func(p *followedPrompt) bool { return p.typedPrompt == t })
		}
		l.tidy(followed, now)
		maps.DeleteFunc(l.children, func(id agent.ID, _ *promptChild) bool {
			_, known := s.life.Agent(id)
			return !known
		})
		if _, known := s.life.Agent(lead); !known && !slices.ContainsFunc(l.typed, followed) {
			delete(s.logs, lead)
		}
	}
}

// told puts it as the client hears it, with what the window shows of the agent. from is the
// sandbox that its words may come from.
func (o promptOutcome) told(pane domain.PaneID, from heard.Sandbox, shown domain.Agent) domain.PromptFollowed {
	out := domain.PromptFollowed{Pane: pane, Started: o.started, Agent: shown}
	stopped := !shown.Active() || shown.State == domain.AgentBlocked || shown.State == domain.AgentQuiet
	switch {
	case !o.over:
		out.Over = stopped
		return out
	case o.last == nil:
		out.Over, out.Unsure = stopped || shown.State == domain.AgentIdle, true
		return out
	}
	// While only others' work goes on it waits for that too, unless the agent turns to it.
	out.Over = stopped || o.later && !o.unsure || shown.State == domain.AgentIdle
	out.Said = heard.From(from, o.said)
	// Without a word of its answer, the screen may show another's.
	out.Unsure = o.unsure || o.later && o.said == ""
	if o.later || stopped && (o.last.completed || o.last.failed) {
		// What the agent does now is no part of this.
		out.Agent.State, out.Agent.Question = domain.AgentIdle, heard.Heard[*domain.Question]{}
		out.Agent.Failed, out.Agent.Failure = o.last.failed, failureKinds[o.last.failure.Kind]
		out.Agent.Message, out.Agent.Resets = heard.From(from, o.last.failure.Why), o.last.failure.Resets
	}
	return out
}

func (s *promptTurnService) wake(at time.Time) {
	if s.timer == nil || at.Before(s.timerAt) {
		s.timer, s.timerAt = s.after(at.Sub(s.now())), at
	}
}

func (s *promptTurnService) due() <-chan time.Time { return s.timer }

// tick leaves it to the next refresh to look.
func (s *promptTurnService) tick() { s.timer = nil }

func (s *promptTurnService) unfollow(client domain.ClientID) {
	kept := s.prompts[:0]
	for _, p := range s.prompts {
		if p.client != client {
			kept = append(kept, p)
		}
	}
	clear(s.prompts[len(kept):])
	s.prompts = kept
}
