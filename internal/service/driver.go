package service

import (
	"errors"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
)

const (
	// startGrace is how long an agent has to start on what floe typed, and how long floe
	// leaves one alone that did not take it.
	startGrace = 10 * time.Second
	// draftGrace is how long floe keeps from typing into an agent after someone
	// typed there and did not send it, as it would send that too.
	draftGrace = 2 * time.Minute
)

var (
	errMoot     = errors.New("there is no reason to type that any more")
	errReplaced = errors.New("another agent or conversation took the place of its own")
)

// driverService types into agents on floe's own account, for any part of floe and into
// any agent. It says whether one may be typed into now, and types nothing into one that
// has moved on by the time that it can take it.
type driverService struct {
	server   *domain.Server
	host     PaneHost
	agents   *agentService
	activity *activityService
	now      func() time.Time
	// wake has the user of the driver look again at a time, and came tells it that
	// something came of what was typed, or was to be.
	wake func(time.Time)
	came func()
	// prompt is promptService's startIf.
	prompt func(domain.ClientID, domain.PromptAgent, func() error, func(domain.Result))

	// first has what agents were started for, while they ask something before they
	// take it.
	first map[domain.PaneID]string
	// typing has the panes that a prompt of floe's own is held for, typed when each was
	// last sent one, and paused until when floe leaves one alone that did not take it.
	typing map[domain.PaneID]bool
	typed  map[domain.PaneID]time.Time
	paused map[domain.PaneID]time.Time
	// before is the last turn of the agent in each pane when floe last typed there, which
	// says nothing of what came of that.
	before map[domain.PaneID]agent.TurnID
}

func newDriverService(server *domain.Server, host PaneHost, agents *agentService, activity *activityService, now func() time.Time, wake func(time.Time), came func()) *driverService {
	return &driverService{
		server: server, host: host, agents: agents, activity: activity, now: now, wake: wake, came: came,
		first: make(map[domain.PaneID]string), typing: make(map[domain.PaneID]bool), typed: make(map[domain.PaneID]time.Time),
		paused: make(map[domain.PaneID]time.Time), before: make(map[domain.PaneID]agent.TurnID),
	}
}

// isTyping reports whether a prompt of floe's own is held for a pane.
func (s *driverService) isTyping(pane domain.PaneID) bool { return s.typing[pane] }

// lastTyped is when floe last typed into a pane, or zero.
func (s *driverService) lastTyped(pane domain.PaneID) time.Time { return s.typed[pane] }

// turnBefore is the last turn that the agent in a pane had when floe last typed there.
func (s *driverService) turnBefore(pane domain.PaneID) agent.TurnID { return s.before[pane] }

// openFrom is since when floe may type into an agent on its own account, or from when on
// it may if nothing happens until then. ok is false if something has to happen first: it
// has to rest, and to have taken in what floe typed. Floe leaves it alone for a while
// after it typed, and while somebody seems to be writing to it.
func (s *driverService) openFrom(w domain.WindowInfo) (from time.Time, ok bool) {
	if w.Agent.State != domain.AgentIdle || s.typing[w.Pane] {
		return time.Time{}, false
	}
	if typed, ok := s.typed[w.Pane]; ok && !w.Agent.Since.After(typed) {
		from = typed.Add(startGrace)
	}
	if keyed := s.activity.keyed[w.Pane]; keyed.After(w.Agent.Since) && keyed.After(s.typed[w.Pane]) {
		if at := keyed.Add(draftGrace); at.After(from) {
			from = at
		}
	}
	// A draft from while the agent worked is as fresh to its writer as the rest.
	if drafted := s.activity.drafted[w.Pane]; drafted.After(s.typed[w.Pane]) && w.Agent.Since.After(drafted) {
		if at := w.Agent.Since.Add(draftGrace); at.After(from) {
			from = at
		}
	}
	if paused := s.paused[w.Pane]; paused.After(from) {
		from = paused
	}
	return from, true
}

