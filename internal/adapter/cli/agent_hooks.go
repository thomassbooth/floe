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

// hookTarget is what install and uninstall change: the file with the hooks of an
// agent, and the home that it is in.
type hookTarget struct {
	hooks.Harness
	home hooks.Home
	path string
}

func readHookTarget(name string, args []string) (hookTarget, error) {
	flags := newFlags("agent " + name)
	settings := flags.String("settings", "", "the file or directory to change")
	sandbox := flags.Bool("sandbox", false, "for agents in the sandbox fsb")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return hookTarget{}, err
	}
	if err := wantArgs(flags, rest, 1, 1, "the agent, one of "+strings.Join(harnessNames(), ", ")); err != nil {
		return hookTarget{}, err
	}
	t := hookTarget{path: *settings}
	if *sandbox {
		if *settings != "" {
			return hookTarget{}, usageErr(fmt.Errorf("agent %s: --sandbox has a place of its own, so it goes without --settings", name))
		}
		if t.home, err = hooks.SandboxHome(); err != nil {
			return hookTarget{}, err
		}
	}
	all := t.home.Harnesses()
	i := slices.IndexFunc(all, func(h hooks.Harness) bool { return h.Name == rest[0] })
	if i < 0 {
		return hookTarget{}, usageErr(fmt.Errorf(`agent %s: floe has nothing to %[1]s for %[2]q, only for %[3]s. Other agents can run "floe agent report STATE --kind NAME" from their own hooks`, name, rest[0], strings.Join(harnessNames(), ", ")))
	}
	t.Harness = all[i]
	if t.path == "" {
		t.path, err = t.SettingsPath(t.home.Getenv)
	}
	return t, err
}

func (a *App) installAgent(args []string) error {
	t, err := readHookTarget("install", args)
	if err != nil {
		return err
	}
	ch, err := t.Install(t.path)
	if err != nil {
		return err
	}
	if printInstalled(t.Harness, ch) {
		fmt.Print(t.Installed)
	}
	fmt.Print(ch.Note)
	skill, err := t.Skill(t.path, t.home.Getenv)
	if err == nil {
		err = installSkill(skill)
	}
	updateOtherSkills(t.home, skill)
	if t.home.Folder() != "" {
		printSandboxInstalled(t.home)
		if allowErr := a.allowGuests(); allowErr != nil {
			fmt.Fprintf(os.Stderr, "floe: %v\n", allowErr)
		}
	}
	if err != nil {
		return fmt.Errorf("floe's %s in place, but its skill is not: %w", isOrAre(t.Harness), err)
	}
	return nil
}

// allowGuests adds to fsb's options what lets a sandbox started in a window reach floe.
func (a *App) allowGuests() error {
	if a.opts.Guests == nil {
		return nil
	}
	guests, err := a.opts.Guests()
	if err != nil {
		return err
	}
	added, err := guests.Allow()
	if err != nil || len(added) == 0 {
		return err
	}
	fmt.Printf("Added to ~/.fsb/options, so that fsb started in a floe window reaches that window of floe:\n        %s\n", strings.Join(added, "\n        "))
	return nil
}

// forgetGuests takes those lines out again, once floe has nothing left for any agent in a
// sandbox.
func (a *App) forgetGuests(home hooks.Home) error {
	if a.opts.Guests == nil {
		return nil
	}
	for _, h := range home.Harnesses() {
		path, err := h.SettingsPath(home.Getenv)
		if err != nil {
			continue
		}
		if st, err := h.Status(path); err != nil || !st.None() {
			return nil
		}
	}
	guests, err := a.opts.Guests()
	if err != nil {
		return err
	}
	return guests.Forget()
}

func printSandboxInstalled(home hooks.Home) {
	fmt.Print(hooks.SandboxInstalled)
	if floe := home.HiddenProgram(); floe != "" {
		fmt.Printf("floe is in your home folder, where a sandbox has it only with\nfsb --read %s\n", floe)
	}
}

// updateOtherSkills keeps floe's skills for other agents the same as the one
// just installed, since some agents find more than one of them.
func updateOtherSkills(home hooks.Home, installed hooks.Skill) {
	for _, skill := range home.Skills(home.Getenv) {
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

func (a *App) uninstallAgent(args []string) error {
	t, err := readHookTarget("uninstall", args)
	if err != nil {
		return err
	}
	if err := uninstallHooks(t.Harness, t.path); err != nil {
		return err
	}
	if t.home.Folder() != "" {
		if err := a.forgetGuests(t.home); err != nil {
			fmt.Fprintf(os.Stderr, "floe: %v\n", err)
		}
	}
	skill, err := t.Skill(t.path, t.home.Getenv)
	if err != nil {
		return err
	}
	return uninstallSkill(t.home, skill)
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

func uninstallSkill(home hooks.Home, skill hooks.Skill) error {
	path := skill.Path
	sk, err := skill.Uninstall(home.Getenv)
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

	if missing := printHome(hooks.Home{}, *settings); len(missing) > 0 {
		fmt.Printf("\nfloe goes by the screen of these, until \"floe agent install NAME\":\n        %s\n", wrapped(missing))
	}
	sandbox, err := hooks.SandboxHome()
	if err != nil {
		return err
	}
	fmt.Printf("\nFor agents in a sandbox of fsb, from %s:\n", sandbox.Folder())
	if missing := printHome(sandbox, ""); len(missing) == len(hooks.Harnesses()) {
		fmt.Println("nothing, until \"floe agent install NAME --sandbox\"")
	}
	if a.opts.Guests != nil {
		if guests, err := a.opts.Guests(); err == nil {
			if missing, err := guests.Missing(); err != nil {
				statusLine("fsb's options", err.Error())
			} else if len(missing) > 0 {
				fmt.Printf("\nfsb started by hand in a floe window does not reach floe, until \"floe agent install NAME --sandbox\"\nadds to ~/.fsb/options:\n        %s\n", strings.Join(missing, "\n        "))
			}
		}
	}
	return nil
}

// printHome says what is installed in a home, and returns the agents for which nothing
// is. Settings are those of the default agent, if not the usual ones.
func printHome(home hooks.Home, settings string) (missing []string) {
	var skills []hooks.Skill
	for _, h := range home.Harnesses() {
		path := settings
		if path == "" || h.Name != hooks.DefaultHarness {
			var err error
			if path, err = h.SettingsPath(home.Getenv); err != nil {
				statusLine(h.Name+" "+h.Adds(), err.Error())
				continue
			}
		}
		st, err := h.Status(path)
		if err == nil && st.None() {
			missing = append(missing, h.Name)
		} else {
			printHookStatus(home, h, path, st, err)
		}
		if skill, err := h.Skill(path, home.Getenv); err == nil && !slices.ContainsFunc(skills, skill.Same) {
			skills = append(skills, skill)
		}
	}
	for _, skill := range skills {
		printSkillStatus(home, skill)
	}
	return missing
}

// installCommand is what the user types to install for an agent, or for any.
func installCommand(home hooks.Home, name string) string {
	command := strings.TrimSuffix("floe agent install "+name, " ")
	if home.Folder() != "" {
		command += " --sandbox"
	}
	return command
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

func printHookStatus(home hooks.Home, h hooks.Harness, path string, st hooks.Status, err error) {
	how := fmt.Sprintf("out of date in %s; %s updates it", path, installCommand(home, h.Name))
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
func printSkillStatus(home hooks.Home, skill hooks.Skill) {
	users := skill.Users(home.Getenv)
	install := installCommand(home, "")
	if len(users) > 0 {
		install = installCommand(home, users[0])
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
