package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/adapter/worktree"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

const defaultReadyTimeout = time.Minute

// plantTimeout is longer than the server gives git to make a worktree.
const plantTimeout = 90 * time.Second

func (a *App) startAgent(args []string) error {
	flags := newFlags("agent start")
	session := flags.String("session", "", "the session to open the window in")
	dir := flags.String("dir", "", "the directory to run in")
	name := flags.String("name", "", "the window's name")
	branch := flags.String("worktree", "", "run in a git worktree of this branch")
	prompt := flags.String("prompt", "", "a first prompt for the agent")
	wait := flags.Bool("wait", false, "wait for the agent to finish with the prompt")
	helper := flags.Bool("helper", false, "it works for the agent in this window, and starts minimized")
	noFocus := flags.Bool("no-focus", false, "leave focus where it is")
	timeout := flags.Duration("timeout", defaultReadyTimeout, "how long to wait for the agent to be ready for the prompt")
	sandbox := a.sandboxFlags(flags)
	// The command starts at the first argument that is not a flag, so
	// its own flags are left to it.
	command, err := parseFlags(flags, args)
	if err != nil {
		return err
	}
	if len(command) == 0 {
		return usageErr(errors.New("agent start: name the COMMAND to run, such as: floe agent start -- claude"))
	}
	choice, err := sandbox()
	if err != nil {
		return err
	}
	if *wait && *prompt == "" {
		return usageErr(errors.New("agent start: --wait waits for the agent to finish with --prompt, so it needs one"))
	}
	if _, err := exec.LookPath(command[0]); err != nil {
		return fmt.Errorf("agent start: %w", err)
	}
	where, err := absDir(*dir)
	if err != nil {
		return err
	}
	conn, err := a.connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	by, lost := conn.own()
	if lost != nil && *session == "" {
		return lost
	}
	if command, err = conn.forHelper(command); err != nil {
		return err
	}
	program, err := programFor(command)
	if err != nil {
		return fmt.Errorf("agent start: %w", err)
	}
	if *helper && by == 0 {
		return usageErr(errors.New("agent start: --helper is for an agent to start one that works for it, and this is no floe window"))
	}
	trees := worktrees{from: where}
	// planted is the worktree that the server made, for a window in a sandbox.
	var planted *domain.Planted
	from := where
	if *branch != "" {
		// Inside a sandbox this git is the sandbox's own. Outside, the server says first
		// whether the window will be in one, and then it makes the worktree itself.
		if _, inside := conn.client.(GateServer); !inside {
			r := requestWithin(conn.client, domain.PlantTree{Dir: where, Branch: *branch, Sandbox: choice, Agent: true}, plantTimeout)
			if r.Err != nil || r.Tree == nil {
				return fmt.Errorf("agent start: %w", cmp.Or(r.Err, errors.New("the floe server did not say whether the window is to be in a sandbox")))
			}
			if choice = domain.SandboxOff; r.Tree.Boxed {
				choice, planted = domain.SandboxOn, r.Tree
			}
		}
		if planted != nil {
			where = planted.Path
		} else {
			tree, err := worktree.Ensure(where, *branch)
			if err != nil {
				return fmt.Errorf("agent start: %w", err)
			}
			if tree.Created {
				trees.made = append(trees.made, madeTree{*branch, tree})
			}
			where = tree.Path
		}
		if *name == "" {
			*name = *branch
		}
	}
	made := domain.MadeTree{Branch: *branch, NewBranch: planted != nil && planted.NewBranch, Path: where}
	tell := func() {
		trees.tell()
		if planted != nil && planted.Created {
			fmt.Fprintln(os.Stderr, madeText(made))
		}
	}

	if !*helper {
		by = 0
	}
	create := domain.CreateWindow{Dir: where, Program: program, Name: *name, Background: *noFocus, Minimized: *helper, Leader: by, Sandbox: choice, Agent: true}
	r := conn.onSession(*session, create)
	if r.Err != nil {
		// Without an answer the agent may be at work there.
		if jobs, lost := conn.jobs(); lost != nil {
			tell()
		} else if trees.undo(jobs); planted != nil && planted.Created && !slices.ContainsFunc(tasksOf(jobs), func(o jobTask) bool { return o.Dir == made.Path }) {
			if gone := requestWithin(conn.client, domain.PlantTree{Dir: from, Branch: *branch, Sandbox: choice, Agent: true, Unmake: true, Made: made.Path, NewBranch: made.NewBranch}, plantTimeout); gone.Err != nil {
				fmt.Fprintf(os.Stderr, "floe: the worktree made for branch %s in %s is still there: %v\n", *branch, made.Path, gone.Err)
			}
		}
		return r.Err
	}
	tell()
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
	conn.guard = a.forAgentOutside(conn, windows, startedByAgent)
	err = conn.follow(win, func(s sighting) (bool, error) {
		win.Agent = s.agent
		if s.gone {
			return true, &exitError{code: exitGone, err: errors.New("the window closed")}
		}
		// The server keeps the prompt for one that asks something first.
		return s.agent.State == domain.AgentIdle || s.agent.State == domain.AgentBlocked, nil
	}, timeLimit(*timeout))
	if err := describe(err, win, "to be ready for a prompt; "+notReadyHint(win.Agent)); err != nil {
		return err
	}
	_, err = conn.prompt(win, domain.PromptAgent{Text: *prompt, First: true, Follow: *wait}, defaultStartTimeout, 0)
	return err
}

// forHelper changes the command of an agent that another one starts to help it.
// Commands of an agent whose windows share a server are only told apart once its
// first turn is over, and a helper's task is often done by then.
func (c *serverConn) forHelper(command []string) ([]string, error) {
	by, lost := c.own()
	if lost != nil {
		return alone(command), nil // only an agent's window is ever lost
	}
	if by == 0 {
		return command, nil
	}
	windows, _, err := c.windows()
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(windows, func(w domain.WindowInfo) bool { return w.Pane == by && w.Agent.Active() }) {
		return alone(command), nil
	}
	return command, nil
}

// alone changes the command of an agent whose windows would share a server, if it is
// one, so that the commands it runs can be told apart from the start.
func alone(command []string) []string {
	kind, _ := harness.OfProgram(command[0])
	if h, known := hooks.HarnessNamed(kind.Name); known && h.Alone != nil {
		return h.Alone(command)
	}
	return command
}

func notReadyHint(a domain.Agent) string {
	hint := reportHint(a.Kind)
	if a.State == domain.AgentQuiet {
		hint = "it is quiet, and may be waiting for an answer; " + hint
	}
	return hint
}
