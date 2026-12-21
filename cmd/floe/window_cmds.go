package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/script"
)

// targetHelp documents -t for commands that act on a window.
const targetHelp = `  -t TARGET    the window to act on; else this window, inside floe, or
               the focused window of the most recently used session`

// openHelp documents the flags of the commands that open a window.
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

func windowCommands() []command {
	return []command{
		{
			name: "new-window", group: groupWindows, script: true,
			args:    "[-t SESSION] [-c DIR] [--name NAME] [--no-focus] [--json] [COMMAND [ARGS...]]",
			summary: "open a window on top of the others and print its TARGET",
			help: `  -t SESSION   open it in SESSION, or in the session of the window
               TARGET; else in this session, inside floe, or the most
               recently used one
` + openHelp,
			run: func(args []string) error { return openWindow("new-window", args, false, 0) },
		},
		{
			name: "split-right", group: groupWindows, script: true,
			args:    "[-t TARGET] [-c DIR] [--name NAME] [--no-focus] [--json] [COMMAND [ARGS...]]",
			summary: "split a window, open one on its right and print its TARGET",
			help:    targetHelp + "\n" + openHelp + "\n\n" + script.TargetHelp,
			run:     func(args []string) error { return openWindow("split-right", args, true, domain.Right) },
		},
		{
			name: "split-down", group: groupWindows, script: true,
			args:    "[-t TARGET] [-c DIR] [--name NAME] [--no-focus] [--json] [COMMAND [ARGS...]]",
			summary: "split a window, open one below it and print its TARGET",
			help:    targetHelp + "\n" + openHelp + "\n\n" + script.TargetHelp,
			run:     func(args []string) error { return openWindow("split-down", args, true, domain.Down) },
		},
		{
			name: "rename-window", group: groupWindows, script: true,
			args:    "[-t TARGET] NAME",
			summary: "name a window; the name shows in its title, tab and sidebar",
			help:    targetHelp + "\n\nThe name stays until the window is renamed.\n\n" + script.TargetHelp,
			run:     renameWindow,
		},
		{
			name: "kill-window", group: groupWindows, script: true,
			args:    "[-t TARGET]",
			summary: "close a window and end its program; close does the same",
			help:    targetHelp + "\n\n" + script.TargetHelp,
			run:     func(args []string) error { return onWindow("kill-window", args, domain.CloseWindow{}) },
		},
		{
			name: "close", group: groupWindows, script: true, hidden: true,
			args:    "[-t TARGET]",
			summary: "close a window and end its program, as kill-window does",
			help:    targetHelp + "\n\n" + script.TargetHelp,
			run:     func(args []string) error { return onWindow("close", args, domain.CloseWindow{}) },
		},
		{
			name: "focus-window", group: groupWindows, script: true,
			args:    "[-t TARGET]",
			summary: "focus a window, bringing it to the front",
			help: targetHelp + `

A minimized window comes back. Every terminal showing the window's
session sees it focused; none is switched to another session.

` + script.TargetHelp,
			run: func(args []string) error { return onWindow("focus-window", args, domain.FocusWindow{}) },
		},
	}
}

// windowJSON is how --json describes a window.
type windowJSON struct {
	Target  string `json:"target"`
	Session string `json:"session"`
	Window  int    `json:"window"`
	Pane    int    `json:"pane"`
	Name    string `json:"name"`
}

// printWindow prints the window a command opened: its target, or a JSON
// object.
func printWindow(w domain.WindowInfo, asJSON bool) error {
	if !asJSON {
		_, err := fmt.Println(w.Target())
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(windowJSON{
		Target: w.Target(), Session: w.SessionName, Window: int(w.Window), Pane: int(w.Pane), Name: w.Label,
	})
}

// openFlags are the flags of a command that opens a window.
type openFlags struct {
	target, dir, name *string
	noFocus, asJSON   *bool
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

// openWindow opens a window, splitting one or floating, and prints it.
func openWindow(name string, args []string, split bool, side domain.Direction) error {
	flags := newFlags(name)
	f := addOpenFlags(flags)
	command, err := parseFlags(flags, args)
	if err != nil {
		return err
	}
	create := domain.CreateWindow{Split: split, Side: side, Name: *f.name, Background: *f.noFocus}
	if create.Dir, err = absDir(*f.dir); err != nil {
		return err
	}
	if len(command) > 0 {
		if create.Program, err = programFor(command); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return withServer(func(c *serverConn) error {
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

// inSession sends a script's command to the session named target, or to
// the session of the window target names; with no target, to the session
// the command runs in, or the most recently used.
func (c *serverConn) inSession(target string, cmd domain.Command) domain.Result {
	if target == "" {
		return request(c.client, domain.Scripted{Pane: c.here, Command: cmd})
	}
	if s, err := c.session(target); err == nil {
		return request(c.client, domain.Scripted{Session: s.ID, Command: cmd})
	}
	w, _, err := c.resolve(target)
	if err != nil {
		return domain.Result{Err: fmt.Errorf("no session or window %q", target)}
	}
	return request(c.client, domain.Scripted{Session: w.Session, Command: cmd})
}

// absDir is dir made absolute, or the current directory when it is
// empty: the server runs elsewhere, so paths must not depend on where
// this command runs.
func absDir(dir string) (string, error) {
	if dir == "" {
		return os.Getwd()
	}
	return filepath.Abs(dir)
}

// programFor finds a command's program on the PATH, to run with this
// environment, since the server's are not the caller's.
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

// renameWindow names a window.
func renameWindow(args []string) error {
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
	return withServer(func(c *serverConn) error {
		return c.script(*target, domain.RenameWindow{Name: name}).Err
	})
}

// onWindow runs a command that takes nothing but the window -t names.
func onWindow(name string, args []string, cmd domain.Command) error {
	flags := newFlags(name)
	target := flags.String("t", "", "the window to act on")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments but -t TARGET"); err != nil {
		return err
	}
	return withServer(func(c *serverConn) error {
		return c.script(*target, cmd).Err
	})
}

// arrangeCommand makes a command of a key binding that a script can use,
// such as tidy or resize-right, acting on the window -t names.
func arrangeCommand(m script.Message) command {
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
			return withServer(func(c *serverConn) error {
				return c.script(*target, cmd).Err
			})
		},
	}
}
