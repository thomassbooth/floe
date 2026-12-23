package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/script"
)

// hookAgent is an agent that floe can install its hooks for.
type hookAgent struct {
	name string
	// path is where the agent keeps its hooks, unless --settings says otherwise.
	path               func(getenv func(string) string) (string, error)
	install, uninstall func(path string) error
}

var hookAgents = []hookAgent{
	{name: "claude", path: hooks.ClaudeSettingsPath, install: installClaude, uninstall: uninstallClaude},
	{name: "codex", path: hooks.CodexHooksPath, install: installCodex, uninstall: uninstallHooks},
}

func hookAgentNames() string {
	var names []string
	for _, a := range hookAgents {
		names = append(names, a.name)
	}
	return strings.Join(names, " or ")
}

// hookTarget reads the arguments of install and uninstall: the agent, and the
// file with its hooks.
func hookTarget(name string, args []string) (hookAgent, string, error) {
	flags := newFlags("agent " + name)
	settings := flags.String("settings", "", "the file to change")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return hookAgent{}, "", err
	}
	if err := wantArgs(flags, rest, 1, 1, "the agent to "+name+" hooks for: "+hookAgentNames()); err != nil {
		return hookAgent{}, "", err
	}
	i := slices.IndexFunc(hookAgents, func(a hookAgent) bool { return a.name == rest[0] })
	if i < 0 {
		return hookAgent{}, "", usageErr(fmt.Errorf(`agent %s: floe has hooks for %s, not %q. Other agents can run "floe agent report STATE --kind NAME" from their own hooks`, name, hookAgentNames(), rest[0]))
	}
	path := *settings
	if path == "" {
		path, err = hookAgents[i].path(os.Getenv)
	}
	return hookAgents[i], path, err
}

func installAgent(args []string) error {
	agent, path, err := hookTarget("install", args)
	if err != nil {
		return err
	}
	return agent.install(path)
}

func uninstallAgent(args []string) error {
	agent, path, err := hookTarget("uninstall", args)
	if err != nil {
		return err
	}
	return agent.uninstall(path)
}

// printInstalled reports whether the hooks were not there yet.
func printInstalled(ch hooks.Change) bool {
	if !ch.Changed {
		fmt.Printf("floe's hooks are already in %s\n", ch.Path)
		return false
	}
	fmt.Printf("Added floe's hooks to %s", ch.Path)
	if ch.Backup != "" {
		fmt.Printf(", keeping the old file in %s", ch.Backup)
	}
	fmt.Println(".")
	return true
}

// installClaude also installs floe's skill beside the hooks.
func installClaude(path string) error {
	version := hooks.InstalledClaudeVersion()
	ch, err := hooks.InstallClaude(path, version)
	if err != nil {
		return err
	}
	if printInstalled(ch) {
		fmt.Print(`Claude Code in a floe window now tells floe whether it is idle, working or
waiting for you, sessions already running included; outside floe the hooks
do nothing.
`)
	}
	if len(ch.LeftOut) > 0 {
		fmt.Println(leftOutHooks(ch.LeftOut, version))
	}
	return installSkill(hooks.ClaudeSkillPath(path))
}

func installCodex(path string) error {
	ch, err := hooks.InstallCodex(path)
	if err != nil {
		return err
	}
	if printInstalled(ch) {
		fmt.Print(`
Codex runs them only once you trust them. The next time you start it, it says
"Hooks need review": pick "Trust all and continue", or "Review hooks" to see
them first. If you skip that, type /hooks in Codex to do it later. It asks
again only if the hooks change, which updating floe does not do by itself.
Outside floe the hooks do nothing.
`)
	}
	fmt.Print(`
Codex shares one background server between its windows, and hooks run by that
cannot say which window they are about, so floe passes over them and goes by
the screen. For the hooks to count, turn the server off:

  codex features disable daemon_auto_start
  codex app-server daemon stop    # interrupts what still runs in it

or start Codex with "codex --no-daemon".
`)
	return nil
}

