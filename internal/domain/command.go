package domain

// Command is a request from a client. Keys, mouse actions and any future CLI
// or config all produce commands, and the service applies them. Window
// commands act on the session the client is attached to.
type Command interface {
	command()
}

// Result is what came of a command, for a client that asked to hear.
type Result struct {
	// Err is set when the command could not be carried out.
	Err error
	// Windows answers ListWindows, and StartAgent with the window it
	// opened.
	Windows []WindowInfo
	// Session answers ListWindows with the session used most recently,
	// which a script outside floe means when it names a window without
	// its session. Zero when there are no sessions.
	Session SessionID
	// Sessions answers ListSessions, and CreateSession with Detached set
	// with the session it made.
	Sessions []SessionInfo
}

// SetArea tells the server how much screen space the client has for
// windows.
type SetArea struct {
	Size Size
}

// AttachSession attaches the client to the session called Name. An empty
// Name picks the most recently used session, creating one if there are none.
type AttachSession struct {
	Name string
}

// CreateSession creates a session and attaches the client to it. An empty Name
// picks a number. Dir, when set, is where the session's first window
// starts. Detached creates the session without attaching anyone, laid out
// in the space of the terminal used last, or DefaultArea, until someone
// attaches; Result.Sessions then holds it.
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
// session list from its own, wrapping around: 1 is the next, -1 the
// previous.
type CycleSession struct {
	Delta int
}

// RenameSession renames the client's session.
type RenameSession struct {
	Name string
}

// KillSession ends a session and every window in it. Clients viewing it move
// to the most recently used other session, or detach if there is none. A
// zero ID means the client's own session.
type KillSession struct {
	ID SessionID
}

// SplitWindow splits a window, opening a new one on the Dir side. A zero ID
// means the focused window.
type SplitWindow struct {
	ID  WindowID
	Dir Direction
}

// NewWindow opens a window at Frame on top of the others, without splitting
// any. The frame is kept on screen; an empty one means half the area,
// centered.
type NewWindow struct {
	Frame Rect
}

// FocusDirection moves focus to the window next to a window in direction
// Dir. A zero ID means the focused window.
type FocusDirection struct {
	ID  WindowID
	Dir Direction
}

// FocusWindow moves focus to a specific window.
type FocusWindow struct {
	ID WindowID
}

// ResizeWindow grows (Right, Down) or shrinks (Left, Up) a window by Amount
// cells. A zero ID means the focused window.
type ResizeWindow struct {
	ID     WindowID
	Dir    Direction
	Amount int
}

// MoveWindow shifts a window Amount cells in direction Dir. A zero ID means
// the focused window.
type MoveWindow struct {
	ID     WindowID
	Dir    Direction
	Amount int
}

// CycleFocus moves focus Delta windows along in window order, wrapping
// around: 1 is the next window, -1 the previous.
type CycleFocus struct {
	Delta int
}

// PlaceWindow moves and sizes a window. It is kept on screen.
type PlaceWindow struct {
	ID    WindowID
	Frame Rect
}

// ResizeWindowEdge moves one edge of a window to Position, leaving the
// opposite edge in place. Left and Up edges sit at Position; Right and Down
// edges end just before it.
type ResizeWindowEdge struct {
	ID       WindowID
	Edge     Direction
	Position int
}

// ToggleMaximize makes a window fill the screen, or puts it back. A zero ID
// means the focused window.
type ToggleMaximize struct {
	ID WindowID
}

// MinimizeWindow hides a window and leaves its program running. A zero ID
// means the focused window. Focusing the window shows it again.
type MinimizeWindow struct {
	ID WindowID
}

// RestoreMinimized shows and focuses the most recently minimized window.
type RestoreMinimized struct{}

// TogglePin keeps a window above unpinned ones even when another has focus,
// or stops doing so. A zero ID means the focused window.
type TogglePin struct {
	ID WindowID
}

// RenameWindow gives a window a name that is shown instead of its title. An
// empty Name clears it. A zero ID means the focused window.
type RenameWindow struct {
	ID   WindowID
	Name string
}

// SnapWindow moves a window into a zone of the screen, remembering where it
// was.
type SnapWindow struct {
	ID   WindowID
	Zone Zone
}

// Tidy snaps every window into a layout that fills the screen.
type Tidy struct{}

// CloseWindow closes a window and ends its pane's process. A zero ID means
// the focused window.
type CloseWindow struct {
	ID WindowID
}

