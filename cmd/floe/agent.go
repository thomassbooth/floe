package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/script"
)

const agentUsage = `usage: floe agent <command> [arguments]

Works with the coding agents, such as Claude Code, in floe's windows: see
what they are doing, start them, prompt them and wait for them, from a
script or from another agent.

Commands:
  list [--all] [--json]
        list the agents: their window, its name, the kind of agent, its
        status, for how long, and what a blocked one is asking. --all
        lists every window, with an agent or not
  start [--session S] [--dir D] [--name N] [--worktree BRANCH]
        [--prompt TEXT [--wait]] [--timeout D] [--] COMMAND [ARGS...]
        open a window running COMMAND, found on your PATH and run with
        your environment, and print its TARGET. It runs in D, or else in
        the current directory, and the window closes when it exits.
        --worktree runs it in a git worktree of BRANCH instead, made if
        needed beside the repository, in <repo>-worktrees/<branch>.
        --prompt waits for the agent to be idle, up to --timeout (1m),
        then prompts it as prompt does
  prompt TARGET TEXT [--wait] [--timeout D] [--start-timeout D]
        type TEXT into the agent and press enter. Refused while it is
        blocked, so a prompt never answers its question by mistake.
        --wait then waits for it to start working (--start-timeout, 30s)
        and to stop again
  wait TARGET [--until STATE] [--timeout D]
        wait until the agent is idle, working or blocked; done, which is
        not working (the default); or exit, which is its window closed or
        the agent gone
  read [TARGET] [--lines N] [--scrollback]
        print the text on the window's screen, with its history too with
        --scrollback; --lines prints only the last N lines
  events [--json]
        print every agent's status, then each change to it, until
        interrupted. --json prints a JSON object per line
  report STATE [--kind NAME] [--message TEXT]
        say what the agent in this window is doing: idle, working,
        blocked, or none once it has exited. An agent's word wins over
        what floe sees on its screen until it reports none
  report --hook [STATE] [--kind NAME]
        the same, from an agent's hook: reads the hook's JSON on stdin,
        takes the state from its event (as Claude Code names them) unless
        STATE is given, and a blocked agent's message from its "message".
        It never fails and prints nothing, so it cannot get in the
        agent's way, and outside floe it does nothing
  install claude [--settings FILE]
        make Claude Code report to floe, with hooks in its settings:
        $CLAUDE_CONFIG_DIR/settings.json, or else ~/.claude/settings.json
  uninstall claude [--settings FILE]
        take floe's hooks out of those settings, and only floe's
  status [--settings FILE]
        say whether this runs inside floe, whether the server is up, and
        whether Claude Code's hooks are installed
  help  show this help

` + script.TargetHelp + `

A duration D is like 90s, 5m or 1h; 0 means no limit, the default unless
given above.

Exit codes:
  0    done
  1    something went wrong, such as an unknown TARGET or no server
  2    the agent is blocked, waiting for someone to answer it
  3    the window closed, or the agent exited
  124  timed out
  130  interrupted, as by ctrl+c

Agents other than Claude Code can report what they do by running
"floe agent report STATE --kind NAME" from their own hooks: FLOE_PANE in
their environment says which window they are in.
`

// Exit codes beyond 0 and 1, so a script can tell how a wait ended.
const (
	exitBlocked = 2
	exitGone    = 3
	exitTimeout = 124
)

// exitError is an error with an exit code of its own.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

// exitCode is the code floe exits with for err.
func exitCode(err error) int {
	var e *exitError
	if errors.As(err, &e) {
		return e.code
	}
	return 1
}

// runAgent runs one of the floe agent commands.
func runAgent(args []string) error {
	if len(args) == 0 || isHelp(args[0]) {
		fmt.Print(agentUsage)
		return nil
	}
	commands := map[string]func([]string) error{
		"list":      listAgents,
		"start":     startAgent,
		"prompt":    promptAgent,
		"wait":      waitAgent,
		"read":      readAgent,
		"events":    agentEvents,
		"report":    reportAgent,
		"install":   installHooks,
		"uninstall": uninstallHooks,
		"status":    agentStatus,
	}
	run, ok := commands[args[0]]
	if !ok {
		fmt.Fprint(os.Stderr, agentUsage)
		return fmt.Errorf("unknown agent command %q", args[0])
	}
	err := run(args[1:])
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(agentUsage)
		return nil
	}
	return err
}

func isHelp(arg string) bool {
	return arg == "help" || arg == "-h" || arg == "--help"
}

// newFlags makes the flag set for an agent command, which reports its
// errors rather than printing them.
func newFlags(name string) *flag.FlagSet {
	flags := flag.NewFlagSet("agent "+name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags
}

// parseArgs parses flags wherever they are among args, as people type
// them: "prompt main:2 'fix it' --wait". It returns the other arguments.
// Everything after "--" is an argument, even if it starts with a dash.
func parseArgs(flags *flag.FlagSet, args []string) ([]string, error) {
	var positional, tail []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, tail = args[:i], args[i+1:]
	}
	for {
		if err := flags.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, fmt.Errorf("%s: %w (floe agent help lists what it takes)", flags.Name(), err)
		}
		args = flags.Args()
		if len(args) == 0 {
			break
		}
		positional, args = append(positional, args[0]), args[1:]
	}
	return append(positional, tail...), nil
}

// wantArgs checks how many arguments a command was given.
func wantArgs(flags *flag.FlagSet, args []string, least, most int, what string) error {
	if len(args) < least || len(args) > most {
		return fmt.Errorf("%s takes %s (floe agent help lists what it takes)", flags.Name(), what)
	}
	return nil
}

// dialInside connects to the server this pane belongs to, or outside floe
// to the default one. It never starts a server.
func dialInside() (*remote.Client, error) {
	path := os.Getenv(insideEnv)
	if path == "" {
		path = socket.DefaultPath()
	}
	return dialServer(path, giveUp)
}

// request sends a command and waits for its result.
func request(client *remote.Client, cmd domain.Command) domain.Result {
	return requestWithin(client, cmd, msgTimeout)
}

// requestWithin sends a command and waits up to d for its result.
func requestWithin(client *remote.Client, cmd domain.Command, d time.Duration) domain.Result {
	select {
	case r := <-client.Request(cmd):
		return r
	case <-time.After(d):
		return domain.Result{Err: errors.New("the floe server did not answer")}
	}
}

// agentConn is a connection to the server for one agent command, which
// knows where it runs.
type agentConn struct {
	client *remote.Client
	// here is the pane the command runs in, or zero outside floe.
	here domain.PaneID
}

// connectAgents connects to the server for an agent command.
func connectAgents() (*agentConn, error) {
	here, err := currentPane()
	if err != nil {
		return nil, err
	}
	client, err := dialInside()
	if err != nil {
		return nil, err
	}
	return &agentConn{client: client, here: here}, nil
}

func (c *agentConn) Close() { c.client.Close() }

// windows lists every window, and the session used most recently.
func (c *agentConn) windows() ([]domain.WindowInfo, domain.SessionID, error) {
	r := request(c.client, domain.ListWindows{})
	return r.Windows, r.Session, r.Err
}

// resolve finds the window a target names.
func (c *agentConn) resolve(target string) (domain.WindowInfo, []domain.WindowInfo, error) {
	windows, recent, err := c.windows()
	if err != nil {
		return domain.WindowInfo{}, nil, err
	}
	w, err := script.ResolveTarget(target, windows, script.Place{Pane: c.here, Recent: recent})
	return w, windows, err
}
