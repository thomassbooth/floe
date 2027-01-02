package domain

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/thomassbooth/floe/internal/heard"
)

// AgentState is what a coding agent in a window, such as Claude Code, is doing.
type AgentState int

const (
	// AgentNone means no known agent is running.
	AgentNone AgentState = iota
	// AgentIdle is an agent waiting for a prompt.
	AgentIdle
	// AgentWorking is an agent busy with a task.
	AgentWorking
	// AgentBlocked is an agent waiting for an answer, such as approval of a command.
	AgentBlocked
	// AgentQuiet is an agent that no longer does anything to be seen, where
	// nothing tells whether it waits for a prompt or for an answer.
	AgentQuiet
)

var agentStateNames = []string{"none", "idle", "working", "blocked", "quiet"}

// String names the state as the CLI and the docs do.
func (s AgentState) String() string {
	if int(s) < len(agentStateNames) {
		return agentStateNames[s]
	}
	return fmt.Sprintf("AgentState(%d)", int(s))
}

// ParseAgentState reads a state that an agent can report, named as String names
// it. None reports AgentQuiet, which is what floe makes of silence.
func ParseAgentState(name string) (AgentState, error) {
	if i := slices.Index(agentStateNames, name); i >= 0 && AgentState(i) != AgentQuiet {
		return AgentState(i), nil
	}
	return AgentNone, fmt.Errorf("unknown agent state %q (want idle, working or blocked)", name)
}

// FailureKind says what it takes for work that failed to go well.
type FailureKind int

const (
	FailureUnknown FailureKind = iota
	// FailurePassing takes only time, as when a model is overloaded.
	FailurePassing
	// FailureLimited is a usage limit, which resets.
	FailureLimited
	// FailureNeedsPerson is about the account: signing in, paying or access.
	FailureNeedsPerson
)

var failureKindNames = []string{"unknown", "passing", "limited", "needs_person"}

// String names the kind as the CLI and the docs do.
func (k FailureKind) String() string {
	if k >= 0 && int(k) < len(failureKindNames) {
		return failureKindNames[k]
	}
	return fmt.Sprintf("FailureKind(%d)", int(k))
}

// ErrAgentBlocked refuses a prompt to an agent that is waiting for an
// answer: typing into its question could answer it by mistake.
var ErrAgentBlocked = errors.New("the agent is waiting for an answer")

// ErrOnlyUser refuses an agent that would approve what an agent asks.
var ErrOnlyUser = errors.New("only the user can answer that, not an agent: tell them what it asks")

// ErrAgentQuiet refuses a prompt to an agent that may be waiting for an answer.
var ErrAgentQuiet = errors.New("the agent is quiet, and may be waiting for an answer")

// asksLeader is the status of an agent, and of its task, that asks its leader.
const asksLeader = "asks leader"

// quietWorthTelling is how long an agent must have been at work for someone to
// be told that it went quiet. Starting up or opening a menu looks like work too.
const quietWorthTelling = 10 * time.Second

// Limits so a runaway hook cannot flood the status bar or the wire.
const (
	maxAgentKind    = 32
	maxAgentMessage = 240
	maxAgentAbout   = 240
)

