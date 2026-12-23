package domain

import (
	"slices"
	"time"
)

// Limits so a runaway hook cannot flood the sidebar or the wire.
const (
	// maxAgentPlace exceeds what the sidebar shows, so the stored name of a
	// branch or directory is the full one.
	maxAgentPlace    = 128
	maxTaskKind      = 32
	maxTaskID        = 64
	maxTaskDescribed = 80
	maxTasks         = 8
)

// Task is a subagent that a coding agent started, such as a Claude Code
// Explore agent.
type Task struct {
	// ID is empty until a report names it, since an agent may announce a
	// subagent before it has one.
	ID          string
	Kind        string
	Description string
	// State is AgentIdle once the subagent has finished.
	State AgentState
	// Message says what a blocked subagent is asking.
	Message string
	Since   time.Time
	// Background subagents go on when the agent stops or is interrupted.
	Background bool
}

// Finished reports whether the subagent is done.
func (t Task) Finished() bool { return t.State == AgentIdle }

// Equal reports whether t and o say the same about a subagent.
func (t Task) Equal(o Task) bool {
	return t.ID == o.ID && t.Kind == o.Kind && t.Description == o.Description &&
		t.State == o.State && t.Message == o.Message && t.Since.Equal(o.Since) &&
		t.Background == o.Background
}

// TaskReport is what an agent says about one of its subagents.
type TaskReport struct {
	// An empty ID announces a new subagent not yet named.
	ID          string
	Kind        string
	Description string
	State       AgentState
	Message     string
	Background  bool
	// Trailing marks news of something the subagent began earlier, such as
	// the end of a tool call. It may come after the subagent has finished,
	// and then does not mean that it is running again.
	Trailing bool
}

// UpdateTasks applies a report to an agent's subagents. It never changes
// tasks in place, since a snapshot sent to clients may share them.
//
// A report goes to the subagent with its ID, else to the oldest unnamed one
// still running of the same kind and description, since agents start
// subagents in the order they announced them, else to a new subagent.
func UpdateTasks(tasks []Task, r TaskReport, now time.Time) []Task {
	r.ID = CleanAgentText(r.ID, maxTaskID)
	r.Kind = CleanAgentText(r.Kind, maxTaskKind)
	r.Description = CleanAgentText(r.Description, maxTaskDescribed)
	r.Message = CleanAgentText(r.Message, maxAgentMessage)

	i := -1
	if r.ID != "" {
		i = slices.IndexFunc(tasks, func(t Task) bool { return t.ID == r.ID })
	}
	if i < 0 && r.ID != "" {
		i = slices.IndexFunc(tasks, func(t Task) bool {
			return t.ID == "" && !t.Finished() && t.Kind == r.Kind && (r.Description == "" || t.Description == r.Description)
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
	t.Background = t.Background || r.Background
	if r.Trailing && t.Finished() {
		r.State = t.State
	}
	if r.State != t.State {
		t.State = r.State
		t.Since = now
	}
	t.Message = ""
	if r.State == AgentBlocked {
		t.Message = r.Message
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

// ForgetFinished returns the subagents without those that had finished by
// the given time.
func ForgetFinished(tasks []Task, by time.Time) []Task {
	out := slices.DeleteFunc(slices.Clone(tasks), func(t Task) bool { return t.Finished() && !t.Since.After(by) })
	if len(out) == 0 {
		return nil
	}
	return out
}

// SettleTasks marks every subagent not in running as finished, adding any
// in running floe had not heard of. An interrupted agent stops without
// reporting its subagents done, and without this they would look busy forever.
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

// InterruptTasks finishes the subagents that an interrupted agent takes with
// it.
func InterruptTasks(tasks []Task, now time.Time) []Task {
	out := slices.Clone(tasks)
	for i, t := range out {
		if !t.Finished() && !t.Background {
			out[i].State, out[i].Message, out[i].Since = AgentIdle, "", now
		}
	}
	return out
}

// UnblockTasks sets the subagents that wait for an answer to work again.
func UnblockTasks(tasks []Task, now time.Time) []Task {
	out := slices.Clone(tasks)
	for i, t := range out {
		if t.State == AgentBlocked {
			out[i].State, out[i].Message, out[i].Since = AgentWorking, "", now
		}
	}
	return out
}

// TasksState sums up the subagents: blocked with its question if one is
// blocked, else working if one runs. It reports false when neither holds.
func TasksState(tasks []Task) (AgentState, string, bool) {
	if i := slices.IndexFunc(tasks, func(t Task) bool { return t.State == AgentBlocked }); i >= 0 {
		return AgentBlocked, tasks[i].Message, true
	}
	if slices.ContainsFunc(tasks, func(t Task) bool { return t.State == AgentWorking }) {
		return AgentWorking, "", true
	}
	return AgentNone, "", false
}
