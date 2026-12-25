package domain

// Event is something the server tells a client.
type Event interface {
	event()
}

// LayoutChanged carries the new state of the client's session.
type LayoutChanged struct {
	Snapshot Snapshot
}

// Supersedes reports the session whose whole state ev carries, if any, so a
// lagging client can skip it when a newer one follows. Only layouts qualify;
// every other event matters on its own or in order.
func Supersedes(ev Event) (SessionID, bool) {
	if l, ok := ev.(LayoutChanged); ok {
		return l.Snapshot.Session, true
	}
	return 0, false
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
// Every client gets it on connecting and after any change, attached or not.
type AgentsChanged struct {
	Agents []WindowInfo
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
	Said string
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
func (AgentNeedsYou) event()   {}
func (AgentStep) event()       {}
func (PromptFollowed) event()  {}
func (PassAnswer) event()      {}
