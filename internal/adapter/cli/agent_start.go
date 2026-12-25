package cli

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/worktree"
	"github.com/thomassbooth/floe/internal/domain"
)

const defaultReadyTimeout = time.Minute

func (a *App) startAgent(args []string) error {
	flags := newFlags("agent start")
	session := flags.String("session", "", "the session to open the window in")
	dir := flags.String("dir", "", "the directory to run in")
	name := flags.String("name", "", "the window's name")
	branch := flags.String("worktree", "", "run in a git worktree of this branch")
	prompt := flags.String("prompt", "", "a first prompt for the agent")
	wait := flags.Bool("wait", false, "wait for the agent to finish with the prompt")
	noFocus := flags.Bool("no-focus", false, "leave focus where it is")
	timeout := flags.Duration("timeout", defaultReadyTimeout, "how long to wait for the agent to be ready for the prompt")
	// The command starts at the first argument that is not a flag, so
	// its own flags are left to it.
	command, err := parseFlags(flags, args)
	if err != nil {
		return err
	}
	if len(command) == 0 {
		return usageErr(errors.New("agent start: name the COMMAND to run, such as: floe agent start -- claude"))
	}
	if *wait && *prompt == "" {
		return usageErr(errors.New("agent start: --wait waits for the agent to finish with --prompt, so it needs one"))
	}
	program, err := programFor(command)
	if err != nil {
		return fmt.Errorf("agent start: %w", err)
	}
	where, err := absDir(*dir)
	if err != nil {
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

	conn, err := a.connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	create := domain.CreateWindow{Dir: where, Program: program, Name: *name, Background: *noFocus}
	r := conn.onSession(*session, create)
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
	if err := describe(err, win, "to be ready for a prompt; "+notReadyHint(win.Agent)); err != nil {
		return err
	}
	_, err = conn.prompt(win, windows, domain.PromptAgent{Text: *prompt, Follow: *wait}, defaultStartTimeout, 0)
	return err
}

func notReadyHint(a domain.Agent) string {
	hint := reportHint(a.Kind)
	if a.State == domain.AgentQuiet {
		hint = "it is quiet, and may be waiting for an answer; " + hint
	}
	return hint
}
