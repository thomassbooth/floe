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
	// ID is the agent's own for it.
	ID          string
	Kind        string
	Description string
	// State is AgentIdle once the subagent has finished.
	State AgentState
	// Failed is set for a finished one whose work failed.
	Failed bool
	// Message says what a blocked subagent is asking, or why a failed one failed.
	Message string
	Since   time.Time
}

// Finished reports whether the subagent is done, or failed.
func (t Task) Finished() bool { return t.State == AgentIdle }

// Equal reports whether t and o say the same about a subagent.
func (t Task) Equal(o Task) bool {
	return t.ID == o.ID && t.Kind == o.Kind && t.Description == o.Description &&
		t.State == o.State && t.Failed == o.Failed && t.Message == o.Message && t.Since.Equal(o.Since)
}

// cleanTasks returns the subagents as a window keeps them. It leaves out the
// oldest finished ones while there are more than maxTasks, then the oldest of
// any. The result is never shared, since a snapshot sent to clients may hold it.
func cleanTasks(tasks []Task) []Task {
	if len(tasks) == 0 {
		return nil
	}
	out := slices.Clone(tasks)
	for len(out) > maxTasks {
		i := max(slices.IndexFunc(out, Task.Finished), 0)
		out = slices.Delete(out, i, i+1)
	}
	for i, t := range out {
		t.ID = CleanAgentText(t.ID, maxTaskID)
		t.Kind = CleanAgentText(t.Kind, maxTaskKind)
		t.Description = CleanAgentText(t.Description, maxTaskDescribed)
		t.Failed = t.Failed && t.Finished()
		if t.Message = CleanAgentText(t.Message, maxAgentMessage); t.State != AgentBlocked && !t.Failed {
			t.Message = ""
		}
		out[i] = t
	}
	return out
}
