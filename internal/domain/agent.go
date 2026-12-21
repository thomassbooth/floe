package domain

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// AgentState is what a coding agent in a window, such as Claude Code, is
// doing.
type AgentState int

const (
	// AgentNone means no agent is known to be running in the window.
	AgentNone AgentState = iota
	// AgentIdle is an agent waiting for a prompt.
	AgentIdle
	// AgentWorking is an agent busy with a task.
	AgentWorking
	// AgentBlocked is an agent waiting for someone to answer it, such as
	// to approve a command.
	AgentBlocked
)

var agentStateNames = []string{"none", "idle", "working", "blocked"}

// String names the state as the CLI and the docs do.
func (s AgentState) String() string {
	if int(s) < len(agentStateNames) {
		return agentStateNames[s]
	}
	return fmt.Sprintf("AgentState(%d)", int(s))
}

// ParseAgentState reads a state named as String names it.
func ParseAgentState(name string) (AgentState, error) {
	if i := slices.Index(agentStateNames, name); i >= 0 {
		return AgentState(i), nil
	}
	return AgentNone, fmt.Errorf("unknown agent state %q (want idle, working or blocked)", name)
}

// ErrAgentBlocked refuses a prompt to an agent that is waiting for an
// answer: typing into its question could answer it by mistake.
var ErrAgentBlocked = errors.New("the agent is waiting for an answer")

// Limits on what an agent may report, so a runaway hook cannot flood the
// status bar or the wire.
const (
	maxAgentKind    = 32
	maxAgentMessage = 240
)

// Agent is what floe knows about a coding agent running in a window.
type Agent struct {
	// Kind names the agent, such as "claude" or "codex".
	Kind  string
	State AgentState
	// Message says what a blocked agent is asking, when it said.
	Message string
	// Since is when the agent entered its state.
	Since time.Time
	// Unseen is set when the agent finished working while no one was
	// looking at its window. Focusing the window clears it.
	Unseen bool
	// Branch is the git branch checked out where the agent runs, or ""
	// when it runs outside a repository or floe cannot tell.
	Branch string
	// Tasks are the subagents it started, oldest first: those still
	// running, and those that finished since its latest prompt.
	Tasks []Task
}

// Equal reports whether a and b say the same about an agent.
func (a Agent) Equal(b Agent) bool {
	return a.Kind == b.Kind && a.State == b.State && a.Message == b.Message &&
		a.Since.Equal(b.Since) && a.Unseen == b.Unseen && a.Branch == b.Branch &&
		slices.EqualFunc(a.Tasks, b.Tasks, func(x, y Task) bool {
			return x.ID == y.ID && x.Kind == y.Kind && x.Description == y.Description &&
				x.State == y.State && x.Message == y.Message && x.Since.Equal(y.Since)
		})
}

// Active reports whether there is an agent at all.
func (a Agent) Active() bool { return a.State != AgentNone }

// Done reports whether the agent finished a task that no one has looked at
// yet.
func (a Agent) Done() bool { return a.State == AgentIdle && a.Unseen }

// Attention reports whether the agent wants someone: it is blocked, or done
// and unseen.
func (a Agent) Attention() bool { return a.State == AgentBlocked || a.Done() }

// Status is a one-word summary for people: "blocked", "done", "working" or
// "idle", or "" for no agent.
func (a Agent) Status() string {
	switch {
	case !a.Active():
		return ""
	case a.Done():
		return "done"
	}
	return a.State.String()
}

// CleanAgentText trims what an agent reported to one printable line of at
// most max runes.
func CleanAgentText(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		s = string(r[:max-1]) + "…"
	}
	return s
}

// SetAgent records what the agent in pane's window is doing, at now.
// watched says whether someone is looking at the window: an agent that
// stops working while no one is becomes unseen until the window is
// focused. It reports whether the window changed.
func (s *Session) SetAgent(pane PaneID, kind string, state AgentState, message string, now time.Time, watched bool) bool {
	id, ok := s.panes[pane]
	if !ok {
		return false
	}
	w := s.windows[id]
	old := w.Agent
	next := old
	next.Kind = CleanAgentText(kind, maxAgentKind)
	next.State = state
	next.Message = ""
	if state == AgentBlocked {
		next.Message = CleanAgentText(message, maxAgentMessage)
	}
	if state != old.State {
		next.Since = now
		switch {
		case state == AgentIdle && old.State == AgentWorking:
			next.Unseen = !watched
		case state != AgentIdle:
			next.Unseen = false
		}
	}
	if state == AgentNone {
		next = Agent{}
	}
	if next.Equal(old) {
		return false
	}
	w.Agent = next
	return true
}

