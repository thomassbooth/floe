package domain

import (
	"slices"
	"time"
)

// Limits so a runaway hook cannot flood the sidebar or the wire.
const (
	// maxAgentPlace exceeds what the sidebar shows, so the stored name of a
	// branch or directory is the full one.
	maxAgentPlace        = 128
	maxSubagentKind      = 32
	maxSubagentID        = 64
	maxSubagentDescribed = 80
	maxSubagents         = 8
)

// Subagent is one that a coding agent started, such as a Claude Code
// Explore agent.
type Subagent struct {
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
func (s Subagent) Finished() bool { return s.State == AgentIdle }

// Equal reports whether s and o say the same about a subagent.
func (s Subagent) Equal(o Subagent) bool {
	return s.ID == o.ID && s.Kind == o.Kind && s.Description == o.Description &&
		s.State == o.State && s.Failed == o.Failed && s.Message == o.Message && s.Since.Equal(o.Since)
}

// cleanSubagents returns the subagents as a window keeps them. It leaves out the
// oldest finished ones while there are more than maxSubagents, then the oldest of
// any. The result is never shared, since a snapshot sent to clients may hold it.
func cleanSubagents(subagents []Subagent) []Subagent {
	if len(subagents) == 0 {
		return nil
	}
	out := slices.Clone(subagents)
	for len(out) > maxSubagents {
		i := max(slices.IndexFunc(out, Subagent.Finished), 0)
		out = slices.Delete(out, i, i+1)
	}
	for i, s := range out {
		s.ID = CleanAgentText(s.ID, maxSubagentID)
		s.Kind = CleanAgentText(s.Kind, maxSubagentKind)
		s.Description = CleanAgentText(s.Description, maxSubagentDescribed)
		s.Failed = s.Failed && s.Finished()
		if s.Message = CleanAgentText(s.Message, maxAgentMessage); s.State != AgentBlocked && !s.Failed {
			s.Message = ""
		}
		out[i] = s
	}
	return out
}
