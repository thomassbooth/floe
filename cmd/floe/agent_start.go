package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/worktree"
	"github.com/thomassbooth/floe/internal/domain"
)

// defaultReadyTimeout is how long start --prompt waits for the agent to be
// ready for its prompt.
const defaultReadyTimeout = time.Minute

// startAgent opens a window running a program, such as an agent, and
// prints its target.
func startAgent(args []string) error {
	flags := newFlags("start")
	session := flags.String("session", "", "the session to open the window in")
	dir := flags.String("dir", "", "the directory to run in")
	name := flags.String("name", "", "the window's name")
	branch := flags.String("worktree", "", "run in a git worktree of this branch")
	prompt := flags.String("prompt", "", "a first prompt for the agent")
	wait := flags.Bool("wait", false, "wait for the agent to finish with the prompt")
	timeout := flags.Duration("timeout", defaultReadyTimeout, "how long to wait for the agent to be ready for the prompt")
	// The command starts at the first argument that is not a flag, so
	// its own flags are left to it.
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return fmt.Errorf("agent start: %w (floe agent help lists what it takes)", err)
	}
	command := flags.Args()
	if len(command) == 0 {
		return errors.New("agent start: name the COMMAND to run, such as: floe agent start -- claude")
	}
	if *wait && *prompt == "" {
		return errors.New("agent start: --wait waits for the agent to finish with --prompt, so it needs one")
	}
	program, err := exec.LookPath(command[0])
	if err != nil {
		return fmt.Errorf("agent start: %w", err)
	}
	// The server runs elsewhere, so paths must not depend on where this
	// command runs.
	if program, err = filepath.Abs(program); err != nil {
		return err
	}
	where := *dir
	if where == "" {
		if where, err = os.Getwd(); err != nil {
			return err
		}
	}
	if where, err = filepath.Abs(where); err != nil {
		return err
	}
	if *branch != "" {
		tree, err := worktree.Ensure(where, *branch)
		if err != nil {
			return fmt.Errorf("agent start: %w", err)
		}
		if tree.Created {
			what := "branch " + *branch
			if tree.NewBranch {
				what = "new " + what
			}
			fmt.Fprintf(os.Stderr, "floe: made a worktree for %s in %s\n", what, tree.Path)
		}
		where = tree.Path
		if *name == "" {
			*name = *branch
		}
	}

	conn, err := connectAgents()
	if err != nil {
		return err
	}
	defer conn.Close()
	r := request(conn.client, domain.StartAgent{
		From:    conn.here,
		Session: *session,
		Dir:     where,
		Program: domain.Program{Args: append([]string{program}, command[1:]...), Env: os.Environ()},
		Name:    *name,
	})
	if r.Err != nil {
		return r.Err
	}
	if len(r.Windows) != 1 {
		return errors.New("the floe server did not say which window it opened")
	}
	win := r.Windows[0]
	fmt.Println(win.Target())
	if *prompt == "" {
		return nil
	}

	windows, _, err := conn.windows()
	if err != nil {
		return err
	}
	err = conn.follow(win, windows, func(s sighting) (bool, error) {
		win.Agent = s.agent
		switch {
		case s.gone:
			return true, &exitError{code: exitGone, err: errors.New("the window closed")}
		case s.agent.State == domain.AgentBlocked:
			return true, blockedError(s.agent)
		}
		return s.agent.State == domain.AgentIdle, nil
	}, timeLimit(*timeout))
	if err := describe(err, win, "to be ready for a prompt; does it report its state? (floe agent install claude)"); err != nil {
		return err
	}
	return conn.prompt(win, windows, *prompt, *wait, defaultStartTimeout, 0)
}
