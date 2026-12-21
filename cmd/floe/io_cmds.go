package main

import (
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

// checkGap is the least time between two looks at a window's text while
// waiting for output, so a window printing fast is read a few times a
// second rather than after every write.
const checkGap = 50 * time.Millisecond

// A window's shell is taken to be ready for floe run once its screen has
// something on it and has not changed for readyQuiet, as a person waits
// for the prompt. A shell still starting has drawn nothing yet, while a
// program already running shows its output and goes quiet, so run still
// refuses it at once. After readyWait run types anyway, for a prompt that
// draws nothing.
const (
	readyQuiet = 150 * time.Millisecond
	readyWait  = 5 * time.Second
)

// ioTargetHelp documents -t for commands that type into or read a window.
const ioTargetHelp = `  -t TARGET    the window; else this window, inside floe. Outside floe it
               must be given`

func ioCommands() []command {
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
			run: sendKeys,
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
one anyway. It does not wait for the command: follow it with floe
wait-output, for instance for a line it echoes when done:
  floe run -t work:3 'make test; echo "tests done: $?"'
  floe wait-output -t work:3 --regex 'tests done: [0-9]+' --timeout 10m
Flags go before COMMAND; "--" ends them.

` + script.TargetHelp,
			run: runInShell,
		},
		{
			name: "read", group: groupIO, script: true,
			args:    "[-t TARGET] [--lines N] [--scrollback]",
			summary: "print the text on a window's screen",
			help: ioTargetHelp + `
  --lines N    print only the last N lines
  --scrollback include the window's history above the screen

` + script.TargetHelp,
			run: func(args []string) error { return readWindow("read", args, false) },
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

` + script.TargetHelp,
			run: waitOutput,
		},
	}
}

// sendKeys types keys into a window.
func sendKeys(args []string) error {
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
	return withServer(func(c *serverConn) error {
		w, err := c.target(*target)
		if err != nil {
			return err
		}
		return request(c.client, domain.Scripted{Pane: w.Pane, Command: domain.SendKeys{Keys: keys}}).Err
	})
}

// runInShell types a command line into a window's shell.
func runInShell(args []string) error {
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
	return withServer(func(c *serverConn) error {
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
		if err := request(c.client, domain.Scripted{Pane: w.Pane, Command: domain.RunCommand{Line: line}}).Err; err != nil {
			return fmt.Errorf("%s: %w", w.Target(), err)
		}
		return nil
	})
}

// waitReady waits until a window's screen has something on it and has
// stayed the same for readyQuiet, or for readyWait at most.
func (c *serverConn) waitReady(win domain.WindowInfo) error {
	if err := request(c.client, domain.WatchPane{Pane: win.Pane}).Err; err != nil {
		return &exitError{code: exitGone, err: fmt.Errorf("%s: %w", win.Target(), err)}
	}
	giveUp := time.After(readyWait)
	for {
		text, ok := screenText(c.client, win.Pane, false)
		if !ok {
			return &exitError{code: exitGone, err: fmt.Errorf("%s: the window closed", win.Target())}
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
			case ev, ok := <-c.client.Events():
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

// target finds the window -t names, or else the window the command runs
// in. Outside floe it must be named: typing into, or reading, whichever
// window happens to have focus would be a guess.
func (c *serverConn) target(target string) (domain.WindowInfo, error) {
	w, _, err := c.resolve(target)
	return w, err
}

// readWindow prints the text on a window's screen. With positional, the
// window may be named without -t, as floe agent read takes it.
func readWindow(name string, args []string, positional bool) error {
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
		*target = rest[0]
	}
	if *lines < 0 {
		return usageErr(fmt.Errorf("%s: --lines must not be negative", name))
	}
	return withServer(func(c *serverConn) error {
		win, err := c.target(*target)
		if err != nil {
			return err
		}
		text, ok := screenText(c.client, win.Pane, *scrollback)
		if !ok {
			return &exitError{code: exitGone, err: fmt.Errorf("%s: the window closed", win.Target())}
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

// waitOutput waits until a window shows a line that matches.
func waitOutput(args []string) error {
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
	return withServer(func(c *serverConn) error {
		win, err := c.target(*target)
		if err != nil {
			return err
		}
		line, err := c.waitFor(win, matches, want, *scrollback, *timeout)
		if err != nil {
			return err
		}
		_, err = fmt.Println(line)
		return err
	})
}

// lineMatcher makes the test of wait-output's --match or --regex,
// exactly one of which must be given, and says what it waits for.
func lineMatcher(match, pattern string) (func(string) bool, string, error) {
	switch {
	case (match == "") == (pattern == ""):
		return nil, "", errors.New("give either --match TEXT or --regex RE")
	case match != "":
		return func(l string) bool { return strings.Contains(l, match) }, fmt.Sprintf("%q", match), nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, "", fmt.Errorf("--regex: %w", err)
	}
	return re.MatchString, fmt.Sprintf("a line matching %q", pattern), nil
}

// waitFor waits until a window's text has a line that matches, as want
// describes, and returns the last such line. The server signals each
// change to the window's screen, so it reads the text again only then.
func (c *serverConn) waitFor(win domain.WindowInfo, matches func(string) bool, want string, scrollback bool, timeout time.Duration) (string, error) {
	if err := request(c.client, domain.WatchPane{Pane: win.Pane}).Err; err != nil {
		return "", &exitError{code: exitGone, err: fmt.Errorf("%s: %w", win.Target(), err)}
	}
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
			return "", &exitError{code: exitGone, err: fmt.Errorf("%s: the window closed", win.Target())}
		}
		for i := len(text) - 1; i >= 0; i-- {
			if matches(text[i]) {
				return text[i], nil
			}
		}
		select {
		case <-c.client.Changed():
		case ev, ok := <-c.client.Events():
			// A window closing changes the session list, which every
			// client hears of: look again to see whether it was this one.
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
