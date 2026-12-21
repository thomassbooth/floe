package service

import (
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// agentService keeps track of the coding agents in panes. Two sources say
// what an agent is doing: the agent itself, through ReportAgent from its
// hooks, and what the host sees on its screen. A report is exact, so it
// wins for as long as the agent is running; the screen covers agents that
// report nothing. But hooks do not run for everything: Claude Code runs
// none when escape cuts a turn short or says no to a question. So when the
// screen shows a sure sign of a new state, that is the latest news and
// stands until the agent's next report.
type agentService struct {
	server *domain.Server
	now    func() time.Time
	// reported is each pane's latest report about the agent itself, and
	// activity what it reported about its subagents.
	reported map[domain.PaneID]sighting
	activity map[domain.PaneID]activity
	// seq is the order number of the latest report about each agent and
	// subagent, kept after the agent exits so a late report from it is
	// still dropped.
	seq map[stream]int64
	// seen is what the host last saw on each pane's screen.
	seen map[domain.PaneID]sighting
	// sent is the list of agents clients were last sent.
	sent []domain.WindowInfo
}

// sighting is one source's view of a pane's agent.
type sighting struct {
	kind    string
	state   domain.AgentState
	message string
	// branch is the git branch the screen's watcher found the agent on.
	// Agents do not report it.
	branch string
}

// activity is what a reporting agent said about its subagents.
type activity struct {
	tasks []domain.Task
	// pending is set when a subagent finished while the agent was idle:
	// the agent wakes up to take in what it found, so it is not done yet.
	pending bool
}

// stream is whatever a run of reports is about: the agent in a pane, or
// with a task ID one of its subagents. Each runs its own hooks side by
// side with the others, so reports are only in order within a stream.
type stream struct {
	pane domain.PaneID
	task string
}

func newAgentService(server *domain.Server, now func() time.Time) *agentService {
	return &agentService{
		server:   server,
		now:      now,
		reported: make(map[domain.PaneID]sighting),
		activity: make(map[domain.PaneID]activity),
		seq:      make(map[stream]int64),
		seen:     make(map[domain.PaneID]sighting),
	}
}

// report takes what an agent said about itself or one of its subagents.
// It returns the session whose window changed, if one did.
func (a *agentService) report(r domain.ReportAgent) (*domain.Session, bool, error) {
	sess, ok := a.server.SessionForPane(r.Pane)
	if !ok {
		return nil, false, errWindowGone
	}
	if r.Task == nil || r.Task.ID != "" {
		key := stream{pane: r.Pane}
		if r.Task != nil {
			key.task = r.Task.ID
		}
		if last, ok := a.seq[key]; ok && r.Seq < last {
			return nil, false, nil // overtaken by a later report
		}
		a.seq[key] = r.Seq
	}
	if r.Task != nil {
		if !a.taskReported(r.Pane, *r.Task) {
			return nil, false, nil
		}
	} else {
		a.agentReported(r)
	}
	return sess, a.update(sess, r.Pane), nil
}

// agentReported takes a report about the agent itself.
func (a *agentService) agentReported(r domain.ReportAgent) {
	if r.State == domain.AgentNone {
		delete(a.reported, r.Pane)
		delete(a.activity, r.Pane)
		return
	}
	a.reported[r.Pane] = sighting{kind: r.Kind, state: r.State, message: r.Message}
	act := a.activity[r.Pane]
	// Whatever the agent says next, it has taken in what its subagents
	// found.
	act.pending = false
	if r.NewTurn {
		act.tasks = domain.ForgetFinished(act.tasks)
		a.forgetStreams(r.Pane, act.tasks)
	}
	if r.Settled {
		act.tasks = domain.SettleTasks(act.tasks, r.Running, a.now())
	}
	a.activity[r.Pane] = act
}

// taskReported takes a report about a subagent. It reports false when
// there is no agent it could belong to, as for a late report from an
// agent that has exited, which would otherwise wait for the next agent in
// the pane.
func (a *agentService) taskReported(pane domain.PaneID, t domain.TaskReport) bool {
	main, ok := a.reported[pane]
	if !ok {
		return false
	}
	act := a.activity[pane]
	before := slices.IndexFunc(act.tasks, func(x domain.Task) bool { return x.ID == t.ID && t.ID != "" })
	wasRunning := before >= 0 && !act.tasks[before].Finished()
	act.tasks = domain.UpdateTasks(act.tasks, t, a.now())
	if t.State == domain.AgentIdle && (wasRunning || before < 0) && main.state == domain.AgentIdle {
		act.pending = true
	}
	a.activity[pane] = act
	return true
}

// forgetStreams drops the order numbers of a pane's subagents that are no
// longer listed, so they do not pile up over a long session. A report
// about one of them that is late by a whole prompt is rare enough, and
// the next time the agent stops it is settled.
func (a *agentService) forgetStreams(pane domain.PaneID, kept []domain.Task) {
	for key := range a.seq {
		if key.pane == pane && key.task != "" && !slices.ContainsFunc(kept, func(t domain.Task) bool { return t.ID == key.task }) {
			delete(a.seq, key)
		}
	}
}

// sighted takes what the host saw on a pane's screen. It returns the
// session whose window changed, if one did.
func (a *agentService) sighted(n domain.PaneNotice) (*domain.Session, bool) {
	sess, ok := a.server.SessionForPane(n.Pane)
	if !ok {
		return nil, false
	}
	if n.AtPrompt {
		// Back at the shell, so the agent has exited, even if it never
		// said so.
		delete(a.reported, n.Pane)
		delete(a.activity, n.Pane)
	}
	before, sawIt := a.seen[n.Pane]
	if n.Agent == domain.AgentNone {
		delete(a.seen, n.Pane)
	} else {
		a.seen[n.Pane] = sighting{kind: n.Text, state: n.Agent, branch: n.Branch}
	}
	// Only a change from what was seen before counts as news. The screen
	// still shows the agent at rest for a moment after a hook says it took
	// a prompt, and that, or a first look at it, is no news to overrule the
	// hook with.
	if r, ok := a.reported[n.Pane]; ok && n.Sure && sawIt && before.state != n.Agent &&
		n.Agent != domain.AgentNone && r.state != n.Agent {
		r.state, r.message = n.Agent, ""
		a.reported[n.Pane] = r
	}
	return sess, a.update(sess, n.Pane)
}

// update gives a pane's window what the two sources say together. It
// reports whether the window changed.
func (a *agentService) update(sess *domain.Session, pane domain.PaneID) bool {
	seen, sawIt := a.seen[pane]
	now, ok := a.reported[pane]
	var act activity
	if !ok {
		now = seen
	} else {
		if now.kind == "" && sawIt {
			now.kind = seen.kind
		}
		act = a.activity[pane]
		now.state, now.message = withTasks(now, act)
	}
	if now.kind == "" && now.state != domain.AgentNone {
		now.kind = "agent"
	}
	changed := sess.SetAgent(pane, now.kind, now.state, now.message, a.now(), a.watched(sess, pane))
	changed = sess.SetBranch(pane, seen.branch) || changed
	return sess.SetTasks(pane, act.tasks) || changed
}

// withTasks is the state a window shows for an agent and its subagents
// together. A subagent waiting for an answer holds the agent up as much
// as the agent waiting itself. And an agent that stopped is not done
// while a subagent it sent off still works, or has just finished and woken
// it: Claude Code stops before a subagent in the background is through.
func withTasks(main sighting, act activity) (domain.AgentState, string) {
	state, message, busy := domain.TasksState(act.tasks)
	switch {
	case main.state == domain.AgentBlocked:
	case busy && state == domain.AgentBlocked:
		return state, message
	case main.state == domain.AgentIdle && (busy || act.pending):
		return domain.AgentWorking, ""
	}
	return main.state, main.message
}

// watched reports whether someone is looking at a pane: its window has
// focus in a session that a client is showing, in a terminal that has the
// desktop's focus.
func (a *agentService) watched(sess *domain.Session, pane domain.PaneID) bool {
	if !a.server.Watched(sess.ID()) {
		return false
	}
	w, ok := sess.Focused()
	return ok && w.Pane == pane
}

// forget drops a pane that has exited.
func (a *agentService) forget(pane domain.PaneID) {
	delete(a.reported, pane)
	delete(a.activity, pane)
	delete(a.seen, pane)
	for key := range a.seq {
		if key.pane == pane {
			delete(a.seq, key)
		}
	}
}

// changes returns the list of agents if it differs from the one clients
// were last sent, and remembers it as sent. With it come the agents that
// have just come to need someone: blocked, or done unseen.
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

// notifyAbout picks the client to raise a desktop notification about an
// agent that needs someone: the most recently active, since that is the
// terminal in front of whoever uses floe, and asking every client would
// raise one notification per terminal. It reports false when nobody needs
// telling, because that client shows the agent's window in a terminal
// with the desktop's focus.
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

// list returns the agents as clients were last told.
func (a *agentService) list() []domain.WindowInfo {
	return a.sent
}
