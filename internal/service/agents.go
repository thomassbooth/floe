package service

import (
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// agentService merges two views of each pane's agent: its own reports from
// hooks, which are exact and win, and what the host sees on screen, for agents
// that report nothing. Hooks do not run for everything (Claude Code runs none
// when escape cuts a turn short or a question is declined), so a sure sign of a
// new state on screen stands until the agent's next report.
type agentService struct {
	server *domain.Server
	now    func() time.Time
	after  func(time.Duration) <-chan time.Time
	// activity is what each agent reported about its subagents.
	reported map[domain.PaneID]sighting
	activity map[domain.PaneID]activity
	// seq is each stream's latest order number, kept after the agent exits so a
	// late report from it is still dropped.
	seq  map[stream]int64
	seen map[domain.PaneID]sighting
	// calls are the tool calls each agent has open, oldest first.
	calls map[domain.PaneID][]openCall
	// sent is what clients were last sent.
	sent []domain.WindowInfo
	// timer fires when the subagent that finished longest ago may be due to go.
	timer <-chan time.Time
}

// taskLinger is how long a finished subagent stays listed. It does not go by
// prompts, since a background subagent that finishes prompts the agent itself.
const taskLinger = time.Minute

type sighting struct {
	kind    string
	state   domain.AgentState
	message string
	// branch, dir and path come only from the watcher; agents do not report
	// them.
	branch, dir, path string
	// dialog also comes from the watcher only.
	dialog *domain.Dialog
}

type activity struct {
	tasks []domain.Task
	// pending is set when a subagent finished while the agent was idle: the
	// agent wakes up to take in what it found, so it is not done yet.
	pending bool
}

// stream is the agent in a pane or, with a task ID, one of its subagents. Each
// runs its own hooks, so reports are only in order within a stream.
type stream struct {
	pane domain.PaneID
	task string
}

func newAgentService(server *domain.Server, now func() time.Time, after func(time.Duration) <-chan time.Time) *agentService {
	return &agentService{
		server:   server,
		now:      now,
		after:    after,
		reported: make(map[domain.PaneID]sighting),
		activity: make(map[domain.PaneID]activity),
		seq:      make(map[stream]int64),
		seen:     make(map[domain.PaneID]sighting),
		calls:    make(map[domain.PaneID][]openCall),
	}
}

// report returns the session whose window changed, if one did.
func (a *agentService) report(r domain.ReportAgent) (*domain.Session, bool, error) {
	sess, ok := a.server.SessionForPane(r.Pane)
	if !ok {
		return nil, false, errWindowGone
	}
	// Even from a report that was overtaken, as calls made side by side are.
	a.noteCall(r)
	if r.Task == nil || r.Task.ID != "" {
		key := stream{pane: r.Pane}
		if r.Task != nil {
			key.task = r.Task.ID
		}
		if last, ok := a.seq[key]; ok && r.Seq < last {
			return sess, a.update(sess, r.Pane), nil // overtaken by a later report
		}
		a.seq[key] = r.Seq
	}
	if r.Task != nil {
		if !a.taskReported(r.Pane, *r.Task) {
			return nil, false, nil
		}
		if r.Task.State == domain.AgentIdle && r.Task.ID != "" {
			a.endCalls(r.Pane, func(c openCall) bool { return c.task == r.Task.ID })
		}
	} else {
		a.agentReported(r)
	}
	a.scheduleExpiry()
	fresh := r.Task == nil && (r.NewConversation || r.State == domain.AgentNone)
	changed := fresh && sess.DescribeAgent(r.Pane, "")
	return sess, a.update(sess, r.Pane) || changed, nil
}

func (a *agentService) agentReported(r domain.ReportAgent) {
	if r.State == domain.AgentNone {
		delete(a.reported, r.Pane)
		delete(a.activity, r.Pane)
		delete(a.calls, r.Pane)
		return
	}
	if r.State == domain.AgentIdle {
		a.endCalls(r.Pane, func(c openCall) bool { return c.task == "" })
	}
	a.reported[r.Pane] = sighting{kind: r.Kind, state: r.State, message: r.Message}
	act := a.activity[r.Pane]
	// Whatever the agent says next, it has taken in what its subagents
	// found.
	act.pending = false
	if r.NewConversation {
		act.tasks = domain.ForgetFinished(act.tasks, a.now())
		a.forgetStreams(r.Pane, act.tasks)
	}
	if r.Settled {
		act.tasks = domain.SettleTasks(act.tasks, r.Running, a.now())
	}
	a.activity[r.Pane] = act
}

// taskReported reports false when there is no agent to own the report, so a
// late one from an exited agent does not wait for the next agent in the pane.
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

func (a *agentService) due() <-chan time.Time {
	return a.timer
}

func (a *agentService) scheduleExpiry() {
	if a.timer != nil {
		return // set for a subagent that finished earlier
	}
	var first time.Time
	for _, act := range a.activity {
		for _, t := range act.tasks {
			if t.Finished() && (first.IsZero() || t.Since.Before(first)) {
				first = t.Since
			}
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
	for pane, act := range a.activity {
		kept := domain.ForgetFinished(act.tasks, by)
		if len(kept) == len(act.tasks) {
			continue
		}
		act.tasks = kept
		a.activity[pane] = act
		a.forgetStreams(pane, kept)
		if sess, ok := a.server.SessionForPane(pane); ok && a.update(sess, pane) {
			changed = append(changed, sess)
		}
	}
	a.scheduleExpiry()
	return changed
}

// forgetStreams keeps order numbers from piling up over a long session. A
// report later than taskLinger is rare, and settled when the agent next stops.
func (a *agentService) forgetStreams(pane domain.PaneID, kept []domain.Task) {
	for key := range a.seq {
		if key.pane == pane && key.task != "" && !slices.ContainsFunc(kept, func(t domain.Task) bool { return t.ID == key.task }) {
			delete(a.seq, key)
		}
	}
}

// sighted returns the session whose window changed, if one did.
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
		delete(a.calls, n.Pane)
	}
	before, sawIt := a.seen[n.Pane]
	if n.Agent == domain.AgentNone {
		delete(a.seen, n.Pane)
	} else {
		a.seen[n.Pane] = sighting{kind: n.Text, state: n.Agent, branch: n.Branch, dir: n.Dir, path: n.Path, dialog: n.Dialog}
	}
	// Only a change from what was seen before is news: the screen still shows
	// the agent at rest for a moment after a hook says it took a prompt.
	if r, ok := a.reported[n.Pane]; ok && n.Sure && sawIt && before.state != n.Agent &&
		n.Agent != domain.AgentNone && r.state != n.Agent {
		r.state, r.message = n.Agent, ""
		a.reported[n.Pane] = r
	}
	return sess, a.update(sess, n.Pane)
}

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
	q, _ := a.question(pane)
	if q != nil && now.state != domain.AgentBlocked {
		// The hooks can miss that it asks, as when a call made alongside ends.
		now.state, now.message = domain.AgentBlocked, ""
	}
	if now.kind == "" && now.state != domain.AgentNone {
		now.kind = "agent"
	}
	changed := sess.SetAgent(pane, now.kind, now.state, now.message, a.now(), a.watched(sess, pane))
	changed = sess.SetPlace(pane, seen.branch, seen.dir, seen.path) || changed
	changed = sess.SetTasks(pane, act.tasks) || changed
	return sess.SetQuestion(pane, q) || changed
}

// withTasks: a subagent waiting for an answer holds the agent up too, and a
// stopped agent is not done while a subagent still works or has just woken
// it. Claude Code stops before a background subagent is through.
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

// watched means the pane's window has focus in a session a client shows, in
// a terminal that has the desktop's focus.
func (a *agentService) watched(sess *domain.Session, pane domain.PaneID) bool {
	if !a.server.Watched(sess.ID()) {
		return false
	}
	w, ok := sess.Focused()
	return ok && w.Pane == pane
}

func (a *agentService) forget(pane domain.PaneID) {
	delete(a.reported, pane)
	delete(a.activity, pane)
	delete(a.seen, pane)
	delete(a.calls, pane)
	for key := range a.seq {
		if key.pane == pane {
			delete(a.seq, key)
		}
	}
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