// Agent is what floe knows about a coding agent running in a window.
type Agent struct {
	// Kind names the agent, such as "claude" or "codex".
	Kind  string
	State AgentState
	// Failed is set while an idle agent's last turn is one that failed, until
	// its next. It can take a prompt like any other, so this is no state.
	Failed bool
	// Failure is the kind of that failure.
	Failure FailureKind
	// Resets is when the limit of one that is FailureLimited is lifted, or zero
	// if unknown.
	Resets time.Time
	// Message says what a blocked agent is asking, why a failed one failed, or "checking"
	// for one that is Checked, which is "reviewing" if it is Reviewed.
	Message heard.Text
	// Checked is set while the agent rests and shows as at work all the same, as floe checks
	// the task that it says is done, and Reviewed with it while another agent reviews that.
	Checked, Reviewed bool
	Since             time.Time
	// Unseen is set when the agent finished, failed or went quiet after some
	// work while no one was looking.
	// Focusing the window clears it.
	Unseen bool
	// Branch is the git branch where the agent runs, or "" if unknown.
	Branch heard.Text
	// Dir is the name of the directory where the agent runs, "~" for the
	// home directory. It is set only when there is no Branch.
	Dir heard.Text
	// Path is that directory's absolute path, with or without a Branch, or
	// "" if unknown.
	Path heard.Text
	// About is the agent's own sentence on what it is doing, for the user and
	// for other agents, whom a window's short name tells too little.
	About heard.Text
	// Prompt is what a person last asked of it, or "" if its harness does not
	// tell. It is for the user alone: other agents are only told About.
	Prompt heard.Text
	// Subagents are its subagents, oldest first: those running and those
	// that finished a short while ago.
	Subagents []Subagent
	// Question is what a blocked agent asks, or nil unless floe is sure of
	// it and can give the answer.
	Question heard.Heard[*Question]
	// AsksLeader is set while what a blocked agent asks is for the agent that leads it
	// to answer, and not for the user.
	AsksLeader bool
	// Hushed is set while the user is not to be called for what an agent shows. If it asks, its
	// leader may have asked them already, or they were called for the question before. If it
	// is done, that was a task of which its leader hears.
	Hushed bool
}

// Equal reports whether a and b say the same about an agent.
func (a Agent) Equal(b Agent) bool {
	return a.Kind == b.Kind && a.State == b.State && a.Failed == b.Failed && a.Failure == b.Failure &&
		a.Resets.Equal(b.Resets) && a.Message == b.Message && a.Checked == b.Checked && a.Reviewed == b.Reviewed &&
		a.Since.Equal(b.Since) && a.Unseen == b.Unseen && a.Branch == b.Branch && a.Dir == b.Dir && a.Path == b.Path &&
		a.About == b.About && a.Prompt == b.Prompt && SameQuestion(a.Question, b.Question) && a.AsksLeader == b.AsksLeader && a.Hushed == b.Hushed &&
		slices.EqualFunc(a.Subagents, b.Subagents, Subagent.Equal)
}

// Active reports whether there is an agent at all.
func (a Agent) Active() bool { return a.State != AgentNone }

// Done reports whether the agent finished a task that no one has looked at yet.
func (a Agent) Done() bool { return a.State == AgentIdle && !a.Failed && a.Unseen }

// AsksUser reports whether the agent waits for an answer that the user has to give.
func (a Agent) AsksUser() bool { return a.State == AgentBlocked && !a.AsksLeader }

// ForUser is the agent as the user is to see it at a glance: one that asks its leader is
// at work.
func (a Agent) ForUser() Agent {
	if a.State != AgentBlocked || !a.AsksLeader {
		return a
	}
	a.State, a.Message, a.Question, a.AsksLeader = AgentWorking, heard.Text{}, heard.Heard[*Question]{}, false
	a.Subagents = slices.Clone(a.Subagents)
	for i := range a.Subagents {
		if s := &a.Subagents[i]; s.State == AgentBlocked {
			s.State, s.Message = AgentWorking, heard.Text{}
		}
	}
	return a
}

// Attention reports whether the agent asks the user something, or is done, failed or
// quiet and unseen.
func (a Agent) Attention() bool {
	return a.AsksUser() || (a.State == AgentIdle || a.State == AgentQuiet) && a.Unseen
}

// Calls reports whether the user is to be called for the agent, which was as before says.
func (a Agent) Calls(before Agent) bool {
	return a.Attention() && !a.Hushed && (a.Status() != before.Status() || before.Hushed)
}

// Status is a summary for people: "blocked", "asks leader", "failed", "done",
// "quiet", "working" or "idle", or "" for no agent.
func (a Agent) Status() string {
	switch {
	case !a.Active():
		return ""
	case a.State == AgentBlocked && a.AsksLeader:
		return asksLeader
	case a.Failed:
		return "failed"
	case a.Done():
		return "done"
	}
	return a.State.String()
}

// CleanAgentText trims agent text to one line of at most max runes, with
// nothing in it that a terminal it is printed in could act on.
func CleanAgentText(s string, max int) string {
	s = shown(strings.Join(strings.Fields(s), " "))
	if r := []rune(s); len(r) > max {
		s = string(r[:max-1]) + "…"
	}
	return s
}

