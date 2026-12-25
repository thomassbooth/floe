package lifecycle

import (
	"cmp"
	"fmt"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

// Happening is an event that came of an observation, and what was known then of
// the agent it happened to, which may be forgotten since.
type Happening struct {
	// At is when it happened, which can be before others that are known already.
	At    time.Time
	Event agent.Event
	Agent agent.ID
	// Parent is the agent that started this one, as far as is known by now, or "".
	Parent agent.ID
	// Child is the harness's ID for a child, or "" for any other agent.
	Child   string
	Window  string
	Harness string
	// Turn names the turn of the agent that this is about, or "". It stays the same
	// if the agent moves.
	Turn string
	// Tool is that of a call that began or ended.
	Tool string
	// Said is the last thing the agent said in a turn that ended, if known.
	Said string
	// Moved is set where nothing happened to the agent itself: it only came to be
	// known whose child it is, and goes on there as another execution.
	Moved bool
}

func (s *step) happening(ev agent.Event) Happening {
	id := agentOf(ev)
	h := Happening{At: s.at, Event: ev, Agent: id, Moved: s.moving}
	if r := s.whose.runs[id]; r != nil {
		h.Parent, h.Child = cmp.Or(r.parent, r.inside.Execution.Agent), r.child.child
		h.Window, h.Harness = r.window, r.harness
	}
	switch ev := ev.(type) {
	case agent.TurnStarted:
		h.Turn = turnLabel(ev.Turn)
	case agent.TurnCompleted, agent.TurnFailed, agent.TurnInterrupted, agent.TurnOver:
		h.Turn = s.turns[id].label
	case agent.ToolStarted:
		h.Turn, h.Tool = s.turns[id].label, ev.Call.Tool
	case agent.ToolEnded:
		h.Turn, h.Tool = s.turns[id].label, s.turns[id].toolName(ev.Call)
	case agent.InputRequested, agent.PermissionRequested, agent.AttentionRequested:
		if s.turns[id].active {
			h.Turn = s.turns[id].label
		}
	}
	return h
}

func turnLabel(t agent.TurnID) string {
	return fmt.Sprintf("%d.%d", t.Execution.Number, t.Number)
}

func agentOf(ev agent.Event) agent.ID {
	switch ev := ev.(type) {
	case agent.AgentStarted:
		return ev.Execution.Agent
	case agent.ExecutionStarted:
		return ev.Execution.Agent
	case agent.ExecutionExited:
		return ev.Execution.Agent
	case agent.AgentRetired:
		return ev.Agent
	case agent.TurnStarted:
		return ev.Turn.Execution.Agent
	case agent.TurnCompleted:
		return ev.Turn.Execution.Agent
	case agent.TurnFailed:
		return ev.Turn.Execution.Agent
	case agent.TurnInterrupted:
		return ev.Turn.Execution.Agent
	case agent.TurnOver:
		return ev.Turn.Execution.Agent
	case agent.ToolStarted:
		return ev.Turn.Execution.Agent
	case agent.ToolEnded:
		return ev.Turn.Execution.Agent
	case agent.InputRequested:
		return ev.Execution.Agent
	case agent.PermissionRequested:
		return ev.Execution.Agent
	case agent.AttentionRequested:
		return ev.Execution.Agent
	case agent.RequestResolved:
		return ev.Execution.Agent
	case agent.RequestWithdrawn:
		return ev.Execution.Agent
	case agent.RequestClosed:
		return ev.Execution.Agent
	}
	return ""
}
