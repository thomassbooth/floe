package service

import (
	"fmt"
	"log"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// compareService logs where what floe shows of an agent and what lifeService
// makes of it stay apart, to learn what the second still misses before it
// takes over. It is to go once that has happened.
type compareService struct {
	server *domain.Server
	agents *agentService
	life   *lifeService
	now    func() time.Time
	after  func(time.Duration) <-chan time.Time
	// panes are those that had an agent since the two last agreed on none.
	panes map[domain.PaneID]*comparison
	timer <-chan time.Time
}

// agentView is what both have to say of the agents in a pane.
type agentView struct {
	state     domain.AgentState
	subagents int
}

func (v agentView) String() string {
	if v.subagents == 0 {
		return v.state.String()
	}
	return fmt.Sprintf("%s (subagents: %d)", v.state, v.subagents)
}

type comparison struct {
	// heard is what lifeService heard last, and at when.
	heard lifecycle.Claim
	at    time.Time
	// shown and life are what they differ in, since when, and first when
	// apart if it was something else before. All are zero while they agree.
	shown, life  agentView
	since, first time.Time
	// logged is set once this was, and told once any was.
	logged, told bool
}

func (c *comparison) differs() bool { return !c.since.IsZero() }

// apartAfter leaves out what the two only hear of at different moments.
const apartAfter = time.Second

func newCompareService(server *domain.Server, agents *agentService, life *lifeService, now func() time.Time, after func(time.Duration) <-chan time.Time) *compareService {
	return &compareService{server: server, agents: agents, life: life, now: now, after: after, panes: make(map[domain.PaneID]*comparison)}
}

func (c *compareService) heard(observations []lifecycle.Observation) {
	for _, o := range observations {
		pane, ok := windowPane(o.Who.Window)
		if !ok {
			continue
		}
		if _, ok := c.server.SessionForPane(pane); !ok {
			continue
		}
		if c.panes[pane] == nil {
			c.panes[pane] = &comparison{}
		}
		c.panes[pane].heard, c.panes[pane].at = o.What, o.At
	}
}

func (c *compareService) sighted(n domain.PaneNotice) {
	if n.Agent != domain.AgentNone && c.panes[n.Pane] == nil {
		c.panes[n.Pane] = &comparison{}
	}
}

// check looks only if either side may have changed.
func (c *compareService) check() {
	if !c.agents.changed && !c.life.changed {
		return
	}
	c.agents.changed, c.life.changed = false, false
	now := c.now()
	for pane, p := range c.panes {
		shown, reported := c.agents.view(pane)
		life := c.life.view(pane)
		if reported && c.life.onlySeen(pane) {
			shown = life // it reports its state, but not what happens
		}
		switch {
		case shown == life:
			if p.told {
				log.Printf("agent in pane %d: both say %v, after %v apart", pane, life, now.Sub(p.first).Round(time.Millisecond))
			}
			*p = comparison{heard: p.heard, at: p.at}
			if life == (agentView{}) {
				delete(c.panes, pane)
			}
		case !p.differs():
			p.shown, p.life, p.since, p.first = shown, life, now, now
		case shown != p.shown || life != p.life:
			p.shown, p.life, p.since, p.logged = shown, life, now, false
		}
	}
	c.schedule()
}

func (c *compareService) due() <-chan time.Time { return c.timer }

func (c *compareService) schedule() {
	if c.timer != nil {
		return
	}
	var first time.Time
	for _, p := range c.panes {
		if p.differs() && !p.logged && (first.IsZero() || p.since.Before(first)) {
			first = p.since
		}
	}
	if !first.IsZero() {
		c.timer = c.after(first.Add(apartAfter).Sub(c.now()))
	}
}

// tick logs those that have been apart for long enough. It says nothing of what
// an agent was asked or does, which is no business of a log.
func (c *compareService) tick() {
	c.timer = nil
	now := c.now()
	for pane, p := range c.panes {
		if !p.differs() || p.logged || now.Sub(p.since) < apartAfter {
			continue
		}
		p.logged, p.told = true, true
		heard := "heard nothing"
		if p.heard != nil {
			heard = fmt.Sprintf("last heard %T %v ago", p.heard, now.Sub(p.at).Round(time.Millisecond))
		}
		log.Printf("agent in pane %d: shown as %v, but by its lifecycle %v; %s; screen says %v",
			pane, p.shown, p.life, heard, c.agents.tracks[pane].seen.state)
	}
	c.schedule()
}

func (c *compareService) forget(pane domain.PaneID) { delete(c.panes, pane) }