// lineOf is CleanAgentText to a length, for what was heard.
func lineOf(most int) func(string) string {
	return func(s string) string { return CleanAgentText(s, most) }
}

// shown is s without what does not show: the control characters that
// begin a terminal's sequences among them.
func shown(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
}

// maxAnswer is far more than anyone writes at the end of a turn.
const maxAnswer = 1 << 16

// CleanAnswer keeps the lines of what an agent said, but no control characters,
// which a terminal could act on.
func CleanAnswer(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxAnswer {
		s = string(r[:maxAnswer-1]) + "…"
	}
	return s
}

// SetAgent records what the agent in pane's window is doing, the zero Agent
// once it has gone, and reports whether the window changed. An agent that
// stops working, or fails, while not watched becomes unseen until the window is
// focused.
// The window keeps track of Since, Unseen, About, AsksLeader and Hushed, so those of next are
// ignored.
func (s *Session) SetAgent(pane PaneID, next Agent, now time.Time, watched bool) bool {
	id, ok := s.panes[pane]
	if !ok {
		return false
	}
	w := s.windows[id]
	old := w.Agent
	next.Since, next.Unseen, next.About = old.Since, old.Unseen, old.About
	next.AsksLeader = old.AsksLeader && next.State == AgentBlocked
	next.Hushed = old.Hushed && next.State == old.State && !next.Failed
	next.Kind = CleanAgentText(next.Kind, maxAgentKind)
	next.Prompt = next.Prompt.Trimmed(lineOf(maxAgentAbout))
	// The path is kept as it is, since a shortened one leads nowhere.
	next.Branch = next.Branch.Trimmed(lineOf(maxAgentPlace))
	next.Dir = next.Dir.Trimmed(lineOf(maxAgentPlace))
	next.Failed = next.Failed && next.State == AgentIdle
	if !next.Failed {
		next.Failure = FailureUnknown
	}
	if next.Failure != FailureLimited {
		next.Resets = time.Time{}
	}
	if next.State != AgentBlocked {
		next.Question = heard.Heard[*Question]{}
	}
	next.Checked = next.Checked && next.State == AgentWorking
	next.Reviewed = next.Reviewed && next.Checked
	switch {
	case next.State == AgentBlocked || next.Failed:
		next.Message = next.Message.Trimmed(lineOf(maxAgentMessage))
	case next.Reviewed:
		next.Message = heard.Outside(TaskReviewing.String())
	case next.Checked:
		next.Message = heard.Outside(TaskChecking.String())
	default:
		next.Message = heard.Text{}
	}
	if SameQuestion(next.Question, old.Question) {
		next.Question = old.Question
	}
	next.Subagents = cleanSubagents(next.Subagents)
	if next.State != old.State || next.Failed != old.Failed {
		next.Since = now
		switch {
		case next.Failed, next.State == AgentIdle && old.State == AgentWorking:
			next.Unseen = !watched
		case next.State == AgentQuiet && old.State == AgentWorking:
			next.Unseen = !watched && now.Sub(old.Since) >= quietWorthTelling
		case next.State != AgentIdle, old.Failed:
			next.Unseen = false
		}
	}
	if !next.Active() {
		next = Agent{}
	}
	if next.Equal(old) {
		return false
	}
	w.Agent = next
	return true
}

// DescribeAgent records what the agent in pane's window says it is doing, or
// with no text forgets it, and reports whether the window changed. A window
// with no agent has nothing to describe.
func (s *Session) DescribeAgent(pane PaneID, about heard.Text) bool {
	id, ok := s.panes[pane]
	if !ok {
		return false
	}
	w := s.windows[id]
	about = about.Trimmed(lineOf(maxAgentAbout))
	if !w.Agent.Active() || about == w.Agent.About {
		return false
	}
	w.Agent.About = about
	return true
}

// AskLeader records whether what the blocked agent in pane's window asks is for its leader,
// or else whether it is hushed, and reports whether the window changed.
func (s *Session) AskLeader(pane PaneID, leader, hushed bool) bool {
	id, ok := s.panes[pane]
	if !ok {
		return false
	}
	w := s.windows[id]
	if w.Agent.State != AgentBlocked {
		return false
	}
	changed := w.Agent.AsksLeader != leader || w.Agent.Hushed != hushed
	w.Agent.AsksLeader, w.Agent.Hushed = leader, hushed
	return changed
}

