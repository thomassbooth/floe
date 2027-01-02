package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/script"
)

const targetHelp = `  -t TARGET    the window to act on; else this window, inside floe, or
               the focused window of the most recently used session`

const openHelp = `  -c DIR       start in DIR; else in the current directory
  --name NAME  name the window
  --no-focus   leave focus where it is: the window opens behind the
               focused one, and whoever is typing there carries on.
               Scripts and agents should pass it, unless asked to show
               the window
  --json       print the window as a JSON object instead

It runs COMMAND, found on your PATH and run with your environment, or
else a shell. A window running COMMAND closes when it exits, so to keep
what a command prints, open a shell and type the command into it with
floe run.`

func (a *App) windowCommands() []command {
	return []command{
		{
			name: "new-window", group: groupWindows, script: true,
			args:    "[-t SESSION] [--new-page] [-c DIR] [--name NAME] [--no-focus] [--json] [COMMAND [ARGS...]]",
			summary: "open a window on top of the others and print its TARGET",
			help: `  -t SESSION   open it in SESSION, or in the session of the window
               TARGET; else in this session, inside floe, or the most
               recently used one
  --new-page   open it on a page of its own; with --no-focus the page on
               screen stays
` + openHelp,
			run: func(args []string) error { return a.openWindow("new-window", args, false, 0) },
		},
		{
			name: "split-right", group: groupWindows, script: true,
			args:    "[-t TARGET] [-c DIR] [--name NAME] [--no-focus] [--json] [COMMAND [ARGS...]]",
			summary: "split a window, open one on its right and print its TARGET",
			help:    targetHelp + "\n" + openHelp + "\n\n" + script.TargetHelp,
			run:     func(args []string) error { return a.openWindow("split-right", args, true, domain.Right) },
		},
		{
			name: "split-down", group: groupWindows, script: true,
			args:    "[-t TARGET] [-c DIR] [--name NAME] [--no-focus] [--json] [COMMAND [ARGS...]]",
			summary: "split a window, open one below it and print its TARGET",
			help:    targetHelp + "\n" + openHelp + "\n\n" + script.TargetHelp,
			run:     func(args []string) error { return a.openWindow("split-down", args, true, domain.Down) },
		},
		{
			name: "rename-window", group: groupWindows, script: true,
			args:    "[-t TARGET] NAME",
			summary: "name a window; the name shows in its title and the sidebar",
			help:    targetHelp + "\n\nThe name stays until the window is renamed.\n\n" + script.TargetHelp,
			run:     a.renameWindow,
		},
		{
			name: "move-to-page", group: groupWindows, script: true,
			args:    "[-t TARGET] WINDOW",
			summary: "move a window to the page that WINDOW is on",
			help: targetHelp + `

WINDOW is a TARGET too, in the same session. The page on screen stays,
unless that was its last window. to-new-page, to-next-page and
to-prev-page move a window without naming another.

` + script.TargetHelp,
			run: a.moveToPage,
		},
		{
			name: "kill-window", group: groupWindows, script: true,
			args:    "[-t TARGET]",
			summary: "close a window and end its program; close does the same",
			help:    targetHelp + "\n\n" + script.TargetHelp,
			run:     func(args []string) error { return a.onWindow("kill-window", args, domain.CloseWindow{}) },
		},
		{
			name: "close", group: groupWindows, script: true, hidden: true,
			args:    "[-t TARGET]",
			summary: "close a window and end its program, as kill-window does",
			help:    targetHelp + "\n\n" + script.TargetHelp,
			run:     func(args []string) error { return a.onWindow("close", args, domain.CloseWindow{}) },
		},
		{
			name: "focus-window", group: groupWindows, script: true,
			args:    "[-t TARGET] [--switch] [--json]",
			summary: "focus a window, bringing it to the front",
			help: targetHelp + `
  --switch     if no terminal shows the window's session, switch the
               terminal used last to it
  --json       print {"client_pid": PID}, the process of the floe client
               that shows the window, or null if none does

A minimized window comes back. Every terminal showing the window's
session sees it focused. Without --switch no terminal changes session.

` + script.TargetHelp,
			run: a.focusWindow,
		},
	}
}