func leftOutHooks(events []string, version hooks.Version) string {
	what := strings.Join(events, ", ")
	if !version.Known() {
		return fmt.Sprintf("Left out newer hooks (%s), as floe could not tell the version of Claude Code: run floe agent install claude again once claude --version works, or after upgrading Claude Code, to add them.", what)
	}
	return fmt.Sprintf("Left out newer hooks (%s), which Claude Code %s does not know: run floe agent install claude again after upgrading Claude Code to add them.", what, version)
}

func installSkill(path string) error {
	sk, err := hooks.InstallClaudeSkill(path)
	if err != nil {
		return err
	}
	switch sk.Was {
	case hooks.SkillCurrent:
		fmt.Printf("floe's skill is already in %s\n", path)
	case hooks.SkillStale:
		fmt.Printf("Updated floe's skill in %s.\n", path)
	case hooks.SkillForeign:
		fmt.Fprintf(os.Stderr, "floe: left %s alone: it is not floe's skill\n", path)
	default:
		fmt.Printf(`Added floe's skill in %s.
Claude Code in a floe window now knows how to open windows without taking
your focus, run commands in them and wait for their output, start and
coordinate other agents, and name its window after what it is doing.
`, path)
	}
	return nil
}

func uninstallHooks(path string) error {
	ch, err := hooks.Uninstall(path)
	if err != nil {
		return err
	}
	if !ch.Changed {
		fmt.Printf("floe has no hooks in %s\n", ch.Path)
		return nil
	}
	fmt.Printf("Removed %d hooks of floe's from %s", ch.Removed, ch.Path)
	if ch.Backup != "" {
		fmt.Printf(", keeping the old file in %s", ch.Backup)
	}
	fmt.Println(".")
	return nil
}

func uninstallClaude(path string) error {
	if err := uninstallHooks(path); err != nil {
		return err
	}
	return uninstallSkill(hooks.ClaudeSkillPath(path))
}

func uninstallSkill(path string) error {
	sk, err := hooks.UninstallClaudeSkill(path)
	switch {
	case err != nil:
		return err
	case sk.Changed:
		fmt.Printf("Removed floe's skill from %s.\n", path)
	case sk.Was == hooks.SkillForeign:
		fmt.Fprintf(os.Stderr, "floe: left %s alone: it is not floe's skill\n", path)
	}
	return nil
}

func (a *App) agentStatus(args []string) error {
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
	conn, err := a.connectServer()
	switch {
	case errors.Is(err, a.opts.NotRunning):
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
	st, err := hooks.ReadClaudeStatus(path, hooks.InstalledClaudeVersion())
	printHookStatus("claude", path, st, err)
	skill := hooks.ClaudeSkillPath(path)
	sk, err := hooks.ReadSkillState(skill)
	switch {
	case err != nil:
		fmt.Printf("claude skill: %v\n", err)
	case sk == hooks.SkillCurrent:
		fmt.Printf("claude skill: installed in %s\n", skill)
	case sk == hooks.SkillStale:
		fmt.Printf("claude skill: out of date in %s; floe agent install claude updates it\n", skill)
	case sk == hooks.SkillForeign:
		fmt.Printf("claude skill: %s is not floe's\n", skill)
	default:
		fmt.Printf("claude skill: not installed; floe agent install claude adds it in %s\n", skill)
	}

	if path, err = hooks.CodexHooksPath(os.Getenv); err != nil {
		return err
	}
	st, err = hooks.ReadCodexStatus(path)
	printHookStatus("codex", path, st, err)
	return nil
}

func printHookStatus(agent, path string, st hooks.Status, err error) {
	fmt.Printf("%-13s ", agent+" hooks:")
	switch {
	case err != nil:
		fmt.Println(err)
	case st.Current():
		fmt.Printf("installed in %s\n", path)
	case st.None():
		fmt.Printf("not installed; floe agent install %s adds them to %s\n", agent, path)
	default:
		fmt.Printf("out of date in %s; floe agent install %s updates them\n", path, agent)
	}
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
