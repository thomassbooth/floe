package service

import (
	"maps"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agentdialog"
	"github.com/thomassbooth/floe/internal/domain"
)

// taskLinger is how long a finished subagent stays listed. It does not go by
// prompts, since a background subagent that finishes prompts the agent itself.
const taskLinger = time.Minute

// agentTrack is all that is known of the agent in one pane, from two views of
// it: its own reports from hooks, which are exact and win, and what the host
// sees on screen, for agents that report nothing. Hooks do not run for
// everything (Claude Code before 2.1.335 runs none when escape cuts a turn short
// or a question is declined), so a sure sign of a new state on screen stands until the
// agent's next report.
//
// Its methods return the track as it is next and change nothing in place, as
// clients' snapshots share its tasks.
type agentTrack struct {
	// said is what the agent last reported of itself, with no state if it has
	// not. tasks, pending and calls come from its reports too.
	said  statement
	tasks []domain.Task
	// conversation is the one the agent reports from, if it says. nested are
	// those of agents it runs itself, kept after it exits as they may outlive
	// it, oldest first.
	conversation string
	nested       []string
	// pending is set when a subagent finished while the agent was idle: the
	// agent wakes up to take in what it found, so it is not done yet.
	pending bool
	// calls are the tool calls it has open, oldest first.
	calls []openCall
	// seen is what the screen last showed, with no state if no known agent.
	seen sighting
	// seq is the latest order number of the agent, under "", and of each
	// subagent, under its ID. Each runs its own hooks, so reports are only in
	// order within one. It is kept after the agent exits, so a late report
	// from it is still dropped.
	seq map[string]int64
}

type statement struct {
	kind    string
	state   domain.AgentState
	message string
}

type sighting struct {
	kind              string
	state             domain.AgentState
	branch, dir, path string
	dialog            *domain.Dialog
}

type reportOutcome int

const (
	reportTaken reportOutcome = iota
	// reportOvertaken by a later one: only the calls in it count.
	reportOvertaken
	// reportOrphaned is about a subagent of no agent, so a late one from an
	// exited agent does not wait for the next agent in the pane.
	reportOrphaned
	// reportNested is from an agent that the pane's own runs.
	reportNested
)

func (t agentTrack) report(r domain.ReportAgent, now time.Time) (agentTrack, reportOutcome) {
	t, own := t.own(r)
	if !own {
		return t, reportNested
	}
	// Even from a report that was overtaken, as calls made side by side are.
	t = t.noteCall(r)
	if r.Task == nil || r.Task.ID != "" {
		from := ""
		if r.Task != nil {
			from = r.Task.ID
		}
		if last, ok := t.seq[from]; ok && r.Seq < last {
			return t, reportOvertaken
		}
		t.seq = maps.Clone(t.seq)
		if t.seq == nil {
			t.seq = make(map[string]int64)
		}
		t.seq[from] = r.Seq
	}
	switch {
	case r.Task == nil:
		return t.agentReported(r, now), reportTaken
	case t.said.state == domain.AgentNone:
		return t, reportOrphaned
	}
	return t.taskReported(*r.Task, now), reportTaken
}

// maxNested bounds the conversations remembered as nested.
const maxNested = 32

// own reports whether r is from the pane's own agent. Another conversation is
// a nested agent's if it starts while the agent's own goes on. One whose start
// went unheard is taken for the agent's, so that it is never ignored for good.
func (t agentTrack) own(r domain.ReportAgent) (agentTrack, bool) {
	starts := r.NewConversation && r.Task == nil
	nested := slices.Contains(t.nested, r.Conversation)
	switch {
	case r.Conversation == "" || r.Conversation == t.conversation:
		return t, true
	case t.conversation == "":
		return t, starts || !nested
	case nested:
		return t, false
	case starts && !r.Replaces:
		t.nested = append(slices.Clone(t.nested), r.Conversation)
		t.nested = t.nested[max(0, len(t.nested)-maxNested):]
		return t, false
	}
	return t, true
}

func (t agentTrack) agentReported(r domain.ReportAgent, now time.Time) agentTrack {
	if r.State == domain.AgentNone {
		return t.exited()
	}
	if r.State == domain.AgentIdle {
		t = t.endCalls(func(c openCall) bool { return c.task == "" })
	}
	if r.Conversation != "" {
		t.conversation = r.Conversation
	}
	t.said = statement{kind: r.Kind, state: r.State, message: r.Message}
	// Whatever the agent says next, it has taken in what its subagents
	// found.
	t.pending = false
	if r.NewConversation {
		t = t.forgetFinished(now)
	}
	if r.Settled {
		t.tasks = domain.SettleTasks(t.tasks, r.Running, now)
	}
	return t
}

func (t agentTrack) taskReported(r domain.TaskReport, now time.Time) agentTrack {
	before := slices.IndexFunc(t.tasks, func(x domain.Task) bool { return x.ID == r.ID && r.ID != "" })
	wasRunning := before >= 0 && !t.tasks[before].Finished()
	t.tasks = domain.UpdateTasks(t.tasks, r, now)
	if r.State != domain.AgentIdle {
		return t
	}
	if (wasRunning || before < 0) && t.said.state == domain.AgentIdle {
		t.pending = true
	}
	if r.ID != "" {
		t = t.endCalls(func(c openCall) bool { return c.task == r.ID })
	}
	return t
}