// free reports whether floe may type into an agent now. If only time is missing, it sees
// to it that floe looks again.
func (s *driverService) free(w domain.WindowInfo) bool {
	from, ok := s.openFrom(w)
	if ok && s.now().Before(from) {
		s.wake(from)
		return false
	}
	return ok
}

// drafted reports whether text that nobody sent is in a pane, which floe would send along.
func (s *driverService) drafted(pane domain.PaneID) bool {
	_, ok := s.activity.drafted[pane]
	return ok
}

// wroteSince reports whether anyone but floe has written to the agent in a pane since then.
// Keys that write nothing say nothing of that.
func (s *driverService) wroteSince(pane domain.PaneID, since time.Time) bool {
	wrote := s.activity.wrote[pane]
	return !wrote.Before(since) && wrote.After(s.typed[pane])
}

// promptFirst types what an agent was started for, or keeps it while the agent
// asks something first. The client need not stay for that.
func (s *driverService) promptFirst(client domain.ClientID, c domain.PromptAgent, reply func(domain.Result)) {
	s.prompt(client, c, nil, func(r domain.Result) {
		if errors.Is(r.Err, domain.ErrAgentBlocked) {
			s.keepFirst(c.Pane, c.Text)
			r = domain.Result{PromptKept: true}
		}
		reply(r)
	})
}

// keepFirst has what an agent was started for typed once it may be.
func (s *driverService) keepFirst(pane domain.PaneID, text string) { s.first[pane] = text }

// handFirst types what was kept into the agents that can take it by now.
func (s *driverService) handFirst() {
	for pane, text := range s.first {
		if w, ok := s.server.WindowOfPane(pane); ok && s.free(w) {
			s.send(pane, text, func() { delete(s.first, pane) }, nil)
		}
	}
}

// enter types a command into the shell in a pane and runs it.
func (s *driverService) enter(pane domain.PaneID, line string) {
	s.host.Paste(pane, line)
	s.host.SendKey(pane, domain.Key{Code: domain.KeyEnter})
	s.activity.typed(pane)
}

// send types text into an agent, for which it may have to wait. What fails can be tried
// again once the agent is free.
func (s *driverService) send(pane domain.PaneID, text string, typed func(), failed func(error)) {
	s.sendWhile(func() bool { return true }, pane, text, typed, failed)
}

// sendWhile is send for what is typed only if reason still holds once the agent is ready.
// Nothing is typed if the agent has begun a turn by then or is another one, or if anyone
// has typed there.
func (s *driverService) sendWhile(reason func() bool, pane domain.PaneID, text string, typed func(), failed func(error)) {
	s.typing[pane] = true
	at, keyed := s.agents.turn(pane), s.activity.keyed[pane]
	still := func() error {
		switch now := s.agents.turn(pane); {
		case !reason():
			return errMoot
		case now.id.Execution.Agent != "" && !at.sameAgent(now):
			return errReplaced
		case now.id != at.id, !s.activity.keyed[pane].Equal(keyed):
			return errMoot
		}
		return nil
	}
	s.prompt(0, domain.PromptAgent{Pane: pane, Text: text}, still, func(r domain.Result) {
		delete(s.typing, pane)
		if errors.Is(r.Err, errWindowGone) || errors.Is(r.Err, errStopped) {
			return
		}
		s.came()
		s.wake(s.now().Add(startGrace))
		if r.Err != nil {
			// What made it moot shows by now, so there is nothing to wait for.
			if !errors.Is(r.Err, errMoot) && !errors.Is(r.Err, errReplaced) {
				s.paused[pane] = s.now().Add(startGrace)
			}
			if failed != nil {
				failed(r.Err)
			}
			return
		}
		s.typed[pane], s.before[pane] = s.now(), at.id
		typed()
	})
}

func (s *driverService) forget(pane domain.PaneID) {
	delete(s.first, pane)
	delete(s.typing, pane)
	delete(s.typed, pane)
	delete(s.paused, pane)
	delete(s.before, pane)
}
