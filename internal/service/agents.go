package service

import (
	"errors"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agentdialog"
	"github.com/thomassbooth/floe/internal/domain"
)

var errNestedAgent = errors.New("the report is from an agent that the window's own agent runs")

// agentService keeps a track of the agent in each pane, shows it on the pane's
// window and works out whom to tell when an agent needs someone.
type agentService struct {
	server *domain.Server
	now    func() time.Time
	after  func(time.Duration) <-chan time.Time
	tracks map[domain.PaneID]agentTrack
	// sent is what clients were last sent.
	sent []domain.WindowInfo
	// changed is set until compareService has looked.
	changed bool
	// timer fires when the subagent that finished longest ago may be due to go.
	timer <-chan time.Time
}

func newAgentService(server *domain.Server, now func() time.Time, after func(time.Duration) <-chan time.Time) *agentService {
	return &agentService{server: server, now: now, after: after, tracks: make(map[domain.PaneID]agentTrack)}
}

// report returns the session whose window changed, if one did.
func (a *agentService) report(r domain.ReportAgent) (*domain.Session, bool, error) {
	sess, ok := a.server.SessionForPane(r.Pane)
	if !ok {
		return nil, false, errWindowGone
	}
	track, outcome := a.tracks[r.Pane].report(r, a.now())
	a.tracks[r.Pane] = track
	switch outcome {
	case reportNested:
		return nil, false, errNestedAgent
	case reportOrphaned:
		return nil, false, nil
	case reportOvertaken:
		return sess, a.show(sess, r.Pane), nil
	}
	a.scheduleExpiry()
	fresh := r.Task == nil && (r.NewConversation || r.State == domain.AgentNone)
	changed := fresh && sess.DescribeAgent(r.Pane, "")
	return sess, a.show(sess, r.Pane) || changed, nil
}

// sighted returns the session whose window changed, if one did.
func (a *agentService) sighted(n domain.PaneNotice) (*domain.Session, bool) {
	sess, ok := a.server.SessionForPane(n.Pane)
	if !ok {
		return nil, false
	}
	a.tracks[n.Pane] = a.tracks[n.Pane].sighted(n, a.now())
	return sess, a.show(sess, n.Pane)
}

func (a *agentService) show(sess *domain.Session, pane domain.PaneID) bool {
	a.changed = true
	return sess.SetAgent(pane, a.tracks[pane].agent(), a.now(), a.watched(sess, pane))
}

// view is what a pane's agent shows as, and whether it reported any of it.
func (a *agentService) view(pane domain.PaneID) (v agentView, reported bool) {
	t := a.tracks[pane]
	v.state = t.agent().State
	for _, x := range t.tasks {
		if !x.Finished() {
			v.subagents++
		}
	}
	return v, t.said.state != domain.AgentNone
}

func (a *agentService) due() <-chan time.Time {
	return a.timer
}

func (a *agentService) scheduleExpiry() {
	if a.timer != nil {
		return // set for a subagent that finished earlier
	}
	var first time.Time
	for _, t := range a.tracks {
		if at := t.firstFinished(); first.IsZero() || !at.IsZero() && at.Before(first) {
			first = at
		}
	}
	if !first.IsZero() {
		a.timer = a.after(first.Add(taskLinger).Sub(a.now()))
	}
}

// expire drops the subagents that finished taskLinger ago and returns the
// sessions whose windows changed.
func (a *agentService) expire() []*domain.Session {
	a.timer = nil
	by := a.now().Add(-taskLinger)
	var changed []*domain.Session
	for pane, t := range a.tracks {
		next := t.forgetFinished(by)
		if len(next.tasks) == len(t.tasks) {
			continue
		}
		a.tracks[pane] = next
		if sess, ok := a.server.SessionForPane(pane); ok && a.show(sess, pane) {
			changed = append(changed, sess)
		}
	}
	a.scheduleExpiry()
	return changed
}

func (a *agentService) forget(pane domain.PaneID) {
	delete(a.tracks, pane)
}

func (a *agentService) driver(pane domain.PaneID) (agentdialog.Driver, bool) {
	return a.tracks[pane].driver()
}

// question also returns the ID of the call that asks it.
func (a *agentService) question(pane domain.PaneID) (*domain.Question, string) {
	return a.tracks[pane].question()
}

func (a *agentService) hasCall(pane domain.PaneID, call string) bool {
	return slices.ContainsFunc(a.tracks[pane].calls, func(c openCall) bool { return c.ID == call })
}

// answered forgets the call behind a question, before a hook says it is over.
func (a *agentService) answered(pane domain.PaneID, call string) (*domain.Session, bool) {
	sess, ok := a.server.SessionForPane(pane)
	if !ok {
		return nil, false
	}
	a.tracks[pane] = a.tracks[pane].endCalls(func(c openCall) bool { return c.ID == call })
	return sess, a.show(sess, pane)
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
// blocked, or done unseen.
func (a *agentService) changes() (list, needy []domain.WindowInfo, changed bool) {
	now := a.server.Agents()
	if slices.EqualFunc(now, a.sent, domain.WindowInfo.Equal) {
		return nil, nil, false
	}
	before := make(map[domain.PaneID]string, len(a.sent))
	for _, w := range a.sent {
		before[w.Pane] = w.Agent.Status()
	}
	for _, w := range now {
		if w.Agent.Attention() && before[w.Pane] != w.Agent.Status() {
			needy = append(needy, w)
		}
	}
	a.sent = now
	return now, needy, true
}

// notifyAbout picks the most recently active client, the terminal in front of
// the user, so there is one notification rather than one per terminal. It
// reports false when that client already shows the agent's focused window.
func (a *agentService) notifyAbout(w domain.WindowInfo) (domain.ClientID, bool) {
	c, ok := a.server.MostRecentClient()
	if !ok {
		return 0, false
	}
	if c.Session == w.Session && !c.Background {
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
