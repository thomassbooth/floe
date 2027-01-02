package domain

import "github.com/thomassbooth/floe/internal/heard"

// Event is something the server tells a client.
type Event interface {
	event()
}

// LayoutChanged carries the new state of the client's session.
type LayoutChanged struct {
	Snapshot Snapshot
}

// Whole names what an event carries the whole state of: a session's layout,
// or the list of sessions, of agents or of jobs.
type Whole struct {
	of      wholeOf
	session SessionID
}

type wholeOf int

const (
	wholeLayout wholeOf = iota + 1
	wholeSessions
	wholeAgents
	wholeJobs
)

// Supersedes reports what ev carries the whole state of, if anything, so a
// lagging client can skip it when a newer one follows, and what is kept for
// one that reads nothing stays small. Every other event matters on its own or
// in order.
func Supersedes(ev Event) (Whole, bool) {
	switch ev := ev.(type) {
	case LayoutChanged:
		return Whole{of: wholeLayout, session: ev.Snapshot.Session}, true
	case SessionsChanged:
		return Whole{of: wholeSessions}, true
	case AgentsChanged:
		return Whole{of: wholeAgents}, true
	case JobsChanged:
		return Whole{of: wholeJobs}, true
	}
	return Whole{}, false
}

// SessionsChanged lists every session after any of them changed.
type SessionsChanged struct {
	Sessions []SessionInfo
	// Current is the session the client is attached to.
	Current SessionID
}

// ClipboardSet asks the client to put Text, copied by a program in its
// session, on its clipboard.
type ClipboardSet struct {
	Text string
}

// CommandFailed reports a failed command sent without asking for its
// result, or, with a nil Command, a server problem no command caused.
type CommandFailed struct {
	Command Command
	Err     error
}

// Detached is the last event a client receives. Err is set when a failure
// caused it.
type Detached struct {
	Err error
}

// AgentsChanged lists every window with a coding agent, in every session.
// A client that watches gets it at once and after any change, attached or not.
type AgentsChanged struct {
	Agents []WindowInfo
}

// JobsChanged lists every job with its tasks. A client that watches gets
// it as it does AgentsChanged. Long prompts and reports are cut short, and NeedsYou
// and Quiet are left to the client, which knows of the agents.
type JobsChanged struct {
	Jobs []Job
}

// AgentNeedsYou asks a client to notify the desktop of an agent that just
// became blocked or done unseen. Only the client in front of the user gets it
// (see Server.ClientToNotify), so each agent raises one notification however
// many are connected.
type AgentNeedsYou struct {
	Agent WindowInfo
}

// PromptFollowed tells the client that sent a PromptAgent with Follow what
// became of the prompt, after its result and whenever that changes.
type PromptFollowed struct {
	Pane PaneID
	// Started is set while a turn is known that the prompt started, or that may
	// take it in.
	Started bool
	// Over is set once there is no more to follow: that turn is over and the agent
	// and its subagents rest, or it is blocked, or gone.
	Over bool
	// Agent is the window's agent as it was then.
	Agent Agent
	// Said is the last thing the agent said, once Over, if its harness tells.
	Said heard.Text
	// Unsure is set, once Over, if what the agent said may be about something else that it
	// was asked, or began by itself. Said is empty then.
	Unsure bool
}

// PassAnswer asks the client that told of a request to pass the answer on to the
// agent, and to say with an AnswerPassed what came of it.
type PassAnswer struct {
	// ID is that of the answer, for the AnswerPassed.
	ID string
	// Conversation, Child and Request are as the client told them.
	Conversation, Child, Request string
	// Answers has one for each item of the question.
	Answers []Answer
}

func (LayoutChanged) event()   {}
func (SessionsChanged) event() {}
func (ClipboardSet) event()    {}
func (CommandFailed) event()   {}
func (Detached) event()        {}
func (AgentsChanged) event()   {}
func (JobsChanged) event()     {}
func (AgentNeedsYou) event()   {}
func (AgentStep) event()       {}
func (PromptFollowed) event()  {}
func (PassAnswer) event()      {}
