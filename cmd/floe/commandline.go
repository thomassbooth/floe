package main

import (
	"errors"
	"io"
	"os"
	"syscall"

	"github.com/thomassbooth/floe/internal/adapter/cli"
	"github.com/thomassbooth/floe/internal/adapter/jobfile"
	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/settings"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/adapter/worktree"
	"github.com/thomassbooth/floe/internal/domain"
)

// commandLine connects floe's commands to the server and the settings.
func commandLine() *cli.App {
	return cli.New(cli.Options{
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

// serverWent also takes in how a connection breaks before the server has greeted.
func serverWent(err error) bool {
	for _, how := range []error{remote.ErrLostServer, io.EOF, io.ErrUnexpectedEOF, syscall.ECONNRESET, syscall.EPIPE} {
		if errors.Is(err, how) {
			return true
		}
	}
	return false
}

func dialCommands(missing whenNotRunning) (cli.Server, error) {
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
