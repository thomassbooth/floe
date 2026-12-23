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
// screens. agentService shows it.
type lifeService struct {
	life      *lifecycle.Lifecycle
	processes ProcessWatcher
	now       func() time.Time
	// harnesses are those of the processes that are watched.
	harnesses map[lifecycle.Process]string
	// news counts what was taken in, for those who follow it.
	news int
	// happened is what came of it and has not been passed on yet.
	happened []lifecycle.Happening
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

// observe reports whether anything came of the observations.
func (l *lifeService) observe(observations []lifecycle.Observation) (news bool) {
	for _, o := range observations {
		news = l.take(o) || news
		p := o.Who.Process
		if _, watched := l.harnesses[p]; l.processes != nil && p.PID != 0 && !watched {
			l.harnesses[p] = o.Who.Harness
			l.processes.Watch(p)
		}
	}
	return news
}

// take reports whether anything came of o.
func (l *lifeService) take(o lifecycle.Observation) bool {
	l.news++
	// First, so that the time it goes by is right even if the clock was put back.
	l.life.RetireBefore(l.now().Add(-agentMemory))
	happened, err := l.life.Observe(o)
	if err != nil && !errors.Is(err, lifecycle.ErrLate) {
		log.Printf("agent in pane %s: %T: %v", o.Who.Window, o.What, err)
	}
	l.happened = append(l.happened, happened...)
	return len(happened) > 0
}

func (l *lifeService) takeHappened() []lifecycle.Happening {
	happened := l.happened
	l.happened = nil
	return happened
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

// answered takes in that floe itself answered what an agent asked about a call,
// which no harness may say before the call is over.
func (l *lifeService) answered(id agent.ID, call string) {
	l.take(lifecycle.Observation{Who: l.life.Origin(id), At: l.now(), What: lifecycle.Settled{Call: agent.ToolCallID(call)}})
}

// runByAnother reports whether the observations are of an agent that another
// one runs, which has the window only on loan.
func (l *lifeService) runByAnother(observations []lifecycle.Observation) bool {
	return slices.ContainsFunc(observations, func(o lifecycle.Observation) bool { return l.life.RunByAnother(o.Who) })
}

var shownAs = map[agent.TeamState]domain.AgentState{
	agent.TeamExited:  domain.AgentNone,
	agent.TeamAtRest:  domain.AgentIdle,
	agent.TeamWorking: domain.AgentWorking,
	agent.TeamWaiting: domain.AgentBlocked,
}

func paneWindow(pane domain.PaneID) string { return strconv.Itoa(int(pane)) }

func paneOf(window string) domain.PaneID {
	pane, _ := strconv.Atoi(window)
	return domain.PaneID(pane)
}
