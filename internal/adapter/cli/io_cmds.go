package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/script"
)

// checkGap spaces out looks at a window's text, so one printing fast is
// read a few times a second rather than after every write.
const checkGap = 50 * time.Millisecond

// A shell is ready for floe run once its screen has something on it and
// has stayed the same for readyQuiet, as a person waits for the prompt.
// A busy program still gets refused at once. After readyWait run types
// anyway, for a prompt that draws nothing.
const (
	readyQuiet = 150 * time.Millisecond
	readyWait  = 5 * time.Second
)

const ioTargetHelp = `  -t TARGET    the window; else this window, inside floe. Outside floe it
               must be given`

func (a *App) ioCommands() []command {
	return []command{
		{
			name: "send-keys", group: groupIO, script: true,
			args:    "[-t TARGET] [-l] KEYS...",
			summary: "type keys and text into a window, as if at its keyboard",
			help: ioTargetHelp + `
  -l           type every argument as text, even those that name keys

` + script.KeysHelp + `

Every argument is checked before anything is typed. Flags go before the
keys; "--" ends them, to type text that starts with a dash.

` + script.TargetHelp,
			run: a.sendKeys,
		},
		{
			name: "run", group: groupIO, script: true,
			args:    "[-t TARGET] COMMAND...",
			summary: "type a command into a window's shell and press enter",
			help: ioTargetHelp + `

The words of COMMAND are joined with spaces and typed into the window's
shell as one line. It is refused, typing nothing, unless the shell is at
its prompt with no program running in front of it, so a command never
lands in a program that happens to be running; floe send-keys types into
one anyway. If the shell is not done with the line typed before, as when it
is still starting, run waits up to 5s for that and is then refused too. It
does not wait for the command: follow it with floe
wait-output, for instance for a line it echoes when done:
  floe run -t work:3 'make test; echo "tests done: $?"'
  floe wait-output -t work:3 --regex 'tests done: [0-9]+' --timeout 10m
Flags go before COMMAND; "--" ends them.

` + script.TargetHelp,
			run: a.runInShell,
		},
		{
			name: "read", group: groupIO, script: true,
			args:    "[-t TARGET] [--lines N] [--scrollback]",
			summary: "print the text on a window's screen",
			help: ioTargetHelp + `
  --lines N    print only the last N lines
  --scrollback include the window's history above the screen

` + script.TargetHelp,
			run: func(args []string) error { return a.readWindow("read", args, false) },
		},
		{
			name: "wait-output", group: groupIO, script: true,
			args:    "[-t TARGET] (--match TEXT | --regex RE) [--timeout D] [--scrollback]",
			summary: "wait until a window shows some text, and print the line",
			help: ioTargetHelp + `
  --match TEXT  wait for a line holding TEXT
  --regex RE    wait for a line matching the regular expression RE, in
                Go's syntax
  --timeout D   give up after D, such as 90s or 5m, exiting 124; 0, the
                default, waits for as long as it takes
  --scrollback  look in the window's history as well as on its screen

It looks at the screen as it is first, so text already there counts,
the command line that started a program included: match something only
the program prints. A long line that wraps is as many lines as it takes
on screen. It prints the last line that matches, and exits 3 if the
window closes first.

Lines are read without the spaces at their end. --match allows for that,
so --match 'Password: ' finds that prompt, but --regex does not: leave
such spaces out of RE, as in --regex 'Password:$'.

` + script.TargetHelp,
			run: a.waitOutput,
		},
	}
}

func (a *App) sendKeys(args []string) error {
	flags := newFlags("send-keys")
	target := flags.String("t", "", "the window to type into")
	literal := flags.Bool("l", false, "type every argument as text")
	rest, err := parseFlags(flags, args)
	if err != nil {
		return err
	}
	keys, err := script.ParseKeys(rest, *literal)
	if err != nil {
		return usageErr(fmt.Errorf("send-keys: %w", err))
	}
	return a.withServer(func(c *serverConn) error {
		w, err := c.target(*target)
		if err != nil {
			return err
		}
		from, err := c.own()
		if err != nil {
			return err
		}
		return Request(c.client, domain.Scripted{Pane: w.Pane, Command: domain.SendKeys{Keys: keys, From: from}}).Err
	})
}

func (a *App) runInShell(args []string) error {
	flags := newFlags("run")
	target := flags.String("t", "", "the window to run in")
	rest, err := parseFlags(flags, args)
	if err != nil {
		return err
	}
	line := strings.TrimRight(strings.Join(rest, " "), "\r\n")
	if strings.TrimSpace(line) == "" {
		return usageErr(fmt.Errorf("run takes the COMMAND to run (%s)", helpHint(flags)))
	}
	return a.withServer(func(c *serverConn) error {
		w, err := c.target(*target)
		if err != nil {
			return err
		}
		// Typed too soon, into a shell still starting, the line shows
		// before the prompt, or is lost to a prompt that throws away
		// what was typed early.
		if err := c.waitReady(w); err != nil {
			return err
		}
		cmd := domain.Scripted{Pane: w.Pane, Command: domain.RunCommand{Line: line}}
		err = Request(c.client, cmd).Err
		for deadline := time.Now().Add(readyWait); errors.Is(err, domain.ErrLineBefore) && time.Now().Before(deadline); {
			time.Sleep(checkGap)
			err = Request(c.client, cmd).Err
		}
		if err != nil {
			return fmt.Errorf("%s: %w", w.Target(), err)
		}
		return nil
	})
}

