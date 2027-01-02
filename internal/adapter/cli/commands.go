package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/observed"
	"github.com/thomassbooth/floe/internal/script"
)

type command struct {
	name    string
	args    string
	summary string
	help    string
	group   string
	// script marks a command floe msg also runs, as before it was a command.
	script bool
	// hidden leaves another name of a listed command out of floe help.
	hidden bool
	// remote marks a command that --remote can come before.
	remote bool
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
	exitGone    = 3
	exitBlocked = 4
	// exitFailed is an agent that stopped because its turn failed.
	exitFailed = 5
	// exitQuiet is an agent that stopped, floe cannot tell why.
	exitQuiet   = 6
	exitTimeout = 124
)

const exitCodesHelp = `Exit codes:
  0    done
  1    something went wrong, such as no server or no such window
  2    a mistake in the command, such as an unknown flag
  3    the window closed, or the agent exited
  4    the agent is blocked, waiting for someone to answer it, or stuck
       on its task
  5    the agent's turn failed, as when its API is overloaded, its task
       stopped before it was done, or its job is paused or its check failed
  6    the agent has gone quiet: it is done, or waiting for an answer
  124  timed out
  130  interrupted, as by ctrl+c`

const usageHead = `usage: floe [--remote HOST] [COMMAND] [ARGUMENTS]

With no command, attach to the floe server, starting it if needed. With
--remote that is the server on another machine, reached with ssh, which takes
HOST; only no command, attach and new work there.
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

// buildCommands adds a command for each key binding a script can use that
// has none, so every action a key can do from a script is a command too.
func (a *App) buildCommands() []command {
	all := slices.Concat(a.sessionCommands(), a.windowCommands(), a.ioCommands(), a.otherCommands())
	for _, m := range script.Messages() {
		if slices.ContainsFunc(all, func(c command) bool { return c.name == m.Name }) {
			continue
		}
		all = append(all, a.arrangeCommand(m))
	}
	return all
}

func (a *App) findCommand(name string) (command, bool) {
	i := slices.IndexFunc(a.commands, func(c command) bool { return c.name == name })
	if i < 0 {
		return command{}, false
	}
	return a.commands[i], true
}

// Run runs the command args names, with its arguments; args must not be
// empty. ExitCode turns its error into an exit code.
func (a *App) Run(args []string) error {
	if host, rest, ok := cutRemote(args); ok {
		return a.runRemote(host, rest)
	}
	name := args[0]
	if isHelp(name) {
		if len(args) > 1 && !isHelp(args[1]) {
			return a.Run([]string{args[1], "--help"})
		}
		a.printUsage(os.Stdout)
		return nil
	}
	cmd, ok := a.findCommand(name)
	if !ok {
		return unknownCommand(name, "floe help lists them")
	}
	if _, _, late := cutRemote(args[1:]); late && cmd.remote {
		return usageErr(fmt.Errorf("--remote goes before the command: floe --remote HOST %s", name))
	}
	if a.opts.Gate && !slices.Contains(inSandbox, name) && !slices.ContainsFunc(args[1:], isHelp) {
		return ErrInSandbox(name)
	}
	err := cmd.run(args[1:])
	if errors.Is(err, flag.ErrHelp) {
		cmd.printHelp(os.Stdout)
		return nil
	}
	return err
}

// inSandbox are the commands of which a sandbox allows at least a part. Of any other it is
// better said here, as some would act on what is in the sandbox instead, such as start a server.
var inSandbox = []string{
	"new-window", "split-right", "split-down", "rename-window", "kill-window", "close",
	"send-keys", "run", "read", "wait-output", "agent", "task", "job", "keys", "msg", "help", "version",
}

// ErrInSandbox refuses a command of floe inside a sandbox.
func ErrInSandbox(name string) error {
	return fmt.Errorf("a sandbox does not allow floe %s: run it in a window that is not in one", name)
}

// cutRemote takes --remote HOST from the front of args. host is "" if args end
// there.
func cutRemote(args []string) (host string, rest []string, ok bool) {
	if len(args) == 0 {
		return "", nil, false
	}
	for _, flag := range []string{"--remote", "-remote"} {
		if host, ok := strings.CutPrefix(args[0], flag+"="); ok {
			return host, args[1:], true
		}
		if args[0] == flag {
			if len(args) == 1 {
				return "", nil, true
			}
			return args[1], args[2:], true
		}
	}
	return "", nil, false
}

// runRemote refuses what would act on this machine, or fail over there.
func (a *App) runRemote(host string, args []string) error {
	if host == "" {
		return usageErr(errors.New("--remote takes the machine to connect to, as you would name it for ssh: floe --remote HOST"))
	}
	if len(args) == 0 {
		return a.opts.Attach(host, domain.AttachSession{})
	}
	if !isHelp(args[0]) {
		cmd, ok := a.findCommand(args[0])
		if !ok {
			return unknownCommand(args[0], "floe help lists them")
		}
		if !cmd.remote {
			return usageErr(fmt.Errorf("%[1]s does not work with --remote, only attach and new do; run floe %[1]s on %[2]s itself", args[0], host))
		}
	}
	a.host = host
	return a.Run(args)
}

// unknownCommand also explains a key binding that only makes sense at a
// screen.
func unknownCommand(name, hint string) error {
	if input.DefaultKeymap().Has(name) {
		return usageErr(fmt.Errorf("%s only works from the keyboard", name))
	}
	return usageErr(fmt.Errorf("unknown command %q; %s", name, hint))
}

func (a *App) printUsage(w io.Writer) {
	fmt.Fprint(w, usageHead)
	width := 0
	for _, c := range a.commands {
		width = max(width, len(c.name))
	}
	for _, g := range groups {
		fmt.Fprintf(w, "\n%s:\n", g)
		for _, c := range a.commands {
			if c.group == g && !c.hidden {
				fmt.Fprintf(w, "  %-*s   %s\n", width, c.name, c.summary)
			}
		}
	}
	fmt.Fprint(w, usageTail)
}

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

type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

func usageErr(err error) error {
	return &exitError{code: exitUsage, err: err}
}

// ExitCode is the code to exit with after err, as floe help lists them.
func ExitCode(err error) int {
	var e *exitError
	if errors.As(err, &e) {
		return e.code
	}
	return 1
}

// newFlags names the flag set as the command is typed, such as "agent start".
func newFlags(name string) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags
}

func helpHint(flags *flag.FlagSet) string {
	for _, group := range []string{"agent", "task", "job"} {
		if strings.HasPrefix(flags.Name(), group+" ") {
			return "floe " + group + " help lists what it takes"
		}
	}
	return "floe " + flags.Name() + " --help says what it takes"
}

// parseFlags parses only the flags before the first other argument, leaving
// the rest, such as a command line, to the command: "run -t 2 ls -la".
func parseFlags(flags *flag.FlagSet, args []string) ([]string, error) {
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, err
		}
		return nil, usageErr(fmt.Errorf("%s: %w (%s)", flags.Name(), err, helpHint(flags)))
	}
	// Only here can "-t ''" be told from no -t at all, which means this window.
	var err error
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "t" && f.Value.String() == "" {
			err = usageErr(fmt.Errorf("%s: %w", flags.Name(), script.ErrEmptyTarget))
		}
	})
	if err != nil {
		return nil, err
	}
	return flags.Args(), nil
}

// parseArgs parses flags anywhere among args, as people type them:
// "prompt main:2 'fix it' --wait". Everything after "--" is an argument.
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

func wantArgs(flags *flag.FlagSet, args []string, least, most int, what string) error {
	if len(args) < least || len(args) > most {
		return usageErr(fmt.Errorf("%s takes %s (%s)", flags.Name(), what, helpHint(flags)))
	}
	return nil
}

// Request sends cmd and waits a while for its result.
func Request(client Server, cmd domain.Command) domain.Result {
	return requestWithin(client, cmd, msgTimeout)
}

const msgTimeout = 10 * time.Second

func requestWithin(client Server, cmd domain.Command, d time.Duration) domain.Result {
	select {
	case r := <-client.Request(cmd):
		return r
	case <-time.After(d):
		return domain.Result{Err: errors.New("the floe server did not answer")}
	}
}

type serverConn struct {
	client Server
	// here is zero outside floe, and where lost says why it is not known.
	here     domain.PaneID
	lost     error
	watching bool
	// guard is set if an agent outside reads what an agent that is waited for says.
	guard bool
}

// events asks the server, the first time, to tell of sessions and agents as
// they change. It begins with those there are, so nothing that changed since
// they were last asked for is missed.
func (c *serverConn) events() <-chan domain.Event {
	if !c.watching {
		c.watching = true
		// If it fails the server is lost, which the events say too.
		requestWithin(c.client, domain.Watch{}, msgTimeout)
	}
	return c.client.Events()
}

// connectServer never starts a server.
func (a *App) connectServer() (*serverConn, error) {
	here, err := a.window()
	if err != nil {
		return nil, err
	}
	client, err := a.opts.Dial()
	if err != nil {
		return nil, err
	}
	if g, ok := client.(GateServer); ok {
		if here, err = g.Own(); err != nil {
			client.Close()
			return nil, err
		}
		return &serverConn{client: client, here: here}, nil
	}
	conn := &serverConn{client: client, here: here}
	h, in, shared := a.sharedAgent()
	if !shared {
		return conn, nil
	}
	r := requestWithin(client, domain.FindConversation{Conversation: in}, msgTimeout)
	switch {
	case r.Err != nil:
		client.Close()
		return nil, r.Err
	case len(r.Windows) == 1:
		conn.here = r.Windows[0].Pane
	default:
		conn.here, conn.lost = 0, lostError(h)
	}
	return conn, nil
}

// sharedAgent returns the conversation that ran this command, if that was by a
// process that several windows share. PaneEnv is then that of the window which
// started it. Both have to say so: a window opened by such a command inherits the
// variable, but not the process above.
func (a *App) sharedAgent() (hooks.Harness, domain.Conversation, bool) {
	for _, h := range hooks.Harnesses() {
		if h.Shared == nil || h.ConversationEnv == "" {
			continue
		}
		id := os.Getenv(h.ConversationEnv)
		if id == "" {
			continue
		}
		above := process.Ancestors(os.Getpid())
		// Where a sandbox hides them, the conversation is the better guess: a window
		// may be another's, while a conversation that none shows is only refused.
		if slices.ContainsFunc(above, func(p observed.Process) bool { return h.Shared(process.Args(p.PID)) }) || a.opts.Apart != nil && a.opts.Apart() {
			return h, domain.Conversation{Kind: h.Name, ID: id}, true
		}
	}
	return hooks.Harness{}, domain.Conversation{}, false
}

func lostError(h hooks.Harness) error {
	return fmt.Errorf("floe does not know which window this %s is in, as its windows share one server. "+
		"Name the window as SESSION:WINDOW where the command takes one. %s", harness.Product(h.Name), h.Unplaced)
}

// own is the window that the command runs in, or zero outside floe.
func (c *serverConn) own() (domain.PaneID, error) { return c.here, c.lost }

func (c *serverConn) Close() { c.client.Close() }

// windows also returns the session used most recently.
func (c *serverConn) windows() ([]domain.WindowInfo, domain.SessionID, error) {
	r := Request(c.client, domain.ListWindows{})
	return r.Windows, r.Session, r.Err
}

func (c *serverConn) resolve(target string) (domain.WindowInfo, []domain.WindowInfo, error) {
	windows, recent, err := c.windows()
	if err != nil {
		return domain.WindowInfo{}, nil, err
	}
	w, err := script.ResolveTarget(target, windows, script.Place{Pane: c.here, Unknown: c.lost, Recent: recent})
	if errors.Is(err, script.ErrEmptyTarget) {
		err = usageErr(err)
	}
	return w, windows, err
}

func (c *serverConn) sessions() ([]domain.SessionInfo, error) {
	r := Request(c.client, domain.ListSessions{})
	return r.Sessions, r.Err
}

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

// script aims cmd at the window target names, else this window, else
// outside floe the focused window of the most recently used session.
func (c *serverConn) script(target string, cmd domain.Command) domain.Result {
	pane, err := c.own()
	if target == "" && err != nil {
		return domain.Result{Err: err}
	}
	if target != "" {
		w, _, err := c.resolve(target)
		if err != nil {
			return domain.Result{Err: err}
		}
		pane = w.Pane
	}
	return Request(c.client, domain.Scripted{Pane: pane, Command: cmd})
}

func (a *App) withServer(f func(*serverConn) error) error {
	conn, err := a.connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	return f(conn)
}
