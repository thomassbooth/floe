package service

import (
	"log"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// reconcileService holds what lifeService makes of an agent against what its
// screen shows, and puts right what stays apart. No harness reports everything,
// and what goes unheard once would otherwise be wrong for good.
//
// It goes by how things are, not by how they change, so nothing depends on
// which of the two is heard of first.
type reconcileService struct {
	life  *lifeService
	now   func() time.Time
	after func(time.Duration) <-chan time.Time
	// screens hold what each pane's screen shows, where that is sure.
	screens map[domain.PaneID]domain.AgentState
	// apart says since when the two disagree, and in what.
	apart map[domain.PaneID]dispute
	// changed is set when a screen did, and news is lifeService's at the last
	// check.
	changed bool
	news    int
	timer   <-chan time.Time
}

type dispute struct {
	amiss lifecycle.Claim
	since time.Time
}

// screenGrace is how long the two may disagree. A hook can be slow, a screen is
// only looked at now and then, and a dialog takes a moment to show.
const screenGrace = 2 * time.Second

func newReconcileService(life *lifeService, now func() time.Time, after func(time.Duration) <-chan time.Time) *reconcileService {
	return &reconcileService{
		life: life, now: now, after: after,
		screens: make(map[domain.PaneID]domain.AgentState), apart: make(map[domain.PaneID]dispute),
	}
}

func (r *reconcileService) sighted(n domain.PaneNotice) {
	r.changed = true
	delete(r.screens, n.Pane)
	if n.Sure && n.Agent != domain.AgentNone {
		r.screens[n.Pane] = n.Agent
	}
}

func (r *reconcileService) forget(pane domain.PaneID) {
	delete(r.screens, pane)
	delete(r.apart, pane)
}

// amiss returns what must have happened for a pane's screen to be as it is, or
// nil if that is no surprise.
func (r *reconcileService) amiss(pane domain.PaneID) lifecycle.Claim {
	screen, sure := r.screens[pane]
	leads := r.life.life.In(paneWindow(pane))
	if !sure || len(leads) != 1 {
		return nil // with more there is no telling whose screen it is
	}
	team := r.life.life.TeamStatus(leads[0]).State
	switch {
	case screen == domain.AgentBlocked && team != agent.TeamWaiting:
		return lifecycle.Asked{Kind: agent.Input}
	case screen != domain.AgentBlocked && team == agent.TeamWaiting:
		return lifecycle.NobodyWaits{}
	case screen == domain.AgentIdle && r.life.life.Status(leads[0]) == agent.StatusWorking:
		// Its children may well go on.
		return lifecycle.TurnEnded{How: agent.Interrupted}
	case screen == domain.AgentWorking && team == agent.TeamAtRest:
		return lifecycle.PromptTaken{}
	}
	return nil
}

// check notes who disagrees, if that may have changed.
func (r *reconcileService) check() {
	if !r.changed && r.news == r.life.news {
		return
	}
	r.changed, r.news = false, r.life.news
	for pane := range r.apart {
		if r.amiss(pane) == nil {
			delete(r.apart, pane)
		}
	}
	for pane := range r.screens {
		if amiss := r.amiss(pane); amiss != nil && r.apart[pane].amiss != amiss {
			r.apart[pane] = dispute{amiss: amiss, since: r.now()}
		}
	}
	r.schedule()
}

func (r *reconcileService) due() <-chan time.Time { return r.timer }

func (r *reconcileService) schedule() {
	if r.timer != nil {
		return
	}
	var first time.Time
	for _, d := range r.apart {
		if first.IsZero() || d.since.Before(first) {
			first = d.since
		}
	}
	if !first.IsZero() {
		r.timer = r.after(first.Add(screenGrace).Sub(r.now()))
	}
}

// tick corrects what has been amiss for long enough. What still is after that is
// about something newer, and the next check gives it its time as well.
func (r *reconcileService) tick() {
	r.timer = nil
	now := r.now()
	for pane, d := range r.apart {
		if now.Sub(d.since) < screenGrace {
			continue
		}
		delete(r.apart, pane)
		// One can show another: a turn cut short while it asked.
		for amiss := d.amiss; amiss != nil && r.correct(pane, amiss); {
			amiss = r.amiss(pane)
		}
	}
	r.schedule()
}

// correct reports whether it changed anything. What it says counts as of
// screenGrace ago: the screen has had no time to show what came since.
func (r *reconcileService) correct(pane domain.PaneID, amiss lifecycle.Claim) bool {
	window := paneWindow(pane)
	if !r.life.take(lifecycle.Observation{
		Who: lifecycle.Origin{Window: window}, At: r.now().Add(-screenGrace), What: amiss,
	}) {
		return false
	}
	log.Printf("agent in pane %d: its screen says %v, so took in a %T that no one reported", pane, r.screens[pane], amiss)
	return true
}
