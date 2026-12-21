package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/script"
)

// hookAgents are the agents floe can install hooks for.
var hookAgents = []string{"claude"}

// settingsFor parses the arguments of install and uninstall, and finds
// the settings file to change.
func settingsFor(name string, args []string) (string, error) {
	flags := newFlags("agent " + name)
	settings := flags.String("settings", "", "the settings file to change")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return "", err
	}
	if err := wantArgs(flags, rest, 1, 1, "the agent to "+name+" hooks for: claude"); err != nil {
		return "", err
	}
	if rest[0] != "claude" {
		return "", usageErr(fmt.Errorf(`agent %s: floe has hooks for %s, not %q. Other agents can run "floe agent report STATE --kind NAME" from their own hooks`, name, strings.Join(hookAgents, ", "), rest[0]))
	}
	if *settings != "" {
		return *settings, nil
	}
	return hooks.ClaudeSettingsPath(os.Getenv)
}

// installHooks installs floe's hooks into Claude Code's settings.
func installHooks(args []string) error {
	path, err := settingsFor("install", args)
	if err != nil {
		return err
	}
	ch, err := hooks.InstallClaude(path)
	if err != nil {
		return err
	}
	if !ch.Changed {
		fmt.Printf("floe's hooks are already in %s\n", ch.Path)
		return nil
	}
	fmt.Printf("Added floe's hooks to %s", ch.Path)
	if ch.Backup != "" {
		fmt.Printf(", keeping the old settings in %s", ch.Backup)
	}
	fmt.Print(`.
Claude Code in a floe window now tells floe whether it is idle, working or
waiting for you, sessions already running included; outside floe the hooks
do nothing.
`)
	return nil
}

// uninstallHooks removes floe's hooks from Claude Code's settings.
func uninstallHooks(args []string) error {
	path, err := settingsFor("uninstall", args)
	if err != nil {
		return err
	}
	ch, err := hooks.UninstallClaude(path)
	if err != nil {
		return err
	}
	if !ch.Changed {
		fmt.Printf("floe has no hooks in %s\n", ch.Path)
		return nil
	}
	fmt.Printf("Removed %d hooks of floe's from %s", ch.Removed, ch.Path)
	if ch.Backup != "" {
		fmt.Printf(", keeping the old settings in %s", ch.Backup)
	}
	fmt.Println(".")
	return nil
}

// agentStatus says whether this runs inside floe, whether the server is
// up, and whether Claude Code's hooks are installed.
func agentStatus(args []string) error {
	flags := newFlags("agent status")
	settings := flags.String("settings", "", "Claude Code's settings file")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments"); err != nil {
		return err
	}

	here, err := currentPane()
	if err != nil {
		return err
	}
	conn, err := connectServer()
	switch {
	case errors.Is(err, socket.ErrNotRunning):
		fmt.Println("server:       not running")
	case err != nil:
		fmt.Printf("server:       %v\n", err)
	default:
		defer conn.Close()
		windows, recent, err := conn.windows()
		if err != nil {
			return err
		}
		fmt.Printf("server:       running, %s\n", count(len(activeOnly(windows)), "agent", "agents"))
		if here != 0 {
			if w, err := script.ResolveTarget(".", windows, script.Place{Pane: here, Recent: recent}); err == nil {
				what := "no agent"
				if w.Agent.Active() {
					what = w.Agent.Kind + " " + w.Agent.Status()
				}
				fmt.Printf("this window:  %s, %s\n", w.Target(), what)
			}
		}
	}
	if here == 0 {
		fmt.Println("this window:  none, not run inside floe")
	}

	path := *settings
	if path == "" {
		if path, err = hooks.ClaudeSettingsPath(os.Getenv); err != nil {
			return err
		}
	}
	st, err := hooks.ReadClaudeStatus(path)
	switch {
	case err != nil:
		fmt.Printf("claude hooks: %v\n", err)
	case st.Current():
		fmt.Printf("claude hooks: installed in %s\n", path)
	case st.None():
		fmt.Printf("claude hooks: not installed; floe agent install claude adds them to %s\n", path)
	default:
		fmt.Printf("claude hooks: out of date in %s; floe agent install claude updates them\n", path)
	}
	return nil
}

// count says how many of something there are: "1 agent", "2 agents".
func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
