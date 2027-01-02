package domain

import (
	"errors"
	"path/filepath"

	"github.com/thomassbooth/floe/internal/observed"
)

// Command is a request from a client, applied by the service. Window
// commands act on the client's session, and a zero window ID or Window
// means the focused window.
//
// Each session numbers its windows from one, so a command that names a
// window says in Session whose window it means, and is refused with
// ErrOtherSession anywhere else: the client may be shown another session
// by the time the command arrives. A zero Session means whichever session
// the command reaches, for a caller that has made sure of that already.
type Command interface {
	command()
}

// ErrOtherSession refuses a command that names a window of another session.
var ErrOtherSession = errors.New("that was for a window of another session")

// WindowOf returns the window a command names and the session it names it
// in, either of which may be zero. ok is false for a command that cannot
// name a window of a session.
func WindowOf(cmd Command) (in SessionID, id WindowID, ok bool) {
	c, ok := cmd.(interface{ window() (SessionID, WindowID) })
	if !ok {
		return 0, 0, false
	}
	in, id = c.window()
	return in, id, true
}

// ForWindow has a command that can name a window, but names none, be for one of
// session in. With id zero it stays for the one with focus, but in that session.
func ForWindow(cmd Command, in SessionID, id WindowID) Command {
	name := func(session *SessionID, window *WindowID) {
		if *session == 0 && *window == 0 {
			*session, *window = in, id
		}
	}
	switch c := cmd.(type) {
	case SplitWindow:
		name(&c.Session, &c.ID)
		return c
	case FocusDirection:
		name(&c.Session, &c.ID)
		return c
	case FocusWindow:
		name(&c.Session, &c.ID)
		return c
	case ResizeWindow:
		name(&c.Session, &c.ID)
		return c
	case MoveWindow:
		name(&c.Session, &c.ID)
		return c
	case MoveToPage:
		name(&c.Session, &c.ID)
		return c
	case PlaceWindow:
		name(&c.Session, &c.ID)
		return c
	case ResizeWindowEdge:
		name(&c.Session, &c.ID)
		return c
	case ToggleMaximize:
		name(&c.Session, &c.ID)
		return c
	case MinimizeWindow:
		name(&c.Session, &c.ID)
		return c
	case TogglePin:
		name(&c.Session, &c.ID)
		return c
	case RenameWindow:
		name(&c.Session, &c.ID)
		return c
	case SnapWindow:
		name(&c.Session, &c.ID)
		return c
	case CloseWindow:
		name(&c.Session, &c.ID)
		return c
	case SendKey:
		name(&c.Session, &c.Window)
		return c
	case SendMouse:
		name(&c.Session, &c.Window)
		return c
	case Paste:
		name(&c.Session, &c.Window)
		return c
	}
	return cmd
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
	// RunByAnother answers ObserveAgent: the window belongs to an agent that
	// runs the one observed.
	RunByAnother bool
	// PromptFollowed answers PromptAgent: the agent reports its turns, so
	// PromptFollowed events say what becomes of the prompt.
	PromptFollowed bool
	// PromptKept answers a PromptAgent that is the agent's First: it asks something,
	// and gets the prompt once that is answered.
	PromptKept bool
	// Past answers PastAgents.
	Past *AgentPast
	// Jobs answers ListJobs, and any command about a job or a task with that job, or
	// the one that the task is part of if it still is.
	Jobs []Job
	// Task answers a command about a task.
	Task *Task
	// Asked answers a ShowTask or ShowJob that waits, in place of the rest, if it comes
	// from a leader that an agent asks something: what, and how to answer it.
	Asked string
	// Plan answers ApplyJob with what that comes to, or came to.
	Plan *JobPlan
	// Made answers ApplyJob with the worktrees that floe made for the tasks of a job in a
	// sandbox, as only it makes those.
	Made []MadeTree
	// Tree answers PlantTree.
	Tree *Planted
}

