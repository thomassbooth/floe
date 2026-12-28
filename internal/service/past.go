package service

import (
	"cmp"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

const (
	// awayAfter is how long the user has to do nothing to count as away.
	awayAfter = 10 * time.Minute
	// pastKept is how much is kept at least, for a user who was not away.
	pastKept = time.Hour
	// awayKept is how long it still matters that the user was away.
	awayKept = 12 * time.Hour
	// maxSpans bounds what is kept of an agent that keeps changing.
	maxSpans = 500
)

// pastService remembers what agents did since the user was last away. It is
// gone when the server ends.
type pastService struct {
	now    func() time.Time
	agents map[domain.PaneID]*domain.PastAgent
	// acted is when the user last did something here, and from and to are the
	// last time that took long.
	acted    time.Time
	from, to time.Time
}

func newPastService(now func() time.Time) *pastService {
	return &pastService{now: now, agents: make(map[domain.PaneID]*domain.PastAgent), acted: now()}
}

// did reports whether that ends a time in which the user was away and agents did
// something.
func (p *pastService) did() bool {
	now := p.now()
	last := p.acted
	p.acted = now
	if now.Sub(last) < awayAfter {
		return false
	}
	p.from, p.to = last, now
	for _, a := range p.agents {
		if a.Spans[len(a.Spans)-1].At.After(last) {
			return true
		}
	}
	return false
}

// userDid reports whether only a user sends such a command. A client also attaches
// when it connects again by itself.
func userDid(cmd domain.Command) bool {
	switch cmd.(type) {
	case domain.SetArea, domain.IdentifyClient, domain.AttachSession, domain.TerminalFocus, domain.FollowSteps, domain.PastAgents:
		return false
	}
	return true
}

// changed takes the list of all agents after any of them changed.
func (p *pastService) changed(list []domain.WindowInfo) {
	now := p.now()
	here := make(map[domain.PaneID]bool, len(list))
	for _, w := range list {
		here[w.Pane] = true
		a := p.agents[w.Pane]
		if a == nil {
			a = &domain.PastAgent{}
			p.agents[w.Pane] = a
		}
		a.WindowInfo = w
		did := w.Agent.ForUser()
		add(a, domain.AgentSpan{At: now, State: did.State, Failed: did.Failed, Message: did.Message})
	}
	for pane, a := range p.agents {
		if !here[pane] {
			add(a, domain.AgentSpan{At: now})
		}
	}
	p.trim(now)
}

func add(a *domain.PastAgent, s domain.AgentSpan) {
	if n := len(a.Spans); n > 0 {
		last := a.Spans[n-1]
		if last.State == s.State && last.Failed == s.Failed && last.Message == s.Message {
			return
		}
	}
	a.Spans = append(a.Spans, s)
}

// trim drops what was over before the user was last away.
func (p *pastService) trim(now time.Time) {
	if now.Sub(p.to) > awayKept {
		p.from, p.to = time.Time{}, time.Time{}
	}
	since := p.acted
	if now.Sub(p.acted) < awayAfter && !p.from.IsZero() {
		since = p.from
	}
	if kept := now.Add(-pastKept); kept.Before(since) {
		since = kept
	}
	for pane, a := range p.agents {
		over := 0
		for over < len(a.Spans)-1 && !a.Spans[over+1].At.After(since) {
			over++
		}
		over = max(over, len(a.Spans)-maxSpans)
		a.Spans = slices.Delete(a.Spans, 0, over)
		if len(a.Spans) == 1 && a.Spans[0].State == domain.AgentNone && !a.Spans[0].At.After(since) {
			delete(p.agents, pane)
		}
	}
}

// tell never shares its result, as it goes to a client.
func (p *pastService) tell() *domain.AgentPast {
	now := p.now()
	p.trim(now)
	past := &domain.AgentPast{From: p.from, To: p.to}
	if now.Sub(p.acted) >= awayAfter {
		past.From, past.To = p.acted, time.Time{}
	}
	for _, a := range p.agents {
		past.Agents = append(past.Agents, domain.PastAgent{WindowInfo: a.WindowInfo, Spans: slices.Clone(a.Spans)})
	}
	slices.SortFunc(past.Agents, func(a, b domain.PastAgent) int {
		return cmp.Or(cmp.Compare(a.Session, b.Session), cmp.Compare(a.Window, b.Window), cmp.Compare(a.Pane, b.Pane))
	})
	return past
}