type windowJSON struct {
	Target  string `json:"target"`
	Session string `json:"session"`
	Window  int    `json:"window"`
	Pane    int    `json:"pane"`
	Page    int    `json:"page"`
	Name    string `json:"name"`
}

func printWindow(w domain.WindowInfo, asJSON bool) error {
	if !asJSON {
		_, err := fmt.Println(w.Target())
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(windowJSON{
		Target: w.Target(), Session: w.SessionName, Window: int(w.Window), Pane: int(w.Pane), Page: int(w.Page), Name: w.Label.ForUser(),
	})
}

type openFlags struct {
	target, dir, name *string
	noFocus, asJSON   *bool
}

// sandboxFlags adds --sandbox and --no-sandbox, and returns what reads them once the flags are
// parsed. Without either it is left to the setting sandbox in floe.conf.
func (a *App) sandboxFlags(flags *flag.FlagSet) func() (domain.SandboxChoice, error) {
	in := flags.Bool("sandbox", false, "start it in a sandbox, with fsb, or not at all")
	out := flags.Bool("no-sandbox", false, "start it in no sandbox, whatever floe.conf says")
	return func() (domain.SandboxChoice, error) {
		switch {
		case *in && *out:
			return 0, usageErr(fmt.Errorf("%s: --sandbox and --no-sandbox cannot both be", flags.Name()))
		case *out && a.opts.Gate:
			return 0, fmt.Errorf("%s: what is opened from inside a sandbox is in that sandbox, so --no-sandbox cannot be", flags.Name())
		case *in:
			return domain.SandboxOn, nil
		case *out:
			return domain.SandboxOff, nil
		}
		return domain.SandboxAsSet, nil
	}
}

func addOpenFlags(flags *flag.FlagSet) openFlags {
	return openFlags{
		target:  flags.String("t", "", "where to open the window"),
		dir:     flags.String("c", "", "the directory to start in"),
		name:    flags.String("name", "", "the window's name"),
		noFocus: flags.Bool("no-focus", false, "leave focus where it is"),
		asJSON:  flags.Bool("json", false, "print JSON"),
	}
}

func (a *App) openWindow(name string, args []string, split bool, side domain.Direction) error {
	flags := newFlags(name)
	f := addOpenFlags(flags)
	newPage := new(bool)
	if !split {
		newPage = flags.Bool("new-page", false, "open the window on a page of its own")
	}
	sandbox := a.sandboxFlags(flags)
	command, err := parseFlags(flags, args)
	if err != nil {
		return err
	}
	create := domain.CreateWindow{Split: split, Side: side, Name: *f.name, Background: *f.noFocus, Page: domain.ToPage{New: *newPage}}
	if create.Sandbox, err = sandbox(); err != nil {
		return err
	}
	if create.Dir, err = absDir(*f.dir); err != nil {
		return err
	}
	if len(command) > 0 {
		if create.Program, err = programFor(command); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return a.withServer(func(c *serverConn) error {
		var r domain.Result
		if split {
			r = c.script(*f.target, create)
		} else {
			r = c.inSession(*f.target, create)
		}
		if r.Err != nil {
			return r.Err
		}
		if len(r.Windows) != 1 {
			return errors.New("the floe server did not say which window it opened")
		}
		return printWindow(r.Windows[0], *f.asJSON)
	})
}

// inSession aims cmd at the session target names, or the session of the
// window it names; with no target, this session or the most recently used.
func (c *serverConn) inSession(target string, cmd domain.Command) domain.Result {
	if target == "" {
		here, err := c.own()
		if err != nil {
			return domain.Result{Err: err}
		}
		return Request(c.client, domain.Scripted{Pane: here, Command: cmd})
	}
	if s, err := c.session(target); err == nil {
		return Request(c.client, domain.Scripted{Session: s.ID, Command: cmd})
	}
	w, _, err := c.resolve(target)
	if err != nil {
		return domain.Result{Err: fmt.Errorf("no session or window %q", target)}
	}
	return Request(c.client, domain.Scripted{Session: w.Session, Command: cmd})
}

// absDir makes dir absolute, since the server runs elsewhere. It refuses one
// that is not there, which the server would swap for its own.
func absDir(dir string) (string, error) {
	if dir == "" {
		return os.Getwd()
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("%s: no such directory", dir)
	case err != nil:
		return "", err
	case !info.IsDir():
		return "", fmt.Errorf("%s: not a directory", dir)
	}
	return dir, nil
}

// programFor resolves the program with this environment, since the
// server's PATH is not the caller's.
func programFor(command []string) (domain.Program, error) {
	path, err := exec.LookPath(command[0])
	if err != nil {
		return domain.Program{}, err
	}
	if path, err = filepath.Abs(path); err != nil {
		return domain.Program{}, err
	}
	return domain.Program{Args: append([]string{path}, command[1:]...), Env: os.Environ()}, nil
}

func (a *App) renameWindow(args []string) error {
	flags := newFlags("rename-window")
	target := flags.String("t", "", "the window to rename")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	name := strings.Join(rest, " ")
	if strings.TrimSpace(name) == "" {
		return usageErr(fmt.Errorf("rename-window takes the NAME to give the window (%s)", helpHint(flags)))
	}
	return a.withServer(func(c *serverConn) error {
		return c.script(*target, domain.RenameWindow{Name: name}).Err
	})
}

func (a *App) moveToPage(args []string) error {
	flags := newFlags("move-to-page")
	target := flags.String("t", "", "the window to move")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "the WINDOW whose page to move to"); err != nil {
		return err
	}
	return a.withServer(func(c *serverConn) error {
		to, windows, err := c.resolve(rest[0])
		if err != nil {
			return err
		}
		pane, err := c.own()
		switch {
		case *target != "":
			var moved domain.WindowInfo
			if moved, _, err = c.resolve(*target); err != nil {
				return err
			}
			pane = moved.Pane
		case err != nil:
			return err
		}
		// Windows are numbered in each session, so that of another would name one of this.
		for _, w := range windows {
			if w.Pane == pane && w.Session != to.Session {
				return fmt.Errorf("%s and %s are in different sessions, and each session has pages of its own", w.Target(), to.Target())
			}
		}
		r := domain.Scripted{Pane: pane, Command: domain.MoveToPage{Page: domain.ToPage{Of: to.Window}}}
		if pane == 0 {
			r.Session = to.Session
		}
		return Request(c.client, r).Err
	})
}

type focusJSON struct {
	ClientPID *int `json:"client_pid"`
}

func (a *App) focusWindow(args []string) error {
	flags := newFlags("focus-window")
	target := flags.String("t", "", "the window to focus")
	show := flags.Bool("switch", false, "switch a terminal to the window's session")
	asJSON := flags.Bool("json", false, "print JSON")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments but -t TARGET, --switch and --json"); err != nil {
		return err
	}
	return a.withServer(func(c *serverConn) error {
		r := c.script(*target, domain.FocusWindow{Switch: *show})
		if r.Err != nil || !*asJSON {
			return r.Err
		}
		var shown focusJSON
		if r.ClientPID != 0 {
			shown.ClientPID = &r.ClientPID
		}
		return json.NewEncoder(os.Stdout).Encode(shown)
	})
}

func (a *App) onWindow(name string, args []string, cmd domain.Command) error {
	flags := newFlags(name)
	target := flags.String("t", "", "the window to act on")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments but -t TARGET"); err != nil {
		return err
	}
	return a.withServer(func(c *serverConn) error {
		return c.script(*target, cmd).Err
	})
}

// arrangeCommand makes a command of a scriptable key binding, such as tidy
// or resize-right, acting on the window -t names.
func (a *App) arrangeCommand(m script.Message) command {
	args := "[-t TARGET]"
	if m.Args != "" {
		args += " " + m.Args
	}
	return command{
		name: m.Name, group: groupArrange, script: true,
		args: args, summary: m.Help,
		help: targetHelp + "\n\n" + script.TargetHelp,
		run: func(argv []string) error {
			flags := newFlags(m.Name)
			target := flags.String("t", "", "the window to act on")
			rest, err := parseArgs(flags, argv)
			if err != nil {
				return err
			}
			cmd, err := script.Parse(append([]string{m.Name}, rest...))
			if err != nil {
				return usageErr(err)
			}
			return a.withServer(func(c *serverConn) error {
				return c.script(*target, cmd).Err
			})
		},
	}
}