// PlantTree settles whether a window that is to open in a worktree of Branch, of the
// repository in Dir, will be in a sandbox, before anything is made for it. If it will,
// the server makes the worktree, as only it makes those for a sandbox. With Unmake it
// removes the one that it made in Made again, and the branch if that was new.
type PlantTree struct {
	Dir, Branch string
	// Sandbox and Agent are those of the CreateWindow that follows.
	Sandbox SandboxChoice
	Agent   bool

	Unmake    bool
	Made      string
	NewBranch bool
}

// Planted says what came of a PlantTree. Unless Boxed, the window will be in no sandbox
// and nothing was made: its worktree is whoever asked to make. Else the worktree is in
// Path, and Created if it was not there before.
type Planted struct {
	Boxed              bool
	Path               string
	Created, NewBranch bool
}

// MadeTree is a git worktree that floe made for a task.
type MadeTree struct {
	Branch, Path string
	// NewBranch is set if the branch was made too.
	NewBranch bool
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
	Session SessionID
	ID      WindowID
	Dir     Direction
}

// NewWindow opens a floating window at Frame, kept on screen; an empty Frame
// means half the area, centered.
type NewWindow struct {
	Frame Rect
	// Sandbox is as in CreateWindow.
	Sandbox SandboxChoice
}

// FocusDirection moves focus to the neighbor of a window in direction Dir.
type FocusDirection struct {
	Session SessionID
	ID      WindowID
	Dir     Direction
}

// FocusWindow moves focus to a specific window. From a script, Switch also
// takes the terminal used last to the window's session if none shows it.
type FocusWindow struct {
	Session SessionID
	ID      WindowID
	Switch  bool
}

// ResizeWindow grows (Right, Down) or shrinks (Left, Up) a window by Amount
// cells.
type ResizeWindow struct {
	Session SessionID
	ID      WindowID
	Dir     Direction
	Amount  int
}

// MoveWindow shifts a window Amount cells in direction Dir.
type MoveWindow struct {
	Session SessionID
	ID      WindowID
	Dir     Direction
	Amount  int
}

// CycleFocus moves focus Delta windows along the current page in window order,
// wrapping around.
type CycleFocus struct {
	Delta int
}

// CyclePage shows the page Delta along, wrapping around.
type CyclePage struct {
	Delta int
}

// MoveToPage moves a window to another page, or to a new one, leaving the page on
// screen as it is unless that was its last window. Page.Of is a window of the same
// session, and Page.Delta counts from the page that the window is on.
type MoveToPage struct {
	Session SessionID
	ID      WindowID
	Page    ToPage
}

// PlaceWindow moves and sizes a window. It is kept on screen.
type PlaceWindow struct {
	Session SessionID
	ID      WindowID
	Frame   Rect
}

// ResizeWindowEdge moves one edge of a window to Position: Left and Up
// edges sit at it, Right and Down edges end just before it.
type ResizeWindowEdge struct {
	Session  SessionID
	ID       WindowID
	Edge     Direction
	Position int
}

// ToggleMaximize makes a window fill the screen, or puts it back.
type ToggleMaximize struct {
	Session SessionID
	ID      WindowID
}

// MinimizeWindow hides a window until it is focused, leaving its program
// running.
type MinimizeWindow struct {
	Session SessionID
	ID      WindowID
}

// RestoreMinimized shows and focuses the most recently minimized window of the
// current page.
type RestoreMinimized struct{}

// TogglePin toggles keeping a window above unpinned ones even without focus.
type TogglePin struct {
	Session SessionID
	ID      WindowID
}

// RenameWindow names a window, shown instead of its title; empty clears it.
type RenameWindow struct {
	Session SessionID
	ID      WindowID
	Name    string
}

// SnapWindow moves a window into a zone of the screen, remembering where it was.
type SnapWindow struct {
	Session SessionID
	ID      WindowID
	Zone    Zone
}

// Tidy snaps every window of the current page into a layout that fills the screen.
type Tidy struct{}

// CloseWindow closes a window and ends its pane's process.
type CloseWindow struct {
	Session SessionID
	ID      WindowID
}

// SendKey forwards a key press to a window's pane.
type SendKey struct {
	Key     Key
	Session SessionID
	Window  WindowID
}

