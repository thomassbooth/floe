package service

import (
	"errors"
	"log"
	"slices"
	"strconv"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// lifeService keeps floe's own model of the agents, from what their hooks say
// happened, from the end of their processes and, by reconcileService, from their
// screens. Nothing shows it yet.
type lifeService struct {
	life      *lifecycle.Lifecycle
	processes ProcessWatcher
	now       func() time.Time
	// harnesses are those of the processes that are watched.
	harnesses map[lifecycle.Process]string
	// changed is set until compareService has looked.
	changed bool
	// news counts what was taken in, for reconcileService.
	news int
}

// agentMemory is how long an agent that no longer runs is kept, in case it is
// taken up again.
const agentMemory = 24 * time.Hour

func newLifeService(processes ProcessWatcher, now func() time.Time) *lifeService {
	return &lifeService{
		life: lifecycle.New(), processes: processes, now: now,
		harnesses: make(map[lifecycle.Process]string),
	}
}

func (l *lifeService) observe(observations []lifecycle.Observation) {
	for _, o := range observations {
		l.take(o)
		p := o.Who.Process
		if _, watched := l.harnesses[p]; l.processes != nil && p.PID != 0 && !watched {
			l.harnesses[p] = o.Who.Harness
			l.processes.Watch(p)
		}
	}
	l.life.RetireBefore(l.now().Add(-agentMemory))
}

// take reports whether anything came of o.
func (l *lifeService) take(o lifecycle.Observation) bool {
	l.changed = true
	l.news++
	happened, err := l.life.Observe(o)
	if err != nil && !errors.Is(err, lifecycle.ErrLate) {
		log.Printf("agent in pane %s: %T: %v", o.Who.Window, o.What, err)
	}
	return len(happened) > 0
}

func (l *lifeService) ended() <-chan struct{} {
	if l.processes == nil {
		return nil
	}
	return l.processes.Ended()
}

func (l *lifeService) takeEnded() {
	for _, p := range l.processes.TakeEnded() {
		// Late if the agent said so itself, or never said more.
		l.take(lifecycle.Observation{
			Who:  lifecycle.Origin{Harness: l.harnesses[p], Process: p},
			At:   l.now(),
			What: lifecycle.Ended{Reason: agent.ExitUnknown},
		})
		delete(l.harnesses, p)
	}
}

// view is what the pane's agents would show as.
func (l *lifeService) view(pane domain.PaneID) agentView {
	var v agentView
	for _, lead := range l.life.In(paneWindow(pane)) {
		// The most pressing of them, which is how the states are ordered.
		v.state = max(v.state, shownAs[l.life.TeamStatus(lead).State])
		v.subagents += len(l.life.Children(lead))
	}
	return v
}

// onlySeen reports whether there are agents in a pane, but nothing reports on
// any of them.
func (l *lifeService) onlySeen(pane domain.PaneID) bool {
	leads := l.life.In(paneWindow(pane))
	return len(leads) > 0 && !slices.ContainsFunc(leads, l.life.Reported)
}

var shownAs = map[agent.TeamState]domain.AgentState{
	agent.TeamExited:  domain.AgentNone,
	agent.TeamAtRest:  domain.AgentIdle,
	agent.TeamWorking: domain.AgentWorking,
	agent.TeamWaiting: domain.AgentBlocked,
}

func paneWindow(pane domain.PaneID) string { return strconv.Itoa(int(pane)) }

func windowPane(window string) (domain.PaneID, bool) {
	n, err := strconv.Atoi(window)
	return domain.PaneID(n), err == nil
}
