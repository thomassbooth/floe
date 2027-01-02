package lifecycle

import (
	"cmp"
	"github.com/thomassbooth/floe/internal/observed"
	"slices"

	"github.com/thomassbooth/floe/internal/agent"
)

// Agent returns an agent that is not retired, as it is now.
func (l *Lifecycle) Agent(id agent.ID) (agent.Agent, bool) { return l.agents.Agent(id) }

// AllIn returns the live agents in a window, whoever runs them, in the order
// they came.
func (l *Lifecycle) AllIn(window string) []agent.ID {
	return idsOf(l.whose.windows[window], func(*run) bool { return true })
}

// Conversation is the harness's ID for the one an agent is in, or "".
func (l *Lifecycle) Conversation(id agent.ID) string {
	if r := l.whose.runs[id]; r != nil {
		return r.conversation
	}
	return ""
}

// Spoken reports whether an agent has had a turn in the conversation it is in. One
// without any may not be there to go back to.
func (l *Lifecycle) Spoken(id agent.ID) bool {
	t, in := l.turns[id], l.Conversation(id)
	return t != nil && t.last > 0 && in != "" && t.conversation == in
}

// Failure reports whether an agent's last turn failed, and why as far as known. It is
// over once another turn starts, or another conversation: nothing in that failed.
func (l *Lifecycle) Failure(id agent.ID) (why agent.Failure, failed bool) {
	a, ok := l.agents.Agent(id)
	if !ok || a.Execution.Turn.State != agent.Failed {
		return agent.Failure{}, false
	}
	if in := l.turns[id].conversation; in != "" && in != l.Conversation(id) {
		return agent.Failure{}, false
	}
	return a.Execution.Turn.Failure, true
}

// Waits reports whether an agent rests for what it left running, which is no
// agent, to end: its last turn said so, and it has had none since.
func (l *Lifecycle) Waits(id agent.ID) bool {
	t := l.turns[id]
	return t != nil && !t.active && t.waits
}

// ChildID is the harness's ID for a child, or "" for any other agent.
func (l *Lifecycle) ChildID(id agent.ID) string {
	if r := l.whose.runs[id]; r != nil {
		return r.child.child
	}
	return ""
}

// Calls returns the harness's IDs of the calls an agent has open, oldest first, and
// then of those that it asks about but that are not known to have begun.
func (l *Lifecycle) Calls(id agent.ID) []agent.ToolCallID {
	a, ok := l.agents.Agent(id)
	if !ok {
		return nil
	}
	var out []agent.ToolCallID
	for _, c := range a.Execution.Turn.Tools {
		for _, open := range l.turns[id].tools {
			if open.id == c.ID && !slices.Contains(out, open.call) {
				out = append(out, open.call)
			}
		}
	}
	for _, ask := range l.turns[id].asks {
		if call := ask.what.Call; call != "" && !slices.Contains(out, call) {
			out = append(out, call)
		}
	}
	return out
}

// RunByAnother reports whether who's process is that of a live agent that runs
// inside another's execution.
func (l *Lifecycle) RunByAnother(who observed.Origin) bool {
	r := l.whose.runs[l.whose.seats[seatOf(who)]]
	return who.Process.Known() && r != nil && !r.over && r.inside != agent.Place{}
}

// Origin is evidence enough to tell a live agent by, for an observation that
// does not come from its harness.
func (l *Lifecycle) Origin(id agent.ID) observed.Origin {
	r := l.whose.runs[id]
	if r == nil {
		return observed.Origin{}
	}
	return observed.Origin{
		Process: r.seat.process, Shared: r.seat.conversation != "", Conversation: cmp.Or(r.seat.conversation, r.conversation),
		Window: r.window, Harness: r.harness, Sandbox: r.sandbox,
	}
}

// Asking returns the open request that who's harness calls by a name.
func (l *Lifecycle) Asking(who observed.Origin, name agent.RequestID) (agent.Need, bool) {
	r := l.whose.talking(who)
	if who.Process.Known() {
		r = l.whose.runs[l.whose.seats[seatOf(who)]]
	}
	if r != nil && who.Child != "" {
		r = l.whose.runs[l.whose.children[childKey{lead: r.id.Agent, child: who.Child}]]
	}
	if r == nil || r.over || name == "" {
		return agent.Need{}, false
	}
	a, _ := l.agents.Agent(r.id.Agent)
	for _, open := range l.turns[r.id.Agent].asks {
		for _, q := range a.Execution.Requests {
			if open.what.Request == name && q.ID == open.id {
				return agent.Need{Agent: r.id.Agent, Request: q}, true
			}
		}
	}
	return agent.Need{}, false
}