// SendMouse forwards a mouse event to a window's pane, with X and Y
// relative to the window's content.
type SendMouse struct {
	Session SessionID
	Window  WindowID
	Event   MouseEvent
}

// Paste forwards pasted text to a window's pane.
type Paste struct {
	Text    string
	Session SessionID
	Window  WindowID
}

// ObserveAgent passes on what an agent in Pane, or its hook, says happened, in
// order. It is the pane that tells their window. Pane is 0 if whoever
// says it does not know the window, and then their conversation has to tell.
type ObserveAgent struct {
	Pane         PaneID
	Observations []observed.Observation
	// Dir is the directory the agent now works in, or "" if it did not say.
	Dir string
	// Call is what a call that begins with these is about, if floe may be able
	// to answer for it.
	Call *ToolCall
	// Question is all that is asked with these, if whoever says so can pass on an
	// answer to it by a PassAnswer. Its ID is for the service to give.
	Question *Question
}

// AnswerPassed says what came of a PassAnswer. Only the client that was sent it
// can say so.
type AnswerPassed struct {
	ID  string
	How AnswerOutcome
	// Why it was refused, if known.
	Why string
}

// AnswerOutcome is what an agent did with an answer.
type AnswerOutcome int

const (
	// AnswerRefused leaves the request open.
	AnswerRefused AnswerOutcome = iota
	AnswerAccepted
	// AnswerLate is one to a request that was settled before it came.
	AnswerLate
)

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

// FindConversation asks for the window of the agent in a conversation, in
// Result.Windows, which is empty while no window is known to show it. A
// subagent's is that of the agent it works for.
type FindConversation struct{ Conversation Conversation }

// CreateWindow opens a window for a script: with Split the Side half of
// window ID, otherwise floating. It runs Program in Dir, defaulting to the
// split or focused window's directory, and closes when Program exits.
// Background opens it behind the focused window so typing is not disturbed,
// and Minimized opens it hidden. Both leave focus and the page on screen alone.
type CreateWindow struct {
	Split      bool
	ID         WindowID
	Side       Direction
	Dir        string
	Program    Program
	Name       string
	Background bool
	Minimized  bool
	// Page is where a window that is not Split opens, with Page.Delta counted from the
	// page on screen. The first window of a page fills the screen.
	Page ToPage
	// Tiled lays out its page as Session.TileWith does.
	Tiled bool
	// Leader is the pane of the agent that the one in the window is to work for, or 0.
	Leader PaneID
	// Sandbox says whether the window is to be in a sandbox, and Agent that Program is a
	// coding agent, which the user's setting can go by.
	Sandbox SandboxChoice
	Agent   bool
}

// SendKeys types Keys into a window's pane. It is refused from an agent while
// the window's own agent is blocked, as the keys could answer it.
type SendKeys struct {
	Window WindowID
	Keys   []Key
	// From is the pane that sends them, or 0 for one that is not in a window.
	From PaneID
}

// ErrLineBefore refuses a RunCommand that would come too soon after what was typed before it.
var ErrLineBefore = errors.New("it is not done with the line typed before")

// RunCommand types Line and enter into a window's shell. It is refused unless the shell is at its prompt, so a running
// program can never take the line as an answer, and with ErrLineBefore while the shell may have yet to read or to finish
// a line typed before.
type RunCommand struct {
	Window WindowID
	Line   string
}

// Program is what a pane runs instead of the shell.
type Program struct {
	// Args is the program's absolute path, then its arguments.
	Args []string
	// Env is its environment, plus floe's variables. Empty means the server's.
	Env []string
	// Sandbox has the program started in a sandbox, or a shell without Args. It then never
	// runs outside of one: if the sandbox cannot be had, nothing starts. Join is the pane
	// that stands for the run that it has to be in, or 0 for that of the folder it starts in.
	// Own is for a folder that floe made for the sandbox of that run, such as a git worktree:
	// the program gets a run of its own there, in the same sandbox.
	Sandbox bool
	Join    PaneID
	Own     bool
}

