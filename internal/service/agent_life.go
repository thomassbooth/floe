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
	"github.com/thomassbooth/floe/internal/observed"
)

// lifeService keeps floe's own model of the agents, from what their hooks say
// happened, from the end of their processes and, by reconcileService, from their
// screens. agentService shows it.
type lifeService struct {
	life      *lifecycle.Lifecycle
	processes ProcessWatcher
	now       func() time.Time
	// watched has what was said of the processes that are watched.
	watched map[observed.Process]observed.Origin
	// swept is when what is long over was last forgotten.
	swept time.Time
	// logged counts the lines for the log about each window since then, also those left out.
	logged map[string]int
	logf   func(format string, args ...any)
	// news counts what was taken in, for those who follow it.
	news int
	// happened is what came of it and has not been passed on yet.
	happened []lifecycle.Happening
}

// agentMemory is how long an agent that no longer runs is kept, in case it is
// taken up again.
const agentMemory = 24 * time.Hour

// sweepEvery keeps what an observation costs from growing with all that is
// remembered, which a sweep has to look through.
const sweepEvery = time.Minute

// maxLogged is how many lines the log gets about one window between two sweeps. What is in a
// sandbox can report nonsense without end, and the log is cut only when a server starts.
const maxLogged = 5

func newLifeService(processes ProcessWatcher, now func() time.Time) *lifeService {
	return &lifeService{
		life: lifecycle.New(), processes: processes, now: now,
		watched: make(map[observed.Process]observed.Origin),
		logged:  make(map[string]int), logf: log.Printf,
	}
}

func (l *lifeService) log(window, format string, args ...any) {
	if l.logged[window]++; l.logged[window] <= maxLogged {
		l.logf("agent in pane %s: "+format, append([]any{window}, args...)...)
	}
}

func (l *lifeService) logLeftOut() {
	for window, n := range l.logged {
		if n > maxLogged {
			l.logf("agent in pane %s: left out %d more lines like these", window, n-maxLogged)
		}
	}
	clear(l.logged)
}

// hasChild reports whether an agent in the pane has a live child that its harness
// calls id.
func (l *lifeService) hasChild(pane domain.PaneID, id string) bool {
	return id != "" && slices.ContainsFunc(l.life.AllIn(paneWindow(pane)), func(a agent.ID) bool { return l.life.ChildID(a) == id })
}

// observe reports whether anything came of the observations.
func (l *lifeService) observe(observations []observed.Observation) (news bool) {
	for _, o := range observations {
		came, err := l.observeOne(o)
		news = news || came
		if errors.Is(err, lifecycle.ErrInvalid) {
			continue // nothing says its process is an agent's
		}
		l.watch(o.Who)
	}
	return news
}

// watch has the end of an agent's process be told, if it is known.
func (l *lifeService) watch(who observed.Origin) {
	p := who.Process
	if _, watched := l.watched[p]; l.processes != nil && p.PID != 0 && !watched {
		l.watched[p] = who
		l.processes.Watch(p)
	}
}

// take reports whether anything came of o.
func (l *lifeService) take(o observed.Observation) bool {
	news, _ := l.observeOne(o)
	return news
}

func (l *lifeService) observeOne(o observed.Observation) (news bool, err error) {
	l.news++
	if now := l.now(); now.Sub(l.swept) >= sweepEvery {
		l.swept = now
		l.life.RetireBefore(now.Add(-agentMemory))
		l.logLeftOut()
	}
	happened, err := l.life.Observe(o)
	if err != nil && !errors.Is(err, lifecycle.ErrLate) {
		l.log(o.Who.Window, "%T: %v", o.What, err)
	}
	l.happened = append(l.happened, happened...)
	return len(happened) > 0, err
}

// runsWithin reports whether an agent's process is known, and is one or below it.
func (l *lifeService) runsWithin(id agent.ID, one observed.Process) bool {
	p := l.life.Origin(id).Process
	return p.PID != 0 && one.PID != 0 && (p == one || slices.Contains(l.watched[p].Outer, one))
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
		l.take(observed.Observation{
			Who:  observed.Origin{Harness: l.watched[p].Harness, Process: p},
			At:   l.now(),
			What: observed.Ended{Reason: agent.ExitUnknown},
		})
		delete(l.watched, p)
	}
}

// answered takes in that floe itself answered what an agent asked about a call,
// which no harness may say before the call is over.
func (l *lifeService) answered(id agent.ID, call string) {
	l.take(observed.Observation{Who: l.life.Origin(id), At: l.now(), What: observed.Settled{Call: agent.ToolCallID(call)}})
}

// runByAnother reports whether the observations are of an agent that another
// one runs, which has the window only on loan.
func (l *lifeService) runByAnother(observations []observed.Observation) bool {
	return slices.ContainsFunc(observations, func(o observed.Observation) bool { return l.life.RunByAnother(o.Who) })
}

var failureKinds = map[agent.FailureKind]domain.FailureKind{
	agent.Passing:     domain.FailurePassing,
	agent.Limited:     domain.FailureLimited,
	agent.NeedsPerson: domain.FailureNeedsPerson,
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