func (t agentTrack) sighted(n domain.PaneNotice, now time.Time) agentTrack {
	if n.AtPrompt {
		// Back at the shell, so the agent has exited, even if it never
		// said so.
		t = t.exited()
	}
	before := t.seen.state
	t.seen = sighting{}
	if n.Agent == domain.AgentNone {
		return t
	}
	t.seen = sighting{kind: n.Text, state: n.Agent, branch: n.Branch, dir: n.Dir, path: n.Path, dialog: n.Dialog}
	// Only a change from what was seen before is news: the screen still shows
	// the agent at rest for a moment after a hook says it took a prompt.
	if t.said.state == domain.AgentNone || !n.Sure || before == domain.AgentNone || before == n.Agent {
		return t
	}
	if t.said.state != n.Agent {
		if n.Agent == domain.AgentIdle {
			t.tasks = domain.InterruptTasks(t.tasks, now)
		}
		t.said.state, t.said.message = n.Agent, ""
	}
	if before == domain.AgentBlocked {
		// The window asks for one of them at a time, and now for none.
		t.tasks = domain.UnblockTasks(t.tasks, now)
	}
	return t
}

// exited leaves what the screen shows to the watcher, which sees for itself.
func (t agentTrack) exited() agentTrack {
	return agentTrack{seen: t.seen, seq: t.seq, nested: t.nested}
}

// forgetFinished drops the subagents that had finished by the given time.
//
// Their order numbers go too, so as not to pile up over a long session. A
// report later than taskLinger is rare, and settled when the agent next stops.
func (t agentTrack) forgetFinished(by time.Time) agentTrack {
	t.tasks = domain.ForgetFinished(t.tasks, by)
	t.seq = maps.Clone(t.seq)
	maps.DeleteFunc(t.seq, func(from string, _ int64) bool {
		return from != "" && !slices.ContainsFunc(t.tasks, func(x domain.Task) bool { return x.ID == from })
	})
	return t
}

// firstFinished is when the subagent that finished longest ago did, or zero.
func (t agentTrack) firstFinished() time.Time {
	var first time.Time
	for _, x := range t.tasks {
		if x.Finished() && (first.IsZero() || x.Since.Before(first)) {
			first = x.Since
		}
	}
	return first
}

// agent is what to show of it all. The window itself knows the rest: since
// when, whether anyone has seen it and what the agent says it is doing.
func (t agentTrack) agent() domain.Agent {
	now := t.said
	if now.state == domain.AgentNone {
		now = statement{kind: t.seen.kind, state: t.seen.state}
	} else {
		if now.kind == "" {
			now.kind = t.seen.kind
		}
		now.state, now.message = t.withTasks()
	}
	q, _ := t.question()
	if q != nil && now.state != domain.AgentBlocked {
		// The hooks can miss that it asks, as when a call made alongside ends.
		now.state, now.message = domain.AgentBlocked, ""
	}
	if now.state == domain.AgentNone {
		return domain.Agent{}
	}
	if now.kind == "" {
		now.kind = "agent"
	}
	return domain.Agent{
		Kind: now.kind, State: now.state, Message: now.message,
		Branch: t.seen.branch, Dir: t.seen.dir, Path: t.seen.path,
		Tasks: t.tasks, Question: q,
	}
}

// withTasks: a subagent waiting for an answer holds the agent up too, and a
// stopped agent is not done while a subagent still works or has just woken
// it. Claude Code stops before a background subagent is through.
func (t agentTrack) withTasks() (domain.AgentState, string) {
	state, message, busy := domain.TasksState(t.tasks)
	switch {
	case t.said.state == domain.AgentBlocked:
	case busy && state == domain.AgentBlocked:
		return state, message
	case t.said.state == domain.AgentIdle && (busy || t.pending):
		return domain.AgentWorking, ""
	}
	return t.said.state, t.said.message
}

// maxCalls bounds the calls kept for a pane, as not every one is reported
// over: Claude Code runs no hook for a call that was declined.
const maxCalls = 32

// openCall is a tool call that may be what the agent's window asks about.
type openCall struct {
	domain.ToolCall
	// task is the ID of the subagent making it, or "" for the agent itself.
	task string
}

func (t agentTrack) noteCall(r domain.ReportAgent) agentTrack {
	task := ""
	if r.Task != nil {
		task = r.Task.ID
	}
	if r.Call != nil {
		calls := append(slices.Clone(t.calls), openCall{ToolCall: *r.Call, task: task})
		t.calls = calls[max(0, len(calls)-maxCalls):]
	}
	if r.CallEnded != "" {
		t = t.endCalls(func(c openCall) bool { return c.ID == r.CallEnded })
	}
	return t
}

func (t agentTrack) endCalls(ended func(openCall) bool) agentTrack {
	t.calls = slices.DeleteFunc(slices.Clone(t.calls), ended)
	return t
}

// driver goes by the kind seen on the screen, as the dialog was read for that.
func (t agentTrack) driver() (agentdialog.Driver, bool) {
	return agentdialog.For(t.seen.kind)
}

// question returns what the agent asks, if its window shows a dialog that fits
// a call of its own. One that fits a subagent's as well could be either's, so
// it counts as neither.
func (t agentTrack) question() (q *domain.Question, call string) {
	d := t.seen.dialog
	driver, ok := t.driver()
	if d == nil || !ok {
		return nil, ""
	}
	for _, c := range slices.Backward(t.calls) {
		asked, ok := driver.Question(c.ToolCall, *d)
		switch {
		case !ok:
		case c.task != "":
			return nil, ""
		case q == nil:
			q, call = asked, c.ID
		}
	}
	return q, call
}