// IsShell reports whether there is no program, so the pane runs the shell.
func (p Program) IsShell() bool { return len(p.Args) == 0 }

// Title is what a window running the program is called until it says more, or
// shell if there is no program.
func (p Program) Title(shell string) string {
	if p.IsShell() {
		return shell
	}
	return filepath.Base(p.Args[0])
}

// PromptAgent pastes Text into Pane's agent and presses enter. It is
// refused while the agent is blocked, or when the pane's shell is at its prompt
// and would run Text as a command. The result can take a while, as an agent
// that is still starting gets Text only once it reads keys.
type PromptAgent struct {
	Pane PaneID
	Text string
	// Follow asks for PromptFollowed events, for an agent that reports its turns.
	Follow bool
	// First says that Text is what the agent was started for. If it asks something
	// before it takes a prompt, such as whether to trust its folder, Text is kept until
	// it rests, rather than refused.
	First bool
	// Ask says that Text is a question, which the pane's agent is answering for as
	// long as the client stays connected. Until then it cannot ask one itself, or
	// agents could wait for each other or go round in circles.
	Ask bool
	// Asker is the pane that asks, or 0 for one that is not in a window.
	Asker PaneID
}

// Watch has the client told of the sessions and the agents as they change,
// starting with those there are, until it disconnects. A client that only
// asks and leaves is spared them.
type Watch struct{}

// FollowSteps has the client sent an AgentStep for everything that happens to
// agents from now on, tool calls included, until it disconnects.
type FollowSteps struct{}

// AnswerAgent answers the question with the given ID that Pane's agent asks.
// The result comes once the answer is in. It is refused as soon as the agent asks
// anything but that question; what floe would type to answer it goes no further.
// It is also refused from an agent if the question asks for permission.
type AnswerAgent struct {
	Pane     PaneID
	Question string
	Answers  []Answer
	// From is the pane that answers, or 0 for the user in floe's own screen and
	// for one that is not in a window.
	From PaneID
}

// GiveTask has Pane's agent do what Prompt says once it is free, and once the tasks
// called After are done. From in this and the other commands about jobs
// is the pane it came from: with an agent in it that is who gives the task, and
// leads the job that it becomes part of, else the user gives it.
type GiveTask struct {
	Pane   PaneID
	Name   string
	Prompt string
	After  []string
	From   PaneID
}

// ApplyJob begins the job that Spec describes, or updates the one of that name,
// as Jobs.Plan says: all of it or nothing. It opens a window for each agent that it
// takes, behind the focused one, and answers once their programs run.
type ApplyJob struct {
	Spec JobSpec
	// From is the pane it came from, and Lead has the agent there lead the job.
	From PaneID
	Lead bool
	// Session is where the windows open, or 0 for From's, else the one used last.
	Session SessionID
	// DryRun only answers with the plan, and the job as it is if there is one, so that whoever applies it knows which
	// programs and folders it takes.
	DryRun bool
	// Dir is the folder of a job that begins.
	Dir string
	// Env is the environment of all agents.
	Env []string
	// Leader and Agents, by the names of their tasks, are those that the plan opens.
	Leader AgentStart
	Agents map[string]AgentStart
	// Reviewers are how to start the agents that review the tasks which the plan adds or
	// changes, by the names of those. floe opens each later, in a folder of its own.
	Reviewers map[string]AgentStart
	// Trials are what came of the checks that the plan was to be proven by, by the names
	// of their criteria.
	Trials map[string]Trial
	// Outside asks for the job to be in no sandbox, whatever the user's setting is.
	Outside bool
}

// AgentStart is how to start an agent for a job.
type AgentStart struct {
	// Args is as in Program, and need not be quite what the job's file says.
	Args []string
	Dir  string
}

// EndTask says that the agent in pane From is done with its task or, with State
// TaskStuck, that it cannot go on.
type EndTask struct {
	From PaneID
	// Name is the task, or "" for the one that the agent was last handed.
	Name   string
	State  TaskState
	Report string
}

