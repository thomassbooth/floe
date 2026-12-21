package domain

import (
	"slices"
	"time"
)

// Limits on an agent's activity, so a runaway hook cannot flood the
// sidebar or the wire.
const (
	maxAgentDoing    = 80
	maxTaskKind      = 32
	maxTaskID        = 64
	maxTaskDescribed = 80
	// maxTasks is how many subagents an agent keeps; the oldest finished
	// ones make way first.
	maxTasks = 8
)

// Task is a subagent that a coding agent started to work on part of its
// job, such as one Claude Code sends to explore the code.
type Task struct {
	// ID is the agent's own name for the subagent. It is empty until a
	// report says it, since an agent may announce a subagent before the
	// subagent has one.
	ID string
	// Kind is what sort of subagent it is, such as "Explore".
	Kind string
	// Description says in a few words what it was asked to do.
	Description string
	// State is AgentWorking or AgentBlocked while it runs, and AgentIdle
	// once it has finished.
	State AgentState
	// Message says what a blocked subagent is asking.
	Message string
	// Doing says what it is doing now, or what it found once finished.
	Doing string
	// Since is when it entered its state.
	Since time.Time
}

// Finished reports whether the subagent is done with its job.
func (t Task) Finished() bool { return t.State == AgentIdle }

// TaskReport is what an agent says about one of its subagents.
type TaskReport struct {
	// ID names the subagent. An empty ID announces a new subagent whose
	// ID the agent does not know yet.
	ID          string
	Kind        string
	Description string
	// State is the subagent's state, AgentIdle once it has finished.
	State   AgentState
	Message string
	// Doing, when set, replaces what the subagent is doing.
	Doing string
}

// UpdateTasks applies a report about a subagent to an agent's subagents
// and returns them. It never changes tasks in place, since they may be
// shared with a snapshot already sent to clients.
//
// A report with an ID goes to the subagent with that ID. Failing that, it
// names a subagent announced earlier without an ID: the oldest such one
// of the same kind and, when the report has one, the same description,
// because agents start subagents in the order they announced them.
// Failing that too, it is a subagent floe has not heard of.
func UpdateTasks(tasks []Task, r TaskReport, now time.Time) []Task {
	r.ID = CleanAgentText(r.ID, maxTaskID)
	r.Kind = CleanAgentText(r.Kind, maxTaskKind)
	r.Description = CleanAgentText(r.Description, maxTaskDescribed)
	r.Message = CleanAgentText(r.Message, maxAgentMessage)
	r.Doing = CleanAgentText(r.Doing, maxAgentDoing)

	i := -1
	if r.ID != "" {
		i = slices.IndexFunc(tasks, func(t Task) bool { return t.ID == r.ID })
	}
	if i < 0 && r.ID != "" {
		i = slices.IndexFunc(tasks, func(t Task) bool {
			return t.ID == "" && t.Kind == r.Kind && (r.Description == "" || t.Description == r.Description)
		})
	}

	out := slices.Clone(tasks)
	if i < 0 {
		out = append(out, Task{ID: r.ID, Kind: r.Kind, Description: r.Description, State: r.State, Since: now})
		i = len(out) - 1
	}
	t := out[i]
	if t.ID == "" {
		t.ID = r.ID
	}
	if t.Kind == "" {
		t.Kind = r.Kind
	}
	if t.Description == "" {
		t.Description = r.Description
	}
	if r.State != t.State {
		t.State = r.State
		t.Since = now
	}
	t.Message = ""
	if r.State == AgentBlocked {
		t.Message = r.Message
	}
	if r.Doing != "" {
		t.Doing = r.Doing
	}
	out[i] = t
	return trimTasks(out)
}

// trimTasks drops the oldest finished subagents while there are more than
// maxTasks, then the oldest of any.
func trimTasks(tasks []Task) []Task {
	for len(tasks) > maxTasks {
		i := slices.IndexFunc(tasks, Task.Finished)
		if i < 0 {
			i = 0
		}
		tasks = slices.Delete(tasks, i, i+1)
	}
	return tasks
}

// ForgetFinished returns the subagents still running, as when an agent
// starts on a new prompt and what it did for the last one is past.
func ForgetFinished(tasks []Task) []Task {
	out := slices.DeleteFunc(slices.Clone(tasks), Task.Finished)
	if len(out) == 0 {
		return nil
	}
	return out
}

// SettleTasks returns the subagents once an agent has said which of them
// are still running: those it names keep running, and are added if floe
// had not heard of them, while every other one has finished. An agent may
// stop without saying first that its subagents did, as when someone
// interrupts it, and without this they would look busy for ever.
func SettleTasks(tasks []Task, running []TaskReport, now time.Time) []Task {
	ids := make(map[string]bool, len(running))
	for _, r := range running {
		r.ID = CleanAgentText(r.ID, maxTaskID)
		if r.ID == "" {
			continue
		}
		r.State = AgentWorking
		if i := slices.IndexFunc(tasks, func(t Task) bool { return t.ID == r.ID }); i >= 0 && tasks[i].State == AgentBlocked {
			// Waiting for an answer is running too.
			r.State, r.Message = AgentBlocked, tasks[i].Message
		}
		tasks = UpdateTasks(tasks, r, now)
		ids[r.ID] = true
	}
	out := slices.Clone(tasks)
	for i, t := range out {
		if !t.Finished() && (t.ID == "" || !ids[t.ID]) {
			t.State, t.Message, t.Since = AgentIdle, "", now
			out[i] = t
		}
	}
	return out
}

// TasksState sums up the subagents for the window they run in: blocked
// when one is waiting for an answer, with its question, or else working
// when one is still running. It reports false when none is doing either.
func TasksState(tasks []Task) (AgentState, string, bool) {
	if i := slices.IndexFunc(tasks, func(t Task) bool { return t.State == AgentBlocked }); i >= 0 {
		return AgentBlocked, tasks[i].Message, true
	}
	if slices.ContainsFunc(tasks, func(t Task) bool { return t.State == AgentWorking }) {
		return AgentWorking, "", true
	}
	return AgentNone, "", false
}