// HushDone has the user not called for the agent in pane's window, which is done, and reports
// whether the window changed.
func (s *Session) HushDone(pane PaneID) bool {
	id, ok := s.panes[pane]
	if !ok {
		return false
	}
	w := s.windows[id]
	if !w.Agent.Done() || w.Agent.Hushed {
		return false
	}
	w.Agent.Hushed = true
	return true
}

// MarkSeen clears the unseen mark of a window's agent and reports whether
// the window changed.
func (s *Session) MarkSeen(id WindowID) bool {
	w, ok := s.windows[id]
	if !ok || !w.Agent.Unseen {
		return false
	}
	w.Agent.Unseen = false
	return true
}

// WindowInfo describes a window in any session, for scripts and the agent list.
type WindowInfo struct {
	Session     SessionID
	SessionName string
	Window      WindowID
	Pane        PaneID
	// Page is as in Window.
	Page PageID
	// Label is the window's name, or its title when it has none.
	Label heard.Text
	Agent Agent
	// Leader is as in Window.
	Leader PaneID
	// Sandbox is as in Window, and Mark what the window shows of it.
	Sandbox Sandbox
	Mark    SandboxMark
}

// Equal reports whether w and o are the same.
func (w WindowInfo) Equal(o WindowInfo) bool {
	return w.Session == o.Session && w.SessionName == o.SessionName && w.Window == o.Window &&
		w.Pane == o.Pane && w.Page == o.Page && w.Label == o.Label && w.Leader == o.Leader && w.Sandbox == o.Sandbox && w.Mark == o.Mark &&
		w.Agent.Equal(o.Agent)
}

// Target names the window for the CLI: "session:window".
func (w WindowInfo) Target() string {
	return fmt.Sprintf("%s:%d", w.SessionName, w.Window)
}

// Asks puts a question from w's window in the words that tell another agent who asks, as it
// would else take the question for its user's, whose word counts for more.
func (w WindowInfo) Asks(question string) string {
	return fmt.Sprintf("[A question from another agent, %s in floe window %s, and not from the user. "+
		"Answer it in your last message, which is all it gets to see. Change nothing for it, and do not ask other agents.]\n\n%s",
		cmp.Or(w.Agent.Kind, "one"), w.Target(), question)
}

// Windows describes every window in every session, by session and then window.
func (s *Server) Windows() []WindowInfo {
	var out []WindowInfo
	for _, sess := range s.Sessions() {
		ids := make([]WindowID, 0, len(sess.windows))
		for id := range sess.windows {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			out = append(out, sess.info(sess.windows[id]))
		}
	}
	return out
}

func (s *Session) info(w *Window) WindowInfo {
	label := heard.From(w.NameFrom, w.Name)
	if w.Name == "" {
		label = heard.From(w.TitleFrom, w.Title)
	}
	return WindowInfo{
		Session:     s.ID(),
		SessionName: s.Name(),
		Window:      w.ID,
		Pane:        w.Pane,
		Page:        w.Page,
		Label:       label,
		Agent:       w.Agent,
		Leader:      w.Leader,
		Sandbox:     w.Sandbox,
		Mark:        s.mark(w),
	}
}

// WindowOfPane describes the window with a pane.
func (s *Server) WindowOfPane(pane PaneID) (WindowInfo, bool) {
	sess, ok := s.SessionForPane(pane)
	if !ok {
		return WindowInfo{}, false
	}
	return sess.info(sess.windows[sess.panes[pane]]), true
}

// Agents is Windows limited to those with an agent.
func (s *Server) Agents() []WindowInfo {
	return slices.DeleteFunc(s.Windows(), func(w WindowInfo) bool { return !w.Agent.Active() })
}

// NextAgent picks the agent after current that most needs someone: blocked
// first, then failed, then quiet, as that may be waiting for an answer, then done,
// all but the first only if unseen, each longest waiting first, wrapping around.
// It reports false when no agent wants attention.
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
		switch {
		case a.State == AgentBlocked:
			return 0
		case a.Failed:
			return 1
		case a.State == AgentQuiet:
			return 2
		}
		return 3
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
