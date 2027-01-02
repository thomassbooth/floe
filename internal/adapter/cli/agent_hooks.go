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
	skill, err := h.Skill(path, os.Getenv)
	if err == nil {
		err = installSkill(skill)
	}
	updateOtherSkills(skill)
	if err != nil {
		return fmt.Errorf("floe's %s in place, but its skill is not: %w", isOrAre(h), err)
	}
	return nil
}

// updateOtherSkills keeps floe's skills for other agents the same as the one
// just installed, since some agents find more than one of them.
func updateOtherSkills(installed hooks.Skill) {
	for _, skill := range hooks.Skills(os.Getenv) {
		if skill == installed {
			continue
		}
		if st, err := skill.State(); err != nil || st != hooks.SkillStale {
			continue
		}
		if _, err := skill.Install(); err != nil {
			fmt.Fprintf(os.Stderr, "floe: an older skill of floe's stays in %s: %v\n", skill.Path, err)
			continue
		}
		fmt.Printf("Updated floe's skill in %s.\n", skill.Path)
	}
}

func uninstallAgent(args []string) error {
	h, path, err := hookTarget("uninstall", args)
	if err != nil {
		return err
	}
	if err := uninstallHooks(h, path); err != nil {
		return err
	}
	skill, err := h.Skill(path, os.Getenv)
	if err != nil {
		return err
	}
	return uninstallSkill(skill)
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

func installSkill(skill hooks.Skill) error {
	path := skill.Path
	sk, err := skill.Install()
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
		fmt.Printf("Added floe's skill in %s.\n%s", path, hooks.SkillInstalled)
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

func uninstallSkill(skill hooks.Skill) error {
	path := skill.Path
	sk, err := skill.Uninstall(os.Getenv)
	switch {
	case err != nil:
		return err
	case len(sk.KeptFor) > 0:
		if sk.Was == hooks.SkillCurrent || sk.Was == hooks.SkillStale {
			fmt.Printf("Kept floe's skill in %s, for %s.\n", path, strings.Join(sk.KeptFor, ", "))
		}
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

	here, err := a.window()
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
		if here = conn.here; conn.lost != nil {
			statusLine("this window", conn.lost.Error())
		} else if here != 0 {
			if w, err := script.ResolveTarget(".", windows, script.Place{Pane: here, Recent: recent}); err == nil {
				what := "no agent"
				if w.Agent.Active() {
					what = w.Agent.Kind + " " + w.Agent.Status()
				}
				statusLine("this window", w.Target()+", "+what)
			}
		}
	}
	if here == gatedWindow {
		here = 0
		statusLine("this window", "in a sandbox that cannot reach floe")
	} else if here == 0 && (conn == nil || conn.lost == nil) {
		statusLine("this window", "none, not run inside floe")
	}

	var missing []string
	var skills []hooks.Skill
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
		if skill, err := h.Skill(path, os.Getenv); err == nil && !slices.ContainsFunc(skills, skill.Same) {
			skills = append(skills, skill)
		}
	}
	for _, skill := range skills {
		printSkillStatus(skill)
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

// printSkillStatus says nothing of a skill that is not there, unless an agent
// has floe's hooks: the skill comes with them.
func printSkillStatus(skill hooks.Skill) {
	users := skill.Users(os.Getenv)
	install := "floe agent install"
	if len(users) > 0 {
		install += " " + users[0]
	}
	st, err := skill.State()
	var how string
	switch {
	case err != nil:
		how = err.Error()
	case st == hooks.SkillCurrent:
		how = "installed in " + skill.Path
	case st == hooks.SkillStale:
		how = fmt.Sprintf("out of date in %s; %s updates it", skill.Path, install)
	case st == hooks.SkillForeign:
		how = skill.Path + " is not floe's"
	case len(users) == 0:
		return
	default:
		how = fmt.Sprintf("not installed; %s adds it", install)
	}
	if len(users) > 0 {
		how += " (" + strings.Join(users, ", ") + ")"
	}
	statusLine("skill", how)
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
