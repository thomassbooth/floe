package domain

import "github.com/thomassbooth/floe/internal/lifecycle"

// Command is a request from a client, applied by the service. Window
// commands act on the client's session, and a zero window ID or Window
// means the focused window.
type Command interface {
	command()
}

// Result is what came of a command, for a client that asked to hear.
type Result struct {
	Err error
	// Windows answers ListWindows, and CreateWindow with the window it opened.
	Windows []WindowInfo
	// Session answers ListWindows with the most recently used session,
	// which a script means when it names a window without a session.
	Session SessionID
	// Sessions answers ListSessions, and a Detached CreateSession with the
	// session it made.
	Sessions []SessionInfo
	// ClientPID answers a scripted FocusWindow with the process of the client
	// that shows the window, the one used last if several do. Zero means none
	// does.
	ClientPID int
}

// IdentifyClient tells the server which process the client is, so a script
// can find the terminal it runs in.
type IdentifyClient struct {
	PID int
}

// SetArea tells the server how much screen space the client has for windows.
type SetArea struct {
	Size Size
}

// AttachSession attaches the client to the session called Name. An empty
// Name picks the most recently used session, creating one if there are none.
type AttachSession struct {
	Name string
}

// CreateSession creates a session and attaches the client to it. An empty
// Name picks a number; Dir is where the first window starts. Detached
// attaches no one and lays the session out in the last terminal's area, or
// DefaultArea, until someone attaches.
type CreateSession struct {
	Name     string
	Dir      string
	Detached bool
}

// ListSessions asks for every session, in Result.Sessions.
type ListSessions struct{}

// SwitchSession attaches the client to another session.
type SwitchSession struct {
	ID SessionID
}

// CycleSession attaches the client to the session Delta places along the
// list from its own, wrapping around.
type CycleSession struct {
	Delta int
}

// RenameSession renames a session. A zero ID means the client's own session.
type RenameSession struct {
	ID   SessionID
	Name string
}

// MoveSession lists a session just before another one, or last when Before
// is zero, for every client.
type MoveSession struct {
	ID     SessionID
	Before SessionID
}

// KillSession ends a session, moving its clients to the most recently used
// other one or detaching them. A zero ID means the client's own session.
type KillSession struct {
	ID SessionID
}

// SplitWindow splits a window, opening a new one on the Dir side.
type SplitWindow struct {
	ID  WindowID
	Dir Direction
}

// NewWindow opens a floating window at Frame, kept on screen; an empty Frame
// means half the area, centered.
type NewWindow struct {
	Frame Rect
}

// FocusDirection moves focus to the neighbor of a window in direction Dir.
type FocusDirection struct {
	ID  WindowID
	Dir Direction
}

// FocusWindow moves focus to a specific window. From a script, Switch also
// takes the terminal used last to the window's session if none shows it.
type FocusWindow struct {
	ID     WindowID
	Switch bool
}

// ResizeWindow grows (Right, Down) or shrinks (Left, Up) a window by Amount
// cells.
type ResizeWindow struct {
	ID     WindowID
	Dir    Direction
	Amount int
}

// MoveWindow shifts a window Amount cells in direction Dir.
type MoveWindow struct {
	ID     WindowID
	Dir    Direction
	Amount int
}

// CycleFocus moves focus Delta windows along in window order, wrapping around.
type CycleFocus struct {
	Delta int
}

// PlaceWindow moves and sizes a window. It is kept on screen.
type PlaceWindow struct {
	ID    WindowID
	Frame Rect
}

// ResizeWindowEdge moves one edge of a window to Position: Left and Up
// edges sit at it, Right and Down edges end just before it.
type ResizeWindowEdge struct {
	ID       WindowID
	Edge     Direction
	Position int
}

// ToggleMaximize makes a window fill the screen, or puts it back.
type ToggleMaximize struct {
	ID WindowID
}

// MinimizeWindow hides a window until it is focused, leaving its program
// running.
type MinimizeWindow struct {
	ID WindowID
}

// RestoreMinimized shows and focuses the most recently minimized window.
type RestoreMinimized struct{}

// TogglePin toggles keeping a window above unpinned ones even without focus.
type TogglePin struct {
	ID WindowID
}

// RenameWindow names a window, shown instead of its title; empty clears it.
type RenameWindow struct {
	ID   WindowID
	Name string
}

// SnapWindow moves a window into a zone of the screen, remembering where it was.
type SnapWindow struct {
	ID   WindowID
	Zone Zone
}

// Tidy snaps every window into a layout that fills the screen.
type Tidy struct{}

// CloseWindow closes a window and ends its pane's process.
type CloseWindow struct {
	ID WindowID
}

// SendKey forwards a key press to a window's pane.
type SendKey struct {
	Key    Key
	Window WindowID
}

// SendMouse forwards a mouse event to a window's pane, with X and Y
// relative to the window's content.
type SendMouse struct {
	Window WindowID
	Event  MouseEvent
}

// Paste forwards pasted text to the focused pane.
type Paste struct {
	Text string
}

