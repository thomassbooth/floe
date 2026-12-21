package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/script"
)

// command is one of floe's commands, such as "floe new-window".
type command struct {
	name string
	// args describes what it takes after its name, for help.
	args string
	// summary is its line in floe help.
	summary string
	// help says more, for floe NAME --help, after its usage line.
	help string
	// group is the heading it is listed under in floe help.
	group string
	// script marks a command that floe msg also runs, as it did before
	// these were commands of their own.
	script bool
	// hidden leaves it out of floe help, for another name of a command
	// that is listed.
	hidden bool
	run    func(args []string) error
}

// Groups of commands, in the order floe help lists them.
const (
	groupSessions = "Sessions"
	groupWindows  = "Windows"
	groupIO       = "Typing and reading"
	groupArrange  = "Arranging"
	groupAgents   = "Agents"
	groupOther    = "Other"
)

var groups = []string{groupSessions, groupWindows, groupIO, groupArrange, groupAgents, groupOther}

// Exit codes beyond 0 and 1, the same for every command, so a script can
// tell how a command ended.
const (
	// exitUsage is a mistake in the command itself: an unknown command or
	// flag, a missing argument, or a value that makes no sense.
	exitUsage = 2
	// exitGone is a window that closed, or an agent that exited, while
	// a command waited on it.
	exitGone = 3
	// exitBlocked is an agent waiting for someone to answer it.
	exitBlocked = 4
	exitTimeout = 124
)

const exitCodesHelp = `Exit codes:
  0    done
  1    something went wrong, such as no server or no such window
  2    a mistake in the command, such as an unknown flag
  3    the window closed, or the agent exited
  4    the agent is blocked, waiting for someone to answer it
  124  timed out
  130  interrupted, as by ctrl+c`

const usageHead = `usage: floe [COMMAND] [ARGUMENTS]

With no command, attach to the floe server, starting it if needed.
Run "floe COMMAND --help" for what a command takes.
`

const usageTail = `
Inside floe a command acts on the window, or the session, it runs in, even
when another has focus; outside, on the focused window of the most
recently used session. -t names another. Commands other than attach and
new never start a server.

` + script.TargetHelp + `

` + exitCodesHelp + `
`

// commands lists every command. It is filled in by init, since some
// commands, such as help, list the others.
var commands []command

func init() { commands = buildCommands() }

// buildCommands puts together every command: those with code of their
// own, then one for each key binding a script can use that has none, so
// that every action a key can do from a script is a command too.
func buildCommands() []command {
	all := slices.Concat(sessionCommands(), windowCommands(), ioCommands(), otherCommands())
	for _, m := range script.Messages() {
		if slices.ContainsFunc(all, func(c command) bool { return c.name == m.Name }) {
			continue
		}
		all = append(all, arrangeCommand(m))
	}
	return all
}

// findCommand finds a command by name.
func findCommand(name string) (command, bool) {
	i := slices.IndexFunc(commands, func(c command) bool { return c.name == name })
	if i < 0 {
		return command{}, false
	}
	return commands[i], true
}

// runCommand runs the command args name, or says why it cannot.
func runCommand(args []string) error {
	name := args[0]
	if isHelp(name) {
		if len(args) > 1 && !isHelp(args[1]) {
			return runCommand([]string{args[1], "--help"})
		}
		printUsage(os.Stdout)
		return nil
	}
	cmd, ok := findCommand(name)
	if !ok {
		return unknownCommand(name, "floe help lists them")
	}
	err := cmd.run(args[1:])
	if errors.Is(err, flag.ErrHelp) {
		cmd.printHelp(os.Stdout)
		return nil
	}
	return err
}

// unknownCommand explains a name that is not a command, which may be a
// key binding that only makes sense at a screen.
func unknownCommand(name, hint string) error {
	km := input.DefaultKeymap()
	if slices.ContainsFunc(slices.Concat(km.Bindings, km.Arrange), func(b input.Binding) bool { return b.Name == name }) {
		return usageErr(fmt.Errorf("%s only works from the keyboard", name))
	}
	return usageErr(fmt.Errorf("unknown command %q; %s", name, hint))
}

// printUsage prints floe help: every command, by group, with their
// summaries lined up across the groups.
func printUsage(w io.Writer) {
	fmt.Fprint(w, usageHead)
	width := 0
	for _, c := range commands {
		width = max(width, len(c.name))
	}
	for _, g := range groups {
		fmt.Fprintf(w, "\n%s:\n", g)
		for _, c := range commands {
			if c.group == g && !c.hidden {
				fmt.Fprintf(w, "  %-*s   %s\n", width, c.name, c.summary)
			}
		}
	}
	fmt.Fprint(w, usageTail)
}

