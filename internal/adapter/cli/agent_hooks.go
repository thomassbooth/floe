package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/script"
)

// harnessNames names those whose hooks floe knows, with note after the default.
func harnessNames(sep, note string) string {
	return eachHarness(sep, note, func(name string) string { return name })
}

// harnessProducts is harnessNames for people.
func harnessProducts(note string) string { return eachHarness(" and ", note, harness.Product) }

func eachHarness(sep, note string, say func(name string) string) string {
	var said []string
	for _, h := range hooks.Harnesses() {
		s := say(h.Name)
		if h.Name == hooks.DefaultHarness {
			s += note
		}
		said = append(said, s)
	}
	return strings.Join(said, sep)
}

// hookTarget reads the arguments of install and uninstall: the agent, and the
// file with its hooks.
func hookTarget(name string, args []string) (hooks.Harness, string, error) {
	flags := newFlags("agent " + name)
	settings := flags.String("settings", "", "the file to change")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return hooks.Harness{}, "", err
	}
	if err := wantArgs(flags, rest, 1, 1, "the agent to "+name+" hooks for: "+harnessNames(" or ", "")); err != nil {
		return hooks.Harness{}, "", err
	}
	h, ok := hooks.HarnessNamed(rest[0])
	if !ok {
		return hooks.Harness{}, "", usageErr(fmt.Errorf(`agent %s: floe has hooks for %s, not %q. Other agents can run "floe agent report STATE --kind NAME" from their own hooks`, name, harnessNames(" or ", ""), rest[0]))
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
	if printInstalled(ch) {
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

	for _, h := range hooks.Harnesses() {
		path := *settings
		if path == "" || h.Name != hooks.DefaultHarness {
			if path, err = h.SettingsPath(os.Getenv); err != nil {
				return err
			}
		}
		st, err := h.Status(path)
		printHookStatus(h.Name, path, st, err)
		if h.Skill != nil {
			printSkillStatus(h.Name, h.Skill, h.Skill.Path(path))
		}
	}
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

func printSkillStatus(agent string, skill *hooks.Skill, path string) {
	fmt.Printf("%-13s ", agent+" skill:")
	st, err := skill.State(path)
	switch {
	case err != nil:
		fmt.Println(err)
	case st == hooks.SkillCurrent:
		fmt.Printf("installed in %s\n", path)
	case st == hooks.SkillStale:
		fmt.Printf("out of date in %s; floe agent install %s updates it\n", path, agent)
	case st == hooks.SkillForeign:
		fmt.Printf("%s is not floe's\n", path)
	default:
		fmt.Printf("not installed; floe agent install %s adds it in %s\n", agent, path)
	}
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