func (c *serverConn) waitReady(win domain.WindowInfo) error {
	giveUp := time.After(readyWait)
	for {
		text, ok := screenText(c.client, win.Pane, false)
		if !ok {
			return c.unread(win)
		}
		// Only a screen with something on it can be ready, so an empty
		// one waits for a change however long it stays quiet.
		var quiet <-chan time.Time
		if slices.ContainsFunc(text, func(l string) bool { return strings.TrimSpace(l) != "" }) {
			quiet = time.After(readyQuiet)
		}
		for changed := false; !changed; {
			select {
			case <-c.client.Changed():
				changed = true
			case ev, ok := <-c.events():
				// Other sessions' news is no change to this window.
				if _, detached := ev.(domain.Detached); !ok || detached {
					return errLostServer
				}
			case <-quiet:
				return nil
			case <-giveUp:
				return nil
			}
		}
	}
}

// unread is why there is nothing to read of a window.
func (c *serverConn) unread(win domain.WindowInfo) error {
	if g, ok := c.client.(GateServer); ok {
		if err := g.Unread(win.Pane); err != nil {
			return fmt.Errorf("%s: %w", win.Target(), err)
		}
	}
	return &exitError{code: exitGone, err: fmt.Errorf("%s: the window closed", win.Target())}
}

// target is the window -t names, else this one. Outside floe it must be
// named, since whichever window has focus would be a guess.
func (c *serverConn) target(target string) (domain.WindowInfo, error) {
	w, _, err := c.resolve(cmp.Or(target, "."))
	return w, err
}

// readWindow with positional also takes the window without -t, as floe
// agent read does.
func (a *App) readWindow(name string, args []string, positional bool) error {
	flags := newFlags(name)
	target := flags.String("t", "", "the window to read")
	lines := flags.Int("lines", 0, "print only the last N lines")
	scrollback := flags.Bool("scrollback", false, "include the window's history")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	most := 0
	if positional {
		most = 1
	}
	if err := wantArgs(flags, rest, 0, most, "no arguments but its flags"); err != nil {
		return err
	}
	if len(rest) == 1 {
		if rest[0] == "" {
			return usageErr(fmt.Errorf("%s: %w", name, script.ErrEmptyTarget))
		}
		*target = rest[0]
	}
	if *lines < 0 {
		return usageErr(fmt.Errorf("%s: --lines must not be negative", name))
	}
	return a.withServer(func(c *serverConn) error {
		win, windows, err := c.resolve(cmp.Or(*target, "."))
		if err != nil {
			return err
		}
		a.warnOfSandbox(c, win, windows)
		text, ok := screenText(c.client, win.Pane, *scrollback)
		if !ok {
			return c.unread(win)
		}
		if *lines > 0 && len(text) > *lines {
			text = text[len(text)-*lines:]
		}
		for _, l := range text {
			fmt.Println(l)
		}
		return nil
	})
}

func (a *App) waitOutput(args []string) error {
	flags := newFlags("wait-output")
	target := flags.String("t", "", "the window to watch")
	match := flags.String("match", "", "text to wait for")
	pattern := flags.String("regex", "", "a regular expression to wait for")
	timeout := flags.Duration("timeout", 0, "how long to wait at most")
	scrollback := flags.Bool("scrollback", false, "look in the history too")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments but its flags"); err != nil {
		return err
	}
	matches, want, err := lineMatcher(*match, *pattern)
	if err != nil {
		return usageErr(fmt.Errorf("wait-output: %w (%s)", err, helpHint(flags)))
	}
	return a.withServer(func(c *serverConn) error {
		win, windows, err := c.resolve(cmp.Or(*target, "."))
		if err != nil {
			return err
		}
		line, err := c.waitFor(win, matches, want, *scrollback, *timeout)
		if err != nil {
			return err
		}
		a.warnOfSandbox(c, win, windows)
		_, err = fmt.Println(line)
		return err
	})
}

func lineMatcher(match, pattern string) (func(string) bool, string, error) {
	switch {
	case (match == "") == (pattern == ""):
		return nil, "", errors.New("give either --match TEXT or --regex RE")
	case match != "":
		// Lines come without the blanks at their end, which a prompt often has.
		blanks := match[len(strings.TrimRight(match, " ")):]
		return func(l string) bool { return strings.Contains(l+blanks, match) }, fmt.Sprintf("%q", match), nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, "", fmt.Errorf("--regex: %w", err)
	}
	return re.MatchString, fmt.Sprintf("a line matching %q", pattern), nil
}

// waitFor returns the last line that matches. The server signals when the
// screen it read changes, so it reads the text again only then.
func (c *serverConn) waitFor(win domain.WindowInfo, matches func(string) bool, want string, scrollback bool, timeout time.Duration) (string, error) {
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(interrupted)
	deadline := after(timeout)
	timedOut := func() error {
		return &exitError{code: exitTimeout, err: fmt.Errorf("timed out waiting for %s to show %s", win.Target(), want)}
	}
	for {
		text, ok := screenText(c.client, win.Pane, scrollback)
		if !ok {
			return "", c.unread(win)
		}
		for i := len(text) - 1; i >= 0; i-- {
			if matches(text[i]) {
				return text[i], nil
			}
		}
		select {
		case <-c.client.Changed():
		case ev, ok := <-c.events():
			// A window closing changes the session list, which those who
			// watch hear of: look again to see whether it was this one.
			if _, detached := ev.(domain.Detached); !ok || detached {
				return "", errLostServer
			}
		case <-deadline:
			return "", timedOut()
		case <-interrupted:
			return "", errInterrupted
		}
		select {
		case <-time.After(checkGap):
		case <-deadline:
			return "", timedOut()
		case <-interrupted:
			return "", errInterrupted
		}
	}
}
