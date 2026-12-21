package service

import "github.com/thomassbooth/floe/internal/domain"

// PaneHost runs the processes behind panes. An adapter,
// adapter/terminal, implements it.
type PaneHost interface {
	// Spawn starts a pane's process with a screen of the given size, in
	// directory dir, or when dir is empty in the directory pane like is
	// in, or else a default directory. The process is prog, or the shell
	// when prog is empty. It does not wait: finding the directory can be
	// slow. The pane takes keys and resizes at once, and a process that
	// cannot start is reported on Exited with the reason.
	Spawn(id domain.PaneID, size domain.Size, dir string, like domain.PaneID, prog domain.Program)
	// WorkingDir returns the directory a pane's process is in. It can be
	// slow, so the actor never calls it.
	WorkingDir(id domain.PaneID) (string, bool)
	Resize(id domain.PaneID, size domain.Size)
	SendKey(id domain.PaneID, key domain.Key)
	Paste(id domain.PaneID, text string)
	// SendMouse passes a mouse event to a pane's program, if it asked for
	// that kind of event.
	SendMouse(id domain.PaneID, ev domain.MouseEvent)
	// AtPrompt reports whether a pane runs a shell with no program in
	// front of it, so that what is typed goes to the shell itself. That
	// is so too while the shell is still starting, as what is typed then
	// waits for it. known is false when the pane has gone or the system
	// would not say. It never waits.
	AtPrompt(id domain.PaneID) (atPrompt, known bool)
	// Kill ends a pane's process. Its exit is still reported on Exited.
	Kill(id domain.PaneID)
	// Grid copies a pane's screen, scrolled scroll lines up into its
	// history.
	Grid(id domain.PaneID, scroll int) (domain.Grid, bool)
	// State describes a pane's history and input modes.
	State(id domain.PaneID) (domain.PaneState, bool)
	// Exited receives every pane whose process ended or could not start.
	Exited() <-chan domain.PaneExit
	// Changed receives a signal when any pane's screen changes. Signals
	// coalesce, so one receive may stand for many changes; TakeChanged says
	// which panes they were.
	Changed() <-chan struct{}
	// TakeChanged returns the panes whose screens changed since it was last
	// called.
	TakeChanged() []domain.PaneID
	// Notices receives a signal when panes' programs have done something
	// the session should hear about, such as setting a title. Signals
	// coalesce; TakeNotices says what happened.
	Notices() <-chan struct{}
	// TakeNotices returns the notices since it was last called, oldest
	// first.
	TakeNotices() []domain.PaneNotice
}

// SessionStore keeps sessions between runs. An adapter, adapter/store,
// implements it.
type SessionStore interface {
	Load() ([]domain.SavedSession, error)
	Save([]domain.SavedSession) error
}
