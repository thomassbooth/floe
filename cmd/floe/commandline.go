package main

import (
	"errors"
	"io"
	"os"
	"strconv"
	"syscall"

	"github.com/thomassbooth/floe/internal/adapter/cli"
	"github.com/thomassbooth/floe/internal/adapter/jobfile"
	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/sandbox"
	"github.com/thomassbooth/floe/internal/adapter/settings"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/adapter/worktree"
	"github.com/thomassbooth/floe/internal/domain"
)

// commandLine connects floe's commands to the server and the settings.
func commandLine() *cli.App {
	return cli.New(cli.Options{
		Gate:        gatePath() != "",
		Guests:      func() (cli.GuestOptions, error) { return guestGates(defaultPlace().Path) },
		Dial:        func() (cli.Server, error) { return dialCommands(giveUp) },
		NotRunning:  socket.ErrNotRunning,
		Went:        serverWent,
		OtherBuild:  func(err error) bool { return errors.Is(err, remote.ErrOtherBuild) },
		Replace:     syscall.Exec,
		Apart:       func() bool { return serverPlace().Apart() },
		DialOrStart: func() (cli.Server, error) { return dialCommands(startOne) },
		Attach:      runClient,
		KillServer:  killServer,
		Keybinds:    readKeybinds,
		Machines:    openMachines,
		Profile:     recordProfiles,
		Release:     release(),
		Checks:      func() cli.Checks { return newChecks() },
		JobFiles:    jobFiles{},
		Worktrees:   gitWorktrees{},
		SandboxHome: sandboxHome,
		SandboxProject: func(dir string) (cli.SandboxProject, bool) {
			root, repository, ran, ok := sandbox.ProjectOf(sandboxProgram(), dir)
			return cli.SandboxProject{Root: root, Repository: repository, Ran: ran}, ok
		},
	})
}

// jobFiles implements cli.JobFiles.
type jobFiles struct{}

func (jobFiles) Read(r io.Reader) (domain.JobSpec, error) { return jobfile.Read(r) }

func (jobFiles) Place(text []byte, mistakes []domain.SpecMistake) error {
	return jobfile.Place(text, mistakes)
}

// gitWorktrees implements cli.Worktrees.
type gitWorktrees struct{}

func (gitWorktrees) Ensure(from, branch string) (cli.Worktree, error) {
	tree, err := worktree.Ensure(from, branch)
	return cli.Worktree(tree), err
}

func (gitWorktrees) Undo(from, branch string, made cli.Worktree) error {
	return worktree.Undo(from, branch, worktree.Result(made))
}

func (gitWorktrees) Root(dir string) string { return worktree.Root(dir) }

func (gitWorktrees) Inside(dir string) bool { return worktree.Inside(dir) }

var _ cli.GateServer = (*remote.GateClient)(nil)

// sandboxProgram is the fsb that the user's settings name, or "" for the one on PATH.
func sandboxProgram() string {
	if path, err := settings.ConfigPath(); err == nil {
		conf, _ := settings.ReadConfig(path)
		return conf.SandboxProgram
	}
	return ""
}

// sandboxHome is where the user's fsb keeps its files for the project of a folder, if
// anything has run in a sandbox there.
func sandboxHome(dir string) (string, bool) {
	return sandbox.Home(sandboxProgram(), dir)
}

// repositoryOf is what the user's fsb says of a folder as a checkout of a repository, which
// is all that floe's git for a sandbox goes by.
func repositoryOf(dir string) (worktree.Held, error) {
	r, err := sandbox.RepositoryOf(sandboxProgram(), dir)
	return worktree.Held{Root: r.Root, Common: r.Common, GitDir: r.GitDir}, err
}

// serverWent also takes in how a connection breaks before the server has greeted.
func serverWent(err error) bool {
	for _, how := range []error{remote.ErrLostServer, io.EOF, io.ErrUnexpectedEOF, syscall.ECONNRESET, syscall.EPIPE} {
		if errors.Is(err, how) {
			return true
		}
	}
	return false
}

// gatePath is where floe's server is reached from inside a sandbox, or "" elsewhere. A sandbox
// has the gate of its window in its environment, and not the server's own socket.
func gatePath() string {
	if os.Getenv(insideEnv) != "" {
		return ""
	}
	return os.Getenv(gateEnv)
}

func dialCommands(missing whenNotRunning) (cli.Server, error) {
	if path := gatePath(); path != "" {
		conn, err := socket.DialGate(path)
		if err != nil {
			return nil, err
		}
		client := remote.NewGateClient(conn)
		// A sandbox with several windows has one gate for them all.
		if window, err := strconv.Atoi(os.Getenv(cli.PaneEnv)); err == nil {
			client.From(window)
		}
		return client, nil
	}
	client, err := dialServer(serverPlace(), missing)
	if err != nil {
		// A nil *remote.Client would be a Server that is not nil.
		return nil, err
	}
	return client, nil
}

// serverPlace prefers the server that runs this window.
func serverPlace() socket.Place {
	if path := os.Getenv(insideEnv); path != "" {
		return socket.Place{Path: path}
	}
	return defaultPlace()
}

func readKeybinds() (cli.Keybinds, error) {
	path, err := settings.KeybindsPath()
	if err != nil {
		return cli.Keybinds{}, err
	}
	km, problems := settings.ReadKeybinds(path)
	return cli.Keybinds{Path: path, Keymap: km, Problems: problems}, nil
}
