package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/script"
)

func harnessNames() []string {
	var names []string
	for _, h := range hooks.Harnesses() {
		names = append(names, h.Name)
	}
	return names
}

// hookTarget reads the arguments of install and uninstall: the agent, and the
// file with its hooks.
func hookTarget(name string, args []string) (hooks.Harness, string, error) {
	flags := newFlags("agent " + name)
	settings := flags.String("settings", "", "the file or directory to change")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return hooks.Harness{}, "", err
	}
	if err := wantArgs(flags, rest, 1, 1, "the agent, one of "+strings.Join(harnessNames(), ", ")); err != nil {
		return hooks.Harness{}, "", err
	}
	h, ok := hooks.HarnessNamed(rest[0])
	if !ok {
		return hooks.Harness{}, "", usageErr(fmt.Errorf(`agent %s: floe has nothing to %[1]s for %[2]q, only for %[3]s. Other agents can run "floe agent report STATE --kind NAME" from their own hooks`, name, rest[0], strings.Join(harnessNames(), ", ")))
	}
	path := *settings
	if path == "" {
		path, err = h.SettingsPath(os.Getenv)
	}
	return h, path, err
}

func installAgent(args []string) error {
	h, path, err := hookTarget("install", args)
	if err != nil {
		return err
	}
	ch, err := h.Install(path)
	if err != nil {
		return err
	}
	if printInstalled(h, ch) {
		fmt.Print(h.Installed)
	}
	fmt.Print(ch.Note)
	if h.Skill == nil {
		return nil
	}
	return installSkill(h.Skill, h.Skill.Path(path))
}

func uninstallAgent(args []string) error {
	h, path, err := hookTarget("uninstall", args)
	if err != nil {
		return err
	}
	if err := uninstallHooks(h, path); err != nil || h.Skill == nil {
		return err
	}
	return uninstallSkill(h.Skill, h.Skill.Path(path))
}

// printInstalled reports whether what floe adds was not there yet.
func printInstalled(h hooks.Harness, ch hooks.Change) bool {
	if !ch.Changed {
		fmt.Printf("floe's %s already in %s\n", isOrAre(h), ch.Path)
		return false
	}
	fmt.Printf("Added floe's %s to %s", h.Adds(), ch.Path)
	if ch.Backup != "" {
		fmt.Printf(", keeping the old file in %s", ch.Backup)
	}
	fmt.Println(".")
	return true
}

func isOrAre(h hooks.Harness) string {
	if h.Adds() == hooks.AddsHooks {
		return h.Adds() + " are"
	}
	return h.Adds() + " is"
}

func installSkill(skill *hooks.Skill, path string) error {
	sk, err := skill.Install(path)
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
		fmt.Printf("Added floe's skill in %s.\n%s", path, skill.Installed)
	}
	return nil
}

func uninstallHooks(h hooks.Harness, path string) error {
	ch, err := h.Uninstall(path)
	if err != nil {
		return err
	}
	if !ch.Changed {
		fmt.Printf("floe has no %s in %s\n", h.Adds(), ch.Path)
		return nil
	}
	fmt.Printf("Removed floe's %s from %s", h.Adds(), ch.Path)
	if ch.Backup != "" {
		fmt.Printf(", keeping the old file in %s", ch.Backup)
	}
	fmt.Println(".")
	return nil
}

func uninstallSkill(skill *hooks.Skill, path string) error {
	sk, err := skill.Uninstall(path)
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
	settings := flags.String("settings", "", "the settings file of the default agent")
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
		statusLine("server", "not running")
	case err != nil:
		statusLine("server", err.Error())
	default:
		defer conn.Close()
		windows, recent, err := conn.windows()
		if err != nil {
			return err
		}
		statusLine("server", "running, "+count(len(activeOnly(windows)), "agent", "agents"))
		if here != 0 {
			if w, err := script.ResolveTarget(".", windows, script.Place{Pane: here, Recent: recent}); err == nil {
				what := "no agent"
				if w.Agent.Active() {
					what = w.Agent.Kind + " " + w.Agent.Status()
				}
				statusLine("this window", w.Target()+", "+what)
			}
		}
	}
	if here == 0 {
		statusLine("this window", "none, not run inside floe")
	}

	var missing []string
	for _, h := range hooks.Harnesses() {
		path := *settings
		if path == "" || h.Name != hooks.DefaultHarness {
			if path, err = h.SettingsPath(os.Getenv); err != nil {
				statusLine(h.Name+" "+h.Adds(), err.Error())
				continue
			}
		}
		st, err := h.Status(path)
		if err == nil && st.None() {
			missing = append(missing, h.Name)
		} else {
			printHookStatus(h, path, st, err)
		}
		if h.Skill != nil {
			printSkillStatus(h.Name, h.Skill, h.Skill.Path(path))
		}
	}
	if len(missing) > 0 {
		fmt.Printf("\nfloe goes by the screen of these, until \"floe agent install NAME\":\n        %s\n", wrapped(missing))
	}
	return nil
}

// statusLine keeps what is said of each thing in one column.
func statusLine(what, how string) { fmt.Printf("%-*s %s\n", statusWidth, what+":", how) }

// statusWidth fits the longest name that floe has something for.
var statusWidth = func() int {
	width := 0
	for _, h := range hooks.Harnesses() {
		width = max(width, len(h.Name+" "+h.Adds()+":"))
	}
	return width
}()

func printHookStatus(h hooks.Harness, path string, st hooks.Status, err error) {
	how := fmt.Sprintf("out of date in %s; floe agent install %s updates it", path, h.Name)
	switch {
	case err != nil:
		how = err.Error()
	case st.Current():
		how = "installed in " + path
	}
	statusLine(h.Name+" "+h.Adds(), how)
}

// printSkillStatus says nothing of a skill that is not there: it comes with the
// hooks.
func printSkillStatus(agent string, skill *hooks.Skill, path string) {
	st, err := skill.State(path)
	var how string
	switch {
	case err != nil:
		how = err.Error()
	case st == hooks.SkillCurrent:
		how = "installed in " + path
	case st == hooks.SkillStale:
		how = fmt.Sprintf("out of date in %s; floe agent install %s updates it", path, agent)
	case st == hooks.SkillForeign:
		how = path + " is not floe's"
	default:
		return
	}
	statusLine(agent+" skill", how)
}

// reportHint is for when an agent, perhaps of no known kind, leaves floe
// waiting for its state.
func reportHint(kind string) string {
	how := "floe agent help says how, under report"
	if _, ok := hooks.HarnessNamed(kind); ok {
		how = "floe agent install " + kind
	}
	return "does it report its state? (" + how + ")"
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
