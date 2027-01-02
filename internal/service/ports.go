package service

import (
	"context"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// PaneHost runs the processes behind panes; adapter/terminal implements it.
type PaneHost interface {
	// Spawn starts prog, or the shell when empty, in dir, else the directory
	// pane like is in, else a default. It does not wait, as finding the directory
	// can be slow: the pane takes keys and resizes at once, and a process that
	// cannot start is reported on Exited.
	Spawn(id domain.PaneID, size domain.Size, dir string, like domain.PaneID, prog domain.Program)
	// Resume has the shell of a pane just spawned bring back an agent's
	// conversation, if there is a way to for its kind. It never waits.
	Resume(id domain.PaneID, c domain.Conversation)
	// WorkingDir returns the directory a pane's process is in. It can be
	// slow, so the actor never calls it.
	WorkingDir(id domain.PaneID) (string, bool)
	Resize(id domain.PaneID, size domain.Size)
	SendKey(id domain.PaneID, key domain.Key)
	Paste(id domain.PaneID, text string)
	// SendMouse passes the event on only if the program asked for that kind.
	SendMouse(id domain.PaneID, ev domain.MouseEvent)
	// AtPrompt reports whether typing would reach the shell itself, including
	// while it is still starting. known is false when the pane has gone or the
	// system would not say. It never waits.
	AtPrompt(id domain.PaneID) (atPrompt, known bool)
	// StartShell has a pane that shows why it is in no sandbox become the user's shell, and
	// reports whether it was one that waited for that. Only the user's own key asks for it.
	StartShell(id domain.PaneID) bool
	// TypeLine types a line and enter into the shell of a pane that is at its
	// prompt, and reports whether it typed. It does not while the shell may have
	// yet to read or to finish a line typed before, whose command would get this
	// one. It never waits.
	TypeLine(id domain.PaneID, line string) bool
	// ReadsPrompts reports whether the agent in a pane has begun to read keys, as
	// far as floe can tell. The host goes by the program it sees there, and by
	// what the agent is called only if it does not know that. It never waits.
	ReadsPrompts(id domain.PaneID, called string) bool
	// Prompt pastes text and presses enter, unless the pane's screen shows its
	// agent waiting for an answer, which enter would give. It takes called as
	// ReadsPrompts does, reports whether it typed, and never waits.
	Prompt(id domain.PaneID, called, text string) bool
	// Dialog reads what the agent on a pane's screen asks. It never waits.
	// version stands for the screen it was read from.
	Dialog(id domain.PaneID) (d domain.Dialog, version uint64, ok bool)
	// TypeAt pastes text, or with none types key, only if the pane's screen
	// has not changed since version, and reports whether it did.
	TypeAt(id domain.PaneID, version uint64, key domain.Key, text string) bool
	// SetAgentDir says where a pane's agent works, which its process's own
	// directory may not show. It stands until that agent exits, and never
	// waits.
	SetAgentDir(id domain.PaneID, dir string)
	// Kill ends a pane's process. Its exit is still reported on Exited.
	Kill(id domain.PaneID)
	// View copies a screenful of a pane from line top on, or from as near to it
	// as there is, which for domain.Live is the screen itself. The state is as
	// of the same moment.
	View(id domain.PaneID, top int) (domain.Grid, domain.PaneState, bool)
	// Text copies a pane's text from one place to another, both included, or with
	// lines all of the rows they are on. It can be long, so the actor never calls
	// it.
	Text(id domain.PaneID, from, to domain.Place, lines bool) (string, bool)
	// Search finds query on a pane's lines, or of a full-screen program on its
	// screen, oldest first and up to domain.MaxMatches, the newest. more is set
	// if there are others. Case is ignored unless query has a capital. It takes a
	// while, so the actor never calls it, and stops early once ctx ends.
	Search(ctx context.Context, id domain.PaneID, query string) (matches []domain.Match, more, ok bool)
	// State describes a pane's history and input modes.
	State(id domain.PaneID) (domain.PaneState, bool)
	// Exited receives every pane whose process ended or could not start.
	Exited() <-chan domain.PaneExit
	// Changed receives a coalesced signal; TakeChanged says which panes changed.
	Changed() <-chan struct{}
	// TakeChanged returns the panes changed since it was last called.
	TakeChanged() []domain.PaneID
	// Notices receives a coalesced signal when programs did something the
	// session should hear about, such as setting a title.
	Notices() <-chan struct{}
	// TakeNotices returns the notices since it was last called, oldest first.
	TakeNotices() []domain.PaneNotice
	// HandOver lets go of all panes, whose programs run on, so that they can be passed
	// to a next server in this same process. It waits for those that are just starting,
	// and fails if that takes long or a pane cannot be written down, with all as it was.
	// Once it has worked, nothing but TakeBack may be called, and what asks for a pane
	// from elsewhere waits for that.
	HandOver() ([]domain.HeldPane, error)
	// TakeBack goes on with the panes that HandOver let go of.
	TakeBack()
	// Adopt goes on with a pane that another server's host let go of, and returns its
	// size. If that cannot be, or its program has ended since, its exit is reported.
	Adopt(domain.HeldPane) domain.Size
}

// ProcessWatcher tells when processes end, whoever started them;
// internal/process implements it.
type ProcessWatcher interface {
	// Watch has the end of a process told, once, even if it ended before. It
	// never waits.
	Watch(observed.Process)
	// Ended receives a coalesced signal; TakeEnded says which processes ended.
	Ended() <-chan struct{}
	// TakeEnded returns the processes that ended since it was last called.
	TakeEnded() []observed.Process
}

// CheckRunner runs the checks that tasks and jobs have to pass; adapter/check implements it.
type CheckRunner interface {
	// Start runs a check in a shell without a terminal, with env or, if that is empty, the
	// environment of floe. It never waits.
	Start(c domain.Check, env []string)
	// Stop ends a check and all that it started. It never waits: that the check is over
	// is told like any other end.
	Stop(domain.CheckID)
	// Ended receives a coalesced signal; TakeEnded says what came of which checks.
	Ended() <-chan struct{}
	// TakeEnded returns the checks that ended since it was last called.
	TakeEnded() []domain.CheckEnd
	// Interrupt ends all checks, waits until they have, and tells of none.
	Interrupt()
}

// Worktrees has git do what floe needs in the checkouts that tasks work in;
// adapter/worktree implements it.
type Worktrees interface {
	// Start has git see to a request. It never waits.
	Start(domain.TreeRequest)
	// Stop gives a request up. It never waits, and what came of it may still be told.
	Stop(domain.CheckID)
	// Ended receives a coalesced signal; TakeEnded says what came of which requests.
	Ended() <-chan struct{}
	// TakeEnded returns the requests that ended since it was last called.
	TakeEnded() []domain.TreeResult
	// Interrupt gives all requests up, waits until they have ended, and tells of none.
	// What is being discarded still goes.
	Interrupt()
}

// SessionStore keeps sessions between runs; adapter/store implements it.
type SessionStore interface {
	// Load leaves nothing behind that Save would destroy: what it cannot
	// load is kept elsewhere, or Save refuses.
	Load() ([]domain.SavedSession, error)
	// Backup keeps a copy of what was loaded, for sessions that could not be
	// restored, and returns where. If it fails, Save refuses.
	Backup() (string, error)
	Save([]domain.SavedSession) error
}

// JobStore keeps the jobs that agents work on, and their tasks, between runs; adapter/store
// implements it. Load is as SessionStore's.
type JobStore interface {
	Load() ([]domain.Job, error)
	Save([]domain.Job) error
	// Sandboxed returns the names, as Load read them, of the jobs that were ever in a
	// sandbox, and KeepSandboxed has Save write those that it is given from then on. They
	// are kept here and never read from a job's own file, which a sandbox can write.
	Sandboxed() []string
	KeepSandboxed([]string)
}

// Sandbox starts programs for those who ask from inside a sandbox, so that what they start is
// in it as well. There is no way to start one for them but this.
type Sandbox interface {
	// Ready says why nothing can be started in a sandbox at the moment, such as that the
	// program for it is missing or too old, with what to install. It goes by what was last
	// found and never waits. Whatever it says, a program that is to be in a sandbox never
	// starts outside of one.
	Ready() error
	// Inside returns prog as it is to be started in the run that the pane run stands for:
	// with Sandbox set and run as its Join. An empty prog is a shell. It fails if that cannot
	// be, or if dir is not a folder that the run works in, and never returns what would run
	// prog outside. Whoever asks can name any dir and is told why it failed, so that has to be
	// the same for every folder outside, there or not, and for a link that leads to one. With
	// Own set in prog, dir is a folder that floe itself made for the sandbox, such as a git
	// worktree: it need only be of the same project, and the program gets a run of its own
	// there. It can take a while, so the actor never calls it.
	Inside(run domain.PaneID, dir string, prog domain.Program) (domain.Program, error)
	// Check returns the program and arguments that run a shell command for the folder dir in
	// a sandbox of its project, which can reach nothing of floe's, and the folder to start
	// them in, or says why nothing can be run in one. It refuses a dir that is no longer in
	// the project that it was, as one that was replaced by a link is. It can take a while, so
	// the actor never calls it.
	Check(command, dir string) (args []string, start string, err error)
	// Folder returns dir with all links followed and the root of its project, as the sandbox
	// has it. With a run, it fails as Inside does unless dir is a folder that the run works
	// in. It can take a while, so the actor never calls it.
	Folder(run domain.PaneID, dir string) (real, root string, err error)
}

// JobWords says jobs and tasks as floe's commands print them, for whoever asks from inside a
// sandbox and is told that text and no more; adapter/cli has them. r is what the command
// would have been answered with, and all are the jobs that whoever asks may know of.
type JobWords interface {
	Jobs(all []domain.Job, asJSON bool) (string, error)
	Tasks(all []domain.Job, asJSON bool) (string, error)
	Job(r domain.Result, all []domain.Job, asJSON bool) (string, error)
	Task(r domain.Result, all []domain.Job, asJSON bool) (string, error)
	Proof(r domain.Result) (string, error)
	// Output says which run of a check is meant and how it went, and names the file with
	// what it printed.
	Output(r domain.Result, criterion, task string, before bool, finding int) (what, file string, err error)
	// Printed reads at most so many bytes of the file that Output named, from a byte on.
	Printed(file string, from, most int) ([]byte, error)
	// Applied is what is said of a job that was applied: before are the jobs as they were.
	Applied(j domain.Job, plan domain.JobPlan, before, all []domain.Job, made []domain.MadeTree) (string, error)
}
