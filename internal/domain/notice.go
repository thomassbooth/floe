package domain

import "github.com/thomassbooth/floe/internal/observed"

// NoticeKind says what a pane's program did.
type NoticeKind int

const (
	// NoticeTitle reports the pane's new title in Text.
	NoticeTitle NoticeKind = iota
	// NoticeClipboard asks for Text to be copied to the clipboard.
	NoticeClipboard
	// NoticeBell reports that the program rang the bell.
	NoticeBell
	// NoticeAgent reports a coding agent seen on screen: its kind in Text,
	// its state in Agent (AgentNone if the foreground is no known agent).
	// Sure means the screen showed a sign of the state rather than it being
	// assumed. AtPrompt means the shell is in front, so any agent has exited.
	NoticeAgent
	// NoticeStarted reports that the pane's process runs, unless PaneExit says that it
	// could not start.
	NoticeStarted
	// NoticeNoSandbox reports that the pane was to start in a sandbox and could get none, and
	// shows why, in Text, in place of its program.
	NoticeNoSandbox
)

// PaneExit says a pane's process ended. Err says why if it never started.
type PaneExit struct {
	Pane PaneID
	Err  error
}

// PaneNotice is something a pane's program did that the session should hear.
type PaneNotice struct {
	Pane PaneID
	Kind NoticeKind
	Text string
	// Left is set for a title from a program that is no longer in front.
	Left bool
	// The rest are set for NoticeAgent.
	Agent    AgentState
	Sure     bool
	Branch   string
	Dir      string
	Path     string
	AtPrompt bool
	// Guest is set if the agent runs in a sandbox that was started by hand in the pane.
	Guest bool
	// Dialog is what the agent's window asks, if floe can read it.
	Dialog *Dialog
	// Conversation is the harness's ID for the one the agent's window shows, or
	// enough of its beginning to tell it, or "" if the window does not say.
	Conversation string
	// Process is the agent's, or zero if the system does not say.
	Process observed.Process
}