// ReportAgent says what the coding agent in Pane is doing, from its hooks,
// overriding what floe sees on screen. A report with a lower Seq than the
// last about the same agent or subagent is dropped, except a new subagent's
// announcement, which nothing can have overtaken.
type ReportAgent struct {
	Pane    PaneID
	Kind    string
	State   AgentState
	Message string
	Seq     int64
	// Dir is the directory the agent now works in, or "" if it did not say.
	Dir string
	// NewConversation says the agent started afresh, so finished subagents
	// are forgotten.
	NewConversation bool
	// Conversation is the agent's ID for the conversation the report is from,
	// or "". It tells the pane's agent from one that agent runs, which
	// inherits the pane. Replaces says a new one goes on in the same program,
	// so it takes the place of the last.
	Conversation string
	Replaces     bool
	// Task makes the report about a subagent, ignoring State and Message.
	Task *TaskReport
	// Settled says Running lists every subagent still running, so the rest
	// have finished. It is separate because gob sends an empty list as nil.
	Settled bool
	Running []TaskReport
	// Call is a tool call the agent, or the subagent Task names, is about to
	// make, and CallEnded the ID of one that is over. They count even in a
	// report that comes out of order.
	Call      *ToolCall
	CallEnded string
}

// ObserveAgent passes on what an agent's hook says happened, in order. The
// window it names is its pane's ID.
type ObserveAgent struct {
	Observations []lifecycle.Observation
}

// DescribeAgent says in a sentence what the agent in Pane is doing, for other
// agents to read. It stands until the next one, a new conversation or the
// agent's exit.
type DescribeAgent struct {
	Pane PaneID
	Text string
}

// ListWindows asks for every window, in Result.Windows, and the most
// recently used session, in Result.Session.
type ListWindows struct{}

// CreateWindow opens a window for a script: with Split the Side half of
// window ID, otherwise floating. It runs Program in Dir, defaulting to the
// split or focused window's directory, and closes when Program exits.
// Background opens it behind the focused window so typing is not disturbed.
type CreateWindow struct {
	Split      bool
	ID         WindowID
	Side       Direction
	Dir        string
	Program    Program
	Name       string
	Background bool
}

// SendKeys types Keys into a window's pane.
type SendKeys struct {
	Window WindowID
	Keys   []Key
}

// RunCommand types Line and enter into a window's shell. It is refused unless the shell is at its prompt, so a running
// program can never take the line as an answer.
type RunCommand struct {
	Window WindowID
	Line   string
}

// WatchPane asks for a Changed signal whenever Pane's screen changes, until
// the client disconnects, so an unattached script can wait without polling.
type WatchPane struct {
	Pane PaneID
}

// Program is what a pane runs instead of the shell.
type Program struct {
	// Args is the program's absolute path, then its arguments.
	Args []string
	// Env is its environment, plus floe's variables. Empty means the server's.
	Env []string
}

// IsShell reports whether there is no program, so the pane runs the shell.
func (p Program) IsShell() bool { return len(p.Args) == 0 }

// PromptAgent pastes Text into Pane's agent and presses enter. It is
// refused while the agent is blocked, or when the pane's shell is at its prompt
// and would run Text as a command. The result can take a while, as an agent
// that is still starting gets Text only once it reads keys.
type PromptAgent struct {
	Pane PaneID
	Text string
}

// AnswerAgent answers the question with the given ID that Pane's agent asks.
// The result comes once the answer is in. It is refused, typing nothing more,
// as soon as the window shows anything but that question.
type AnswerAgent struct {
	Pane     PaneID
	Question string
	Answers  []Answer
}

// FocusAgent shows the agent Server.NextAgent picks, which may switch the
// client's session.
type FocusAgent struct{}

// ShowWindow switches the client to a session and focuses a window.
type ShowWindow struct {
	Session SessionID
	Window  WindowID
}

// TerminalFocus says whether the client's terminal has desktop focus. While
// it does not, an agent finishing in the window on screen is unseen.
type TerminalFocus struct {
	Focused bool
}

func (SetArea) command()          {}
func (AttachSession) command()    {}
func (IdentifyClient) command()   {}
func (CreateSession) command()    {}
func (SwitchSession) command()    {}
func (CycleSession) command()     {}
func (RenameSession) command()    {}
func (MoveSession) command()      {}
func (NewWindow) command()        {}
func (SplitWindow) command()      {}
func (FocusDirection) command()   {}
func (FocusWindow) command()      {}
func (ResizeWindow) command()     {}
func (MoveWindow) command()       {}
func (CycleFocus) command()       {}
func (PlaceWindow) command()      {}
func (ResizeWindowEdge) command() {}
func (SnapWindow) command()       {}
func (Tidy) command()             {}
func (ToggleMaximize) command()   {}
func (MinimizeWindow) command()   {}
func (RestoreMinimized) command() {}
func (TogglePin) command()        {}
func (RenameWindow) command()     {}
func (CloseWindow) command()      {}
func (KillSession) command()      {}
func (SendMouse) command()        {}
func (SendKey) command()          {}
func (Paste) command()            {}
func (Scripted) command()         {}
func (ReportAgent) command()      {}
func (ObserveAgent) command()     {}
func (DescribeAgent) command()    {}
func (ListWindows) command()      {}
func (CreateWindow) command()     {}
func (SendKeys) command()         {}
func (RunCommand) command()       {}
func (WatchPane) command()        {}
func (ListSessions) command()     {}
func (PromptAgent) command()      {}
func (AnswerAgent) command()      {}
func (FocusAgent) command()       {}
func (ShowWindow) command()       {}
func (TerminalFocus) command()    {}
