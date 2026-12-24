package ui

import (
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// This is what the client knows of every machine at once, for the sidebar, the
// list of agents, the counts and the next agent.

// several reports whether there are machines to tell apart. Without a saved one,
// and with floe --remote, all is as it is with just one.
func (m Model) several() bool { return len(m.list.Machines) > 0 }

// around returns each machine once: this one, then the others in the order of
// the list, so that none moves when another is opened. Of two entries that are one machine it has the open one, or else the
// first that is connected.
func (m Model) around() []*view {
	if !m.several() {
		return []*view{m.view}
	}
	all := []*view{m.home()}
	for _, s := range m.list.Machines {
		if v := m.views[s.ID]; v != nil {
			all = append(all, v)
		}
	}
	var out []*view
	for _, v := range all {
		i := slices.IndexFunc(out, func(o *view) bool { return m.oneMachine(o, v) })
		switch {
		case i < 0:
			out = append(out, v)
		case v == m.view, out[i] != m.view && m.troubleOf(out[i]) != "" && m.troubleOf(v) == "":
			out[i] = v
		}
	}
	return out
}

// oneMachine reports whether two entries lead to the same one.
func (m Model) oneMachine(a, b *view) bool {
	host := func(v *view) domain.MachineID {
		if v.id == "" {
			return m.list.Here
		}
		return v.host
	}
	return a == b || host(a).Same(host(b))
}

// shownAs is the entry that the sidebar has for a machine.
func (m Model) shownAs(v *view) *view {
	for _, o := range m.around() {
		if m.oneMachine(o, v) {
			return o
		}
	}
	return v
}

// nameOf is what the user calls a machine, or "" with nothing to tell it from.
func (m Model) nameOf(v *view) string {
	if v.id == "" && m.several() {
		return hereName()
	}
	return v.machine.Name
}

// agentAt is an agent on one of the machines.
type agentAt struct {
	on *view
	domain.WindowInfo
}

// since is by the clock here.
func (a agentAt) since() time.Time {
	if a.Agent.Since.IsZero() {
		return a.Agent.Since
	}
	return a.Agent.Since.Add(-a.on.clockAhead)
}

func on(v *view, list []domain.WindowInfo) []agentAt {
	out := make([]agentAt, len(list))
	for i, w := range list {
		out[i] = agentAt{on: v, WindowInfo: w}
	}
	return out
}

// allAgents leaves out those of a machine that is not connected: they may have
// moved on, and nobody can go to them.
func (m Model) allAgents() []agentAt {
	if !m.several() {
		return on(m.view, m.agents)
	}
	var out []agentAt
	for _, v := range m.around() {
		if m.troubleOf(v) == "" {
			out = append(out, on(v, v.agents)...)
		}
	}
	return out
}

func infos(list []agentAt) []domain.WindowInfo {
	out := make([]domain.WindowInfo, len(list))
	for i, a := range list {
		out[i] = a.WindowInfo
	}
	return out
}

// nextAgent returns the one after the agent in front that most needs someone, in
// the order that Server.NextAgent has on one machine.
func (m Model) nextAgent() (agentAt, bool) {
	waiting := slices.DeleteFunc(m.allAgents(), func(a agentAt) bool { return !a.Agent.Attention() })
	if len(waiting) == 0 {
		return agentAt{}, false
	}
	waiting = sortAgents(waiting)
	focused, _ := m.snap.FocusedWindow()
	i := slices.IndexFunc(waiting, func(a agentAt) bool { return a.on == m.view && a.Pane == focused.Pane })
	return waiting[(i+1)%len(waiting)], true
}

// tellAside has a machine that is not on the screen know whether the user is at
// this terminal, so that it tells this one of agents that need them.
func (m Model) tellAside(b Backend) {
	if b != nil {
		b.Apply(domain.TerminalFocus{Focused: !m.blurred, Aside: true})
	}
}

// tellFocus is for the terminal gaining or losing desktop focus.
func (m Model) tellFocus() {
	m.backend.Apply(domain.TerminalFocus{Focused: !m.blurred})
	for _, v := range m.views {
		if v != m.view {
			m.tellAside(v.link)
		}
	}
}

// changesNothing reports whether an event of a machine that is not on the screen
// leaves the screen as it is, so that a busy one costs no drawing here.
func (m Model) changesNothing(v *view, from Backend, ev domain.Event) bool {
	switch ev := ev.(type) {
	case domain.LayoutChanged:
		return from == v.backend && !m.goingTo(v)
	case domain.SessionsChanged:
		return slices.EqualFunc(v.sessions.Sessions, ev.Sessions, func(a, b domain.SessionInfo) bool { return a.ID == b.ID })
	case domain.AgentsChanged:
		same := domain.WindowInfo.Equal
		if !m.agentsOpen() && !m.sidebarShown() {
			// Only the counts and a question can show.
			same = func(a, b domain.WindowInfo) bool {
				return a.Pane == b.Pane && a.Agent.Status() == b.Agent.Status() && (a.Agent.State != domain.AgentBlocked || a.Equal(b))
			}
		}
		return v.agentsKnown && slices.EqualFunc(v.agents, ev.Agents, same)
	}
	return false
}
