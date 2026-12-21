package domain

// Event is something the server tells a client.
type Event interface {
	event()
}

// LayoutChanged carries the new state of the client's session after windows
// were added, removed, moved, resized or refocused, or the client switched
// sessions.
type LayoutChanged struct {
	Snapshot Snapshot
}

// Supersedes reports the session whose whole state ev carries, if any. A
// newer event for the same session makes ev stale, so a client that has
// fallen behind can skip it: only layouts qualify, since every other event
// matters on its own or in order.
func Supersedes(ev Event) (SessionID, bool) {
	if l, ok := ev.(LayoutChanged); ok {
		return l.Snapshot.Session, true
	}
	return 0, false
}

// SessionsChanged lists every session after one was created, renamed,
// removed or changed its windows.
type SessionsChanged struct {
	Sessions []SessionInfo
	// Current is the session the client is attached to.
	Current SessionID
}

// ClipboardSet asks the client to put Text on its clipboard, because a
// program in the client's session copied it.
type ClipboardSet struct {
	Text string
}

// CommandFailed reports a command that could not be carried out, when the
// client sent it without asking for its result. It also reports problems
// on the server that no command caused, such as a session failing to
// start; Command is nil then.
type CommandFailed struct {
	Command Command
	Err     error
}

// Detached is the last event a client receives: it is no longer attached to
// any session. Err is set when this happened because of a failure.
type Detached struct {
	Err error
}

// AgentsChanged lists every window with a coding agent in it, in every
// session. Every client gets it when it connects, then after any of them
// changed, attached or not.
type AgentsChanged struct {
	Agents []WindowInfo
}

// AgentNeedsYou asks a client to raise a desktop notification about an
// agent that has just become blocked or done unseen. Only the most
// recently active client gets it, so one agent raises one notification
// however many terminals are attached.
type AgentNeedsYou struct {
	Agent WindowInfo
}

func (LayoutChanged) event()   {}
func (SessionsChanged) event() {}
func (ClipboardSet) event()    {}
func (CommandFailed) event()   {}
func (Detached) event()        {}
func (AgentsChanged) event()   {}
func (AgentNeedsYou) event()   {}