// ReviewTask is the verdict of the agent in pane From on the task that floe opened it
// to review.
type ReviewTask struct {
	From    PaneID
	Verdict Verdict
}

// ShowTask asks for the task of that name, which Wait holds back until the task is
// done, stuck or stopped. An agent that asks for one it gave is not told of
// what came of it again.
type ShowTask struct {
	Name string
	Wait bool
	From PaneID
}

// DropTask forgets a task. Its agent is not told.
type DropTask struct {
	Name string
	From PaneID
}

// ListJobs asks for every job there is.
type ListJobs struct{}

// ShowJob is ShowTask for a whole job, and Wait holds it back until Job.Ended. It
// can be about a task instead, as Jobs.FindEither says.
type ShowJob struct {
	Name string
	Wait bool
	From PaneID
}

// DropJob forgets a job and all its tasks, or a task as ShowJob does. Their agents
// are not told.
type DropJob struct {
	Name string
	From PaneID
}

// PauseJob has a job hand out, check and review nothing until ResumeJob. Only the user and
// its leader can do either.
type PauseJob struct {
	Name string
	From PaneID
}

// ResumeJob has a paused job go on.
type ResumeJob struct {
	Name string
	From PaneID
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
	// Aside is set while the terminal shows another machine, so that no one can
	// see this one. A client that never attached can say so too, and is then
	// told of agents that need someone.
	Aside bool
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
func (CyclePage) command()        {}
func (MoveToPage) command()       {}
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
func (ObserveAgent) command()     {}
func (DescribeAgent) command()    {}
func (ListWindows) command()      {}
func (FindConversation) command() {}
func (CreateWindow) command()     {}
func (SendKeys) command()         {}
func (RunCommand) command()       {}
func (ListSessions) command()     {}
func (PromptAgent) command()      {}
func (FollowSteps) command()      {}
func (Watch) command()            {}
func (AnswerAgent) command()      {}
func (AnswerPassed) command()     {}
func (GiveTask) command()         {}
func (ApplyJob) command()         {}
func (PlantTree) command()        {}
func (EndTask) command()          {}
func (ReviewTask) command()       {}
func (ShowTask) command()         {}
func (DropTask) command()         {}
func (ListJobs) command()         {}
func (ShowJob) command()          {}
func (DropJob) command()          {}
func (PauseJob) command()         {}
func (ResumeJob) command()        {}
func (FocusAgent) command()       {}
func (ShowWindow) command()       {}
func (TerminalFocus) command()    {}

func (c SplitWindow) window() (SessionID, WindowID)      { return c.Session, c.ID }
func (c FocusDirection) window() (SessionID, WindowID)   { return c.Session, c.ID }
func (c FocusWindow) window() (SessionID, WindowID)      { return c.Session, c.ID }
func (c ResizeWindow) window() (SessionID, WindowID)     { return c.Session, c.ID }
func (c MoveWindow) window() (SessionID, WindowID)       { return c.Session, c.ID }
func (c MoveToPage) window() (SessionID, WindowID)       { return c.Session, c.ID }
func (c PlaceWindow) window() (SessionID, WindowID)      { return c.Session, c.ID }
func (c ResizeWindowEdge) window() (SessionID, WindowID) { return c.Session, c.ID }
func (c ToggleMaximize) window() (SessionID, WindowID)   { return c.Session, c.ID }
func (c MinimizeWindow) window() (SessionID, WindowID)   { return c.Session, c.ID }
func (c TogglePin) window() (SessionID, WindowID)        { return c.Session, c.ID }
func (c RenameWindow) window() (SessionID, WindowID)     { return c.Session, c.ID }
func (c SnapWindow) window() (SessionID, WindowID)       { return c.Session, c.ID }
func (c CloseWindow) window() (SessionID, WindowID)      { return c.Session, c.ID }
func (c SendKey) window() (SessionID, WindowID)          { return c.Session, c.Window }
func (c Paste) window() (SessionID, WindowID)            { return c.Session, c.Window }
func (c SendMouse) window() (SessionID, WindowID)        { return c.Session, c.Window }