// SendKey forwards a key press to a window's pane: the focused window when
// Window is zero.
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

// ReportAgent says what the coding agent in Pane is doing, from the agent
// itself, such as from its hooks. Reports win over what floe sees on the
// screen. State AgentNone says the agent has exited. Seq orders reports
// that may arrive out of order: one with a lower Seq than the last about
// the same agent or subagent is dropped, except an announcement of a new
// subagent, which no other report can have overtaken.
type ReportAgent struct {
	Pane    PaneID
	Kind    string
	State   AgentState
	Message string
	Seq     int64
	// Doing, when set, says in a few words what the agent is doing now.
	Doing string
	// NewTurn says the agent started on a new prompt, so the subagents
	// that finished before it are past.
	NewTurn bool
	// Task, when set, makes the report about one of the agent's subagents
	// rather than the agent itself: State, Message and Doing above are
	// then left out.
	Task *TaskReport
	// Settled says Running lists every subagent still running, as an
	// agent says when it stops, so the others have finished even if no
	// report said so, as when someone interrupted them. It is a field of
	// its own because an empty list does not cross the wire as one.
	Settled bool
	Running []TaskReport
}

// ListWindows asks for every window in every session, in Result.Windows,
// and the most recently used session, in Result.Session.
type ListWindows struct{}

// CreateWindow opens a window for a script, and answers with it in
// Result.Windows. With Split it splits window ID, or the focused one when
// ID is zero, taking the half on the Side side; otherwise it floats on top
// of the others, centered, as NewWindow opens one. It runs Program, or the
// shell when that is empty, in Dir, or else in the directory of the
// window it splits or the focused one. A window running a program closes
// when the program exits. Name, when set, names the window. Background
// leaves focus where it is: the new window goes behind the focused one,
// so whoever is typing there carries on undisturbed.
type CreateWindow struct {
	Split      bool
	ID         WindowID
	Side       Direction
	Dir        string
	Program    Program
	Name       string
	Background bool
}

// SendKeys types Keys into a window's pane, in order: the focused
// window's when Window is zero.
type SendKeys struct {
	Window WindowID
	Keys   []Key
}

// RunCommand types Line into a window's shell and presses enter: the
// focused window's when Window is zero. It is refused unless the shell is
// at its prompt, with no program in front of it, so the line can never be
// taken as an answer by a program that happens to be running.
type RunCommand struct {
	Window WindowID
	Line   string
}

// WatchPane asks for a Changed signal whenever Pane's screen changes, as
// clients viewing its session get, until the client disconnects. It lets
// a script that is not attached wait for output without polling.
type WatchPane struct {
	Pane PaneID
}

// Program is what a pane runs instead of the shell.
type Program struct {
	// Args is the program's path, which must be absolute, then its
	// arguments.
	Args []string
	// Env is its environment, to which floe adds its own variables. Empty
	// means the server's.
	Env []string
}

// IsShell reports whether this is no program at all, so the pane runs the
// shell.
func (p Program) IsShell() bool { return len(p.Args) == 0 }

// PromptAgent types Text into Pane's program as a paste and presses enter,
// to give an agent a prompt. It is refused while the agent is blocked.
type PromptAgent struct {
	Pane PaneID
	Text string
}

// FocusAgent shows the agent that most needs someone: blocked ones first,
// then those done and unseen, longest waiting first. Sent again, it moves
// on to the next. It may switch the client's session.
type FocusAgent struct{}

// ShowWindow switches the client to a session and focuses one of its
// windows.
type ShowWindow struct {
	Session SessionID
	Window  WindowID
}

// TerminalFocus says whether the client's terminal has the desktop's
// focus, from the terminal's focus reports. While it does not, an agent
// that finishes in the window on screen has finished unseen.
type TerminalFocus struct {
	Focused bool
}

func (SetArea) command()          {}
func (AttachSession) command()    {}
func (CreateSession) command()    {}
func (SwitchSession) command()    {}
func (CycleSession) command()     {}
func (RenameSession) command()    {}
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
func (ListWindows) command()      {}
func (CreateWindow) command()     {}
func (SendKeys) command()         {}
func (RunCommand) command()       {}
func (WatchPane) command()        {}
func (ListSessions) command()     {}
func (PromptAgent) command()      {}
func (FocusAgent) command()       {}
func (ShowWindow) command()       {}
func (TerminalFocus) command()    {}
