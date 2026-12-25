package service

import (
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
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
	prompts []*followedPrompt
	timer   <-chan time.Time
	timerAt time.Time
}

type followedPrompt struct {
	client domain.ClientID
	pane   domain.PaneID
	agent  agent.ID
	typed  time.Time
	// during is the turn that went on when the prompt was typed, as far as is
	// known, or zero. It may take the prompt in, or hold it up until it is over.
	during agent.TurnID
	// held is until when the prompt may yet start a turn of its own once that is
	// over, or zero while it is not.
	held time.Time
	// turn is the one that has the prompt, once known, and over whether it ended.
	turn agent.TurnID
	over bool
	// said is the last thing the agent said in that turn or, woken by what its
	// subagents found, in one after it.
	said string
	// told is what the client was last told.
	told domain.PromptFollowed
}

// heldGrace is how long an agent has to start on a prompt that waited for the end
// of a turn, with its hook, before that turn must have taken it in.
const heldGrace = 2 * time.Second

func newPromptTurnService(server *domain.Server, clients *clientService, life *lifecycle.Lifecycle, now func() time.Time, after func(time.Duration) <-chan time.Time) *promptTurnService {
	return &promptTurnService{server: server, clients: clients, life: life, now: now, after: after}
}

func (s *promptTurnService) follow(client domain.ClientID, pane domain.PaneID, lead agent.ID, typed time.Time) {
	p := &followedPrompt{client: client, pane: pane, agent: lead, typed: typed, told: domain.PromptFollowed{Pane: pane}}
	if a, _ := s.life.Agent(lead); a.Execution.Turn.State == agent.Active {
		p.during = agent.TurnID{Execution: a.Execution.ID, Number: a.Execution.Turn.Number}
	}
	s.prompts = append(s.prompts, p)
}

func (s *promptTurnService) take(happened []lifecycle.Happening) {
	for _, h := range happened {
		for _, p := range s.prompts {
			if h.Agent == p.agent {
				p.take(h, s.now())
			}
		}
	}
}

func (p *followedPrompt) take(h lifecycle.Happening, now time.Time) {
	before := h.At.Before(p.typed)
	switch ev := h.Event.(type) {
	case agent.TurnStarted:
		switch {
		case p.turn != agent.TurnID{}:
		case before:
			p.during, p.held = ev.Turn, time.Time{}
		default:
			p.turn, p.said = ev.Turn, ""
		}
	case agent.TurnCompleted:
		p.ended(ev.Turn, h.Said, before, now)
	// What was said before a turn was cut short is no answer.
	case agent.TurnFailed:
		p.ended(ev.Turn, "", before, now)
	case agent.TurnInterrupted:
		p.ended(ev.Turn, "", before, now)
	case agent.TurnOver:
		p.ended(ev.Turn, "", before, now)
	}
}

func (p *followedPrompt) ended(turn agent.TurnID, said string, before bool, now time.Time) {
	switch {
	case turn == p.turn:
		p.over = true
	case p.turn != agent.TurnID{}:
		if turn.Execution != p.turn.Execution || turn.Number < p.turn.Number {
			return
		}
	case turn != p.during:
		return
	case before:
		p.during = agent.TurnID{} // the prompt was typed after it
		return
	case p.held.IsZero():
		p.held = now.Add(heldGrace)
	}
	if said != "" {
		p.said = domain.CleanAnswer(said)
	}
}

// refresh tells clients what became of their prompts, by what the windows show
// now. What the turn left running counts as part of the work.
func (s *promptTurnService) refresh() {
	now := s.now()
	kept := s.prompts[:0]
	for _, p := range s.prompts {
		sess, ok := s.server.SessionForPane(p.pane)
		if !ok {
			continue // which the client hears as well
		}
		if !p.held.IsZero() && p.turn == (agent.TurnID{}) {
			if now.Before(p.held) {
				s.wake(p.held)
			} else {
				p.turn, p.over = p.during, true
			}
		}
		w, _ := sess.WindowForPane(p.pane)
		next := domain.PromptFollowed{
			Pane:    p.pane,
			Started: p.turn != agent.TurnID{} || p.during != agent.TurnID{},
			Over:    !w.Agent.Active() || w.Agent.State == domain.AgentBlocked || w.Agent.State == domain.AgentQuiet || p.over && w.Agent.State == domain.AgentIdle,
		}
		if next.Started != p.told.Started || next.Over {
			p.told = next
			next.Agent = w.Agent
			if next.Over {
				next.Said = p.said
			}
			s.clients.send(p.client, next)
		}
		if !next.Over {
			kept = append(kept, p)
		}
	}
	clear(s.prompts[len(kept):])
	s.prompts = kept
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