// SetBranch records the git branch the agent in pane's window works on,
// which SetAgent leaves as it was. It reports whether the window changed.
// A window with no agent has no branch.
func (s *Session) SetBranch(pane PaneID, branch string) bool {
	id, ok := s.panes[pane]
	if !ok {
		return false
	}
	w := s.windows[id]
	if !w.Agent.Active() {
		branch = ""
	}
	branch = CleanAgentText(branch, maxAgentBranch)
	if branch == w.Agent.Branch {
		return false
	}
	w.Agent.Branch = branch
	return true
}

// SetTasks records the subagents of the agent in pane's window, which
// SetAgent leaves as they were. It reports whether the window changed. A
// window with no agent has no subagents.
func (s *Session) SetTasks(pane PaneID, tasks []Task) bool {
	id, ok := s.panes[pane]
	if !ok {
		return false
	}
	w := s.windows[id]
	if !w.Agent.Active() || len(tasks) == 0 {
		tasks = nil
	}
	next := w.Agent
	next.Tasks = tasks
	if next.Equal(w.Agent) {
		return false
	}
	w.Agent = next
	return true
}

// MarkSeen clears the unseen mark of a window's agent, as when someone
// looks at it. It reports whether the window changed.
func (s *Session) MarkSeen(id WindowID) bool {
	w, ok := s.windows[id]
	if !ok || !w.Agent.Unseen {
		return false
	}
	w.Agent.Unseen = false
	return true
}

// WindowInfo describes a window in any session, for scripts and for the
// list of agents.
type WindowInfo struct {
	Session     SessionID
	SessionName string
	Window      WindowID
	Pane        PaneID
	// Label is the window's name, or its title when it has none.
	Label string
	Agent Agent
}

// Equal reports whether w and o describe the same window in the same way.
func (w WindowInfo) Equal(o WindowInfo) bool {
	return w.Session == o.Session && w.SessionName == o.SessionName && w.Window == o.Window &&
		w.Pane == o.Pane && w.Label == o.Label && w.Agent.Equal(o.Agent)
}

// Target names the window for the CLI: "session:window".
func (w WindowInfo) Target() string {
	return fmt.Sprintf("%s:%d", w.SessionName, w.Window)
}

// Windows describes every window in every session, by session and then
// window.
func (s *Server) Windows() []WindowInfo {
	var out []WindowInfo
	for _, sess := range s.Sessions() {
		ids := make([]WindowID, 0, len(sess.windows))
		for id := range sess.windows {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			w := sess.windows[id]
			label := w.Name
			if label == "" {
				label = w.Title
			}
			out = append(out, WindowInfo{
				Session:     sess.ID(),
				SessionName: sess.Name(),
				Window:      w.ID,
				Pane:        w.Pane,
				Label:       label,
				Agent:       w.Agent,
			})
		}
	}
	return out
}

// Agents describes every window with an agent in it, by session and then
// window.
func (s *Server) Agents() []WindowInfo {
	return slices.DeleteFunc(s.Windows(), func(w WindowInfo) bool { return !w.Agent.Active() })
}

// NextAgent picks the agent that most needs someone, after the window
// current: blocked agents first, then those done and unseen, each group
// longest waiting first. Pressing it again moves on to the next, wrapping
// around. It reports false when no agent wants attention.
func (s *Server) NextAgent(current PaneID) (WindowInfo, bool) {
	var waiting []WindowInfo
	for _, w := range s.Agents() {
		if w.Agent.Attention() {
			waiting = append(waiting, w)
		}
	}
	if len(waiting) == 0 {
		return WindowInfo{}, false
	}
	rank := func(a Agent) int {
		if a.State == AgentBlocked {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(waiting, func(a, b WindowInfo) int {
		return cmp.Or(
			cmp.Compare(rank(a.Agent), rank(b.Agent)),
			a.Agent.Since.Compare(b.Agent.Since),
		)
	})
	i := slices.IndexFunc(waiting, func(w WindowInfo) bool { return w.Pane == current })
	return waiting[(i+1)%len(waiting)], true
}
