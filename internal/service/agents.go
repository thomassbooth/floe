package service

import (
	"maps"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/agentscreen"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// agentService puts what lifeService knows of the agents in each pane on the
// pane's window, and works out whom to tell when one needs someone.
type agentService struct {
	server *domain.Server
	life   *lifeService
	// screens tells what the panes' screens say of the agents in them.
	screens *reconcileService
	now     func() time.Time
	after   func(time.Duration) <-chan time.Time
	shows   map[domain.PaneID]*agentShow
	// held are the agents that show as at work though they rest, as floe sees to their tasks,
	// and awaited is what Jobs.Awaited last said.
	held    map[domain.PaneID]*heldRest
	awaited map[domain.PaneID]domain.TaskState
	// changed is set when a show may have, and news is lifeService's as of the
	// last refresh.
	changed bool
	news    int
	// sent is what clients were last sent.
	sent []domain.WindowInfo
	// unheard is until when the requests that another server passed on may wait for
	// someone who can pass an answer on, or zero.
	unheard time.Time
	// source is the sandbox that what the agent in a pane says may come from.
	source func(domain.PaneID) heard.Sandbox
	// timer fires when time alone may change what shows.
	timer   <-chan time.Time
	timerAt time.Time
}

func newAgentService(server *domain.Server, life *lifeService, screens *reconcileService, now func() time.Time, after func(time.Duration) <-chan time.Time) *agentService {
	return &agentService{source: func(domain.PaneID) heard.Sandbox { return heard.Nowhere }, server: server, life: life, screens: screens, now: now, after: after, shows: make(map[domain.PaneID]*agentShow), held: make(map[domain.PaneID]*heldRest)}
}

func (a *agentService) show(pane domain.PaneID) *agentShow {
	if a.shows[pane] == nil {
		a.shows[pane] = newAgentShow(pane, func() heard.Sandbox { return a.source(pane) }, a.life.life, a.screens)
	}
	a.changed = true
	return a.shows[pane]
}

// observed takes in what lifeService does not keep of c. news says whether
// lifeService made anything of it, and by is the client that says so.
func (a *agentService) observed(c domain.ObserveAgent, news bool, by domain.ClientID) {
	s := a.show(c.Pane)
	if news {
		s.atPrompt = false
	}
	if c.Call != nil {
		s.noteCall(*c.Call, a.roomForCalls(c.Pane))
	}
	if c.Question != nil {
		s.noteRequest(c, by)
	}
}

// roomForCalls is how much text of calls the window of one in a sandbox can hold, besides what
// the others of that sandbox do.
func (a *agentService) roomForCalls(pane domain.PaneID) int {
	room, in := maxConfinedHeld, a.source(pane)
	if in == heard.Nowhere {
		return room
	}
	for p, s := range a.shows {
		if p != pane && a.source(p) == in {
			room -= s.heldText()
		}
	}
	return room
}

func (a *agentService) sighted(n domain.PaneNotice) { a.show(n.Pane).sighted(n) }

// refresh returns the sessions whose windows changed.
func (a *agentService) refresh() []*domain.Session {
	if !a.changed && a.news == a.life.news {
		return nil
	}
	a.changed, a.news = false, a.life.news
	now := a.now()
	if !a.unheard.IsZero() && !now.Before(a.unheard) {
		a.unheard = time.Time{}
		a.unreachable(0)
	}
	var changed []*domain.Session
	next := a.unheard
	for pane, s := range a.shows {
		sess, ok := a.server.SessionForPane(pane)
		if !ok {
			continue
		}
		shown, afresh := s.agent(now)
		old, _ := sess.WindowForPane(pane)
		shown = a.withoutHeld(pane, shown, old.Agent, now)
		cleared := afresh && sess.DescribeAgent(pane, heard.Text{})
		if sess.SetAgent(pane, shown, now, a.watched(sess, pane)) || cleared {
			changed = append(changed, sess)
		}
		if at := s.due(now); !at.IsZero() && (next.IsZero() || at.Before(next)) {
			next = at
		}
	}
	if !next.IsZero() && (a.timer == nil || next.Before(a.timerAt)) {
		a.timer, a.timerAt = a.after(next.Sub(now)), next
	}
	return changed
}

func (a *agentService) due() <-chan time.Time { return a.timer }

// tick has the next refresh look at everything.
func (a *agentService) tick() { a.timer, a.changed = nil, true }

// lead is the agent shown in a pane, or "".
func (a *agentService) lead(pane domain.PaneID) agent.ID {
	if s := a.shows[pane]; s != nil {
		return s.lead
	}
	return ""
}

func (a *agentService) forget(pane domain.PaneID) {
	delete(a.shows, pane)
	delete(a.held, pane)
}

// heldRest is an agent that rests while floe sees to its task, and shows as at work
// meanwhile: its turn failed and is to be tried again, or it has said that its task is done
// and has yet to hear what came of that.
type heldRest struct {
	turn agentTurn
	// agent is as its window would have it.
	agent domain.Agent
	// hides is set while the agent would show as failed or at rest, and not as asking something.
	hides bool
	// awaited is set for one that waits to hear of its task, which rests whether its last
	// turn failed or not.
	awaited bool
}

// hold keeps the failures of the agents in the minded panes from showing, and the rest of
// those that await floe's word on their task, and lets any other show. It reports whether
// that changes anything.
func (a *agentService) hold(minded map[domain.PaneID]bool, awaited map[domain.PaneID]domain.TaskState) bool {
	changed := !maps.Equal(a.awaited, awaited)
	a.awaited = awaited
	for pane := range a.held {
		if _, waits := awaited[pane]; !waits && !minded[pane] {
			delete(a.held, pane)
			changed = true
		}
	}
	for pane := range minded {
		if _, waits := awaited[pane]; waits {
			continue
		}
		if w, ok := a.server.WindowOfPane(pane); ok && w.Agent.Failed {
			a.held[pane] = &heldRest{turn: a.turn(pane), agent: w.Agent}
			changed = true
		}
	}
	a.changed = a.changed || changed
	return changed
}

// withoutHeld is what the window of an agent is to show, which showed old so far.
func (a *agentService) withoutHeld(pane domain.PaneID, shown, old domain.Agent, now time.Time) domain.Agent {
	h := a.held[pane]
	if h != nil && h.turn.id != a.turn(pane).id {
		delete(a.held, pane)
		h = nil
	}
	if _, waits := a.awaited[pane]; h == nil && waits && shown.State == domain.AgentIdle {
		h = &heldRest{turn: a.turn(pane), agent: domain.Agent{Since: now}, awaited: true}
		if old.State == domain.AgentIdle {
			h.agent.Since = old.Since
		}
		a.held[pane] = h
	}
	switch {
	case h == nil:
	case !h.awaited:
		if h.hides = shown.Failed; h.hides {
			shown.State, shown.Failed = domain.AgentWorking, false
		}
	case shown.State != domain.AgentIdle:
		// Not every agent tells its turns apart.
		delete(a.held, pane)
	default:
		since := h.agent.Since
		h.agent, h.hides = shown, true
		h.agent.Since = since
		shown.State, shown.Failed = domain.AgentWorking, false
		shown.Checked, shown.Reviewed = a.awaited[pane].Awaiting(), a.awaited[pane] == domain.TaskReviewing
	}
	return shown
}

// actual is an agent as it is, though its window may not show that it failed or rests.
func (a *agentService) actual(w domain.WindowInfo) domain.WindowInfo {
	if h := a.held[w.Pane]; h != nil && h.hides {
		w.Agent = h.agent
	}
	return w
}

// driver goes by the kind seen on the screen, as the dialog was read for that.
func (a *agentService) driver(pane domain.PaneID) (agentscreen.Driver, bool) {
	if s := a.shows[pane]; s != nil {
		return agentscreen.DriverFor(s.seen.kind)
	}
	return nil, false
}

// question also returns the ID of the call that asks it.
func (a *agentService) question(pane domain.PaneID) (*domain.Question, string) {
	if s := a.shows[pane]; s != nil {
		q, call, _ := s.question()
		return q, call
	}
	return nil, ""
}

func (a *agentService) hasCall(pane domain.PaneID, call string) bool {
	s := a.shows[pane]
	return s != nil && slices.ContainsFunc(s.openCalls(), func(c openCall) bool { return c.ID == call })
}

// answered drops the question that a call asked, before a hook says it is over.
func (a *agentService) answered(pane domain.PaneID, call string) {
	s := a.show(pane)
	delete(s.calls, call)
	a.life.answered(s.lead, call)
}

// watched means the pane's window has focus in a session a client shows, in
// a terminal that has the desktop's focus.
func (a *agentService) watched(sess *domain.Session, pane domain.PaneID) bool {
	if !a.server.Watched(sess.ID()) {
		return false
	}
	w, ok := sess.Focused()
	return ok && w.Pane == pane
}

// changes also returns the agents that have just come to need someone:
// blocked, or done, failed or quiet unseen.
func (a *agentService) changes() (list, needy []domain.WindowInfo, changed bool) {
	now := a.server.Agents()
	if slices.EqualFunc(now, a.sent, domain.WindowInfo.Equal) {
		return nil, nil, false
	}
	before := make(map[domain.PaneID]domain.Agent, len(a.sent))
	for _, w := range a.sent {
		before[w.Pane] = w.Agent
	}
	for _, w := range now {
		if w.Agent.Calls(before[w.Pane]) {
			needy = append(needy, w)
		}
	}
	a.sent = now
	return now, needy, true
}

// notifyAbout picks the terminal in front of the user, so there is one
// notification rather than one per terminal. It reports false when that already
// shows the agent's focused window.
func (a *agentService) notifyAbout(w domain.WindowInfo) (domain.ClientID, bool) {
	c, ok := a.server.ClientToNotify()
	if !ok {
		return 0, false
	}
	if c.Session == w.Session && c.Looking() {
		if sess, ok := a.server.Session(w.Session); ok {
			if f, ok := sess.Focused(); ok && f.ID == w.Window {
				return 0, false
			}
		}
	}
	return c.ID, true
}

func (a *agentService) list() []domain.WindowInfo {
	return a.sent
}

// conversation is that of the agent shown in a pane, if it said which it is in,
// and whether it has had a turn there.
func (s *agentService) conversation(pane domain.PaneID) (c domain.Conversation, spoken bool) {
	show := s.shows[pane]
	if show == nil || show.lead == "" {
		return domain.Conversation{}, false
	}
	id := s.life.life.Conversation(show.lead)
	if id == "" {
		return domain.Conversation{}, false
	}
	return domain.Conversation{Kind: s.life.life.Harness(show.lead), ID: id}, s.life.life.Spoken(show.lead)
}
