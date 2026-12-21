package domain

// NoticeKind says what a pane's program did.
type NoticeKind int

const (
	// NoticeTitle reports the pane's new title in Text.
	NoticeTitle NoticeKind = iota
	// NoticeClipboard asks for Text to be copied to the clipboard.
	NoticeClipboard
	// NoticeBell reports that the program rang the bell.
	NoticeBell
	// NoticeAgent reports what floe sees of a coding agent on the pane's
	// screen: its kind in Text and its state in Agent, or AgentNone when
	// the program in the foreground is not an agent it knows. Sure is set
	// when the screen showed a sign of that state, rather than the agent
	// being taken to be in it for want of one. Branch is the git branch
	// checked out where the agent runs, if any. AtPrompt is
	// set when the foreground is the pane's shell, so any agent there has
	// exited.
	NoticeAgent
)

// PaneExit says that a pane's process has ended. Err is set when it never
// started, and says why.
type PaneExit struct {
	Pane PaneID
	Err  error
}

// PaneNotice is something a pane's program did that the session should
// hear about.
type PaneNotice struct {
	Pane PaneID
	Kind NoticeKind
	Text string
	// Agent, Sure, Branch and AtPrompt are set for NoticeAgent.
	Agent    AgentState
	Sure     bool
	Branch   string
	AtPrompt bool
}
