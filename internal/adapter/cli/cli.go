// Package cli runs floe's commands for scripts and coding agents, such as
// "floe split-right" and "floe agent wait": what they take, what they ask
// the server, what they print and how they exit.
package cli

import (
	"io"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/stage"
)

// PaneEnv holds each pane's ID, so a command acts on the window it runs in.
const PaneEnv = "FLOE_PANE"

// Server is a connection to the floe server; remote.Client implements it.
type Server interface {
	// Request returns a channel for the command's result.
	Request(cmd domain.Command) <-chan domain.Result
	// Events is closed after Detached, which also comes if the connection
	// breaks.
	Events() <-chan domain.Event
	// Changed signals, coalesced, when a screen read with Grid changes.
	Changed() <-chan struct{}
	// Grid returns a screenful of a pane from line top on, or from as near to it
	// as there is, which for domain.Live is the screen itself.
	Grid(pane domain.PaneID, top int) (domain.Grid, bool)
	// State is as of the screen that Grid returned last.
	State(pane domain.PaneID) (domain.PaneState, bool)
	Close()
}

// SandboxProject is what the program for sandboxes says of the project of a folder: the
// folder that it works at, whether that is a checkout of a repository of its own, and
// whether anything has run in a sandbox there.
type SandboxProject struct {
	Root            string
	Repository, Ran bool
}

// GateServer is a Server as it can be reached from inside a sandbox.
type GateServer interface {
	Server
	// Own returns the window that this runs in.
	Own() (domain.PaneID, error)
	// Unread says why Grid last had nothing of a window, or nil if that has closed.
	Unread(pane domain.PaneID) error
	// Said returns what floe prints of "jobs" or "tasks", of the "job" or "task" called
	// name, or as the "proof" of that job, with or without --json. Inside a sandbox the
	// server says that, and no more of jobs and tasks.
	Said(what, name string, asJSON bool) (string, error)
	// Output returns which run of a check of a job is meant and how it went, and what it
	// printed.
	Output(job, criterion, task string, before bool, finding int) (what, text string, err error)
	// Apply applies a job whose agents, checks and worktrees the server sees to itself, and
	// returns what floe job apply prints of it. programs finds those that the plan names.
	// dir is the folder of a job that there is already, or "".
	Apply(spec domain.JobSpec, dir string, lead bool, programs func(dir string, leader bool, agents, reviewers []string) (domain.ApplyJob, error)) (string, error)
}

// Keybinds are the key bindings in effect and the file that sets them.
type Keybinds struct {
	Path     string
	Keymap   input.Keymap
	Problems []error
}

// Options connect the commands to the rest of floe.
type Options struct {
	// Gate is set inside a sandbox, where a window's gate is all there is of floe. It knows
	// which window that is, and nothing else here does. Dial returns a GateServer then.
	Gate bool
	// Dial never starts a server. Without one it fails with NotRunning.
	Dial       func() (Server, error)
	NotRunning error
	// Went reports whether an error of the server's is that it went away, as it does when
	// a newer floe takes its place, and OtherBuild whether one of Dial is that it is another
	// build than this one.
	Went, OtherBuild func(error) bool
	// Replace has another program go on in this process, and returns only if it cannot.
	Replace func(exe string, args, env []string) error
	// Apart reports whether a sandbox hides what this process descends from.
	Apart func() bool
	// DialOrStart starts a server if there is none.
	DialOrStart func() (Server, error)
	// Attach shows a session in this terminal until it is detached. first
	// says which, as AttachSession or CreateSession. The server is that of
	// host, or with "" the one here.
	Attach     func(host string, first domain.Command) error
	KillServer func() error
	Keybinds   func() (Keybinds, error)
	Machines   func() (Machines, error)
	// Profile records what the server and its clients do for d, into dir.
	Profile func(dir string, d time.Duration) ([]stage.Recording, error)
	// Release is floe's version.
	Release string
	// Checks returns what runs the checks of a job before its work begins, as the
	// server runs them once it is done.
	Checks    func() Checks
	JobFiles  JobFiles
	Worktrees Worktrees
	// SandboxHome returns where the sandbox keeps its files for the project of a folder, if
	// anything has run in a sandbox there. Without it nothing is said of that.
	SandboxHome func(dir string) (string, bool)
	// SandboxProject returns what the sandbox says of the project of a folder, if it says
	// anything. Without it floe goes by git alone for where a project begins.
	SandboxProject func(dir string) (SandboxProject, bool)
	// Guests returns what of fsb's own options lets a sandbox that the user starts by hand
	// in a window reach floe. Without it nothing is said or changed of them.
	Guests func() (GuestOptions, error)
}

// JobFiles reads the files that describe jobs.
type JobFiles interface {
	// Read has a line in its error for each mistake.
	Read(io.Reader) (domain.JobSpec, error)
	// Place says, as Read does, where in a text that Read took mistakes are that it
	// cannot know of.
	Place(text []byte, mistakes []domain.SpecMistake) error
}

// Worktrees finds and makes the git worktrees that agents work in.
type Worktrees interface {
	// Ensure returns the worktree of a branch in the repository that holds from, and
	// makes what is missing.
	Ensure(from, branch string) (Worktree, error)
	// Undo removes what Ensure made, but no work that is not committed.
	Undo(from, branch string, made Worktree) error
	// Root is the top of the checkout that holds dir, or dir if none does.
	Root(dir string) string
	// Inside reports whether dir is in a checkout.
	Inside(dir string) bool
}

// Worktree is one that was found or made.
type Worktree struct {
	Path               string
	Created, NewBranch bool
}

// GuestOptions are the lines in the options file of fsb that allow floe's gates. Missing
// returns those that are not there, Allow adds and returns them, and Forget takes them out.
type GuestOptions interface {
	Missing() ([]string, error)
	Allow() ([]string, error)
	Forget() error
}

// Checks runs checks, as service.CheckRunner does. Close ends those that still run.
type Checks interface {
	Start(c domain.Check, env []string)
	Ended() <-chan struct{}
	TakeEnded() []domain.CheckEnd
	Close()
}

// App is floe's command line, connected to the rest of floe.
type App struct {
	opts     Options
	commands []command
	// host is the machine --remote names, or "".
	host string
}

// New builds the command line.
func New(opts Options) *App {
	a := &App{opts: opts}
	a.commands = a.buildCommands()
	return a
}