// printHelp prints what a command takes and does.
func (c command) printHelp(w io.Writer) {
	fmt.Fprintf(w, "usage: floe %s", c.name)
	if c.args != "" {
		fmt.Fprintf(w, " %s", c.args)
	}
	fmt.Fprintf(w, "\n\n%s.\n", capitalize(c.summary))
	if c.help != "" {
		fmt.Fprintf(w, "\n%s\n", strings.TrimRight(c.help, "\n"))
	}
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func isHelp(arg string) bool {
	return arg == "help" || arg == "-h" || arg == "--help"
}

// exitError is an error with an exit code of its own.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

// usageErr marks err as a mistake in the command, which exits 2.
func usageErr(err error) error {
	return &exitError{code: exitUsage, err: err}
}

// exitCode is the code floe exits with for err.
func exitCode(err error) int {
	var e *exitError
	if errors.As(err, &e) {
		return e.code
	}
	return 1
}

// newFlags makes the flag set for a command, named as it is typed, such
// as "new-window" or "agent start". It reports its errors rather than
// printing them.
func newFlags(name string) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags
}

// helpHint says where to read what a command takes.
func helpHint(flags *flag.FlagSet) string {
	if agent, ok := strings.CutPrefix(flags.Name(), "agent "); ok && agent != "" {
		return "floe agent help lists what it takes"
	}
	return "floe " + flags.Name() + " --help says what it takes"
}

// parseFlags parses the flags before a command's first other argument,
// leaving the rest to it, as for a command line to run or text to type:
// "run -t 2 ls -la". "--" ends the flags.
func parseFlags(flags *flag.FlagSet, args []string) ([]string, error) {
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, err
		}
		return nil, usageErr(fmt.Errorf("%s: %w (%s)", flags.Name(), err, helpHint(flags)))
	}
	return flags.Args(), nil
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
		rest, err := parseFlags(flags, args)
		if err != nil {
			return nil, err
		}
		if len(rest) == 0 {
			break
		}
		positional, args = append(positional, rest[0]), rest[1:]
	}
	return append(positional, tail...), nil
}

// wantArgs checks how many arguments a command was given.
func wantArgs(flags *flag.FlagSet, args []string, least, most int, what string) error {
	if len(args) < least || len(args) > most {
		return usageErr(fmt.Errorf("%s takes %s (%s)", flags.Name(), what, helpHint(flags)))
	}
	return nil
}

// dialInside connects to the server this pane belongs to, or outside floe
// to the default one. It never starts a server.
func dialInside() (*remote.Client, error) {
	return dialServer(serverPath(), giveUp)
}

// serverPath is where the server this command means listens: the one
// this pane belongs to, or outside floe the default one.
func serverPath() string {
	if path := os.Getenv(insideEnv); path != "" {
		return path
	}
	return socket.DefaultPath()
}

// request sends a command and waits for its result.
func request(client *remote.Client, cmd domain.Command) domain.Result {
	return requestWithin(client, cmd, msgTimeout)
}

// msgTimeout is how long a command waits for the server to answer.
const msgTimeout = 10 * time.Second

// requestWithin sends a command and waits up to d for its result.
func requestWithin(client *remote.Client, cmd domain.Command, d time.Duration) domain.Result {
	select {
	case r := <-client.Request(cmd):
		return r
	case <-time.After(d):
		return domain.Result{Err: errors.New("the floe server did not answer")}
	}
}

// serverConn is a connection to the server for one command, which knows
// where it runs.
type serverConn struct {
	client *remote.Client
	// here is the pane the command runs in, or zero outside floe.
	here domain.PaneID
}

// connectServer connects to the server for a command. It never starts a
// server.
func connectServer() (*serverConn, error) {
	here, err := currentPane()
	if err != nil {
		return nil, err
	}
	client, err := dialInside()
	if err != nil {
		return nil, err
	}
	return &serverConn{client: client, here: here}, nil
}

func (c *serverConn) Close() { c.client.Close() }

// windows lists every window, and the session used most recently.
func (c *serverConn) windows() ([]domain.WindowInfo, domain.SessionID, error) {
	r := request(c.client, domain.ListWindows{})
	return r.Windows, r.Session, r.Err
}

// resolve finds the window a target names.
func (c *serverConn) resolve(target string) (domain.WindowInfo, []domain.WindowInfo, error) {
	windows, recent, err := c.windows()
	if err != nil {
		return domain.WindowInfo{}, nil, err
	}
	w, err := script.ResolveTarget(target, windows, script.Place{Pane: c.here, Recent: recent})
	return w, windows, err
}

// sessions lists every session.
func (c *serverConn) sessions() ([]domain.SessionInfo, error) {
	r := request(c.client, domain.ListSessions{})
	return r.Sessions, r.Err
}

// session finds the session called name.
func (c *serverConn) session(name string) (domain.SessionInfo, error) {
	all, err := c.sessions()
	if err != nil {
		return domain.SessionInfo{}, err
	}
	for _, s := range all {
		if s.Name == name {
			return s, nil
		}
	}
	return domain.SessionInfo{}, fmt.Errorf("no session called %q", name)
}

// script sends a command from a script, aimed at the window target names,
// or else at the window the command runs in, or outside floe at the
// focused window of the most recently used session.
func (c *serverConn) script(target string, cmd domain.Command) domain.Result {
	pane := c.here
	if target != "" {
		w, _, err := c.resolve(target)
		if err != nil {
			return domain.Result{Err: err}
		}
		pane = w.Pane
	}
	return request(c.client, domain.Scripted{Pane: pane, Command: cmd})
}

// withServer connects to the server, runs f, and disconnects.
func withServer(f func(*serverConn) error) error {
	conn, err := connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	return f(conn)
}
