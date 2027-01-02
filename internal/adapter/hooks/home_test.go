package hooks

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// testFloe is a path with much of what one can have and still be named in a hook.
const testFloe = "/opt/my tools/é #1 & (co); *~/floe"

// sandboxHome is one in a home folder made up for the test.
func sandboxHome(t *testing.T) Home {
	t.Helper()
	// Behind any link, as the folder for temporary files is one on macOS.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return Home{folder: filepath.Join(dir, ".fsb", "setup"), floe: testFloe}
}

// inHome returns where the agent's hooks and its skill are.
func inHome(t *testing.T, h Harness) (settings string, skill Skill) {
	t.Helper()
	settings, err := h.SettingsPath(h.home.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if skill, err = h.Skill(settings, h.home.Getenv); err != nil {
		t.Fatal(err)
	}
	return settings, skill
}

// installAll has everything of floe's for an agent installed, and uninstallAll
// taken out.
func installAll(t *testing.T, h Harness) error {
	t.Helper()
	settings, skill := inHome(t, h)
	if _, err := h.Install(settings); err != nil {
		return err
	}
	_, err := skill.Install()
	return err
}

func uninstallAll(t *testing.T, h Harness) error {
	t.Helper()
	settings, skill := inHome(t, h)
	if _, err := h.Uninstall(settings); err != nil {
		return err
	}
	_, err := skill.Uninstall(h.home.Getenv)
	return err
}

// tree is what the files below a directory hold, and where its links lead.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, _ := filepath.Rel(dir, path)
		if d.Type()&os.ModeSymlink != 0 {
			to, err := os.Readlink(path)
			files[name] = "-> " + to
			return err
		}
		data, err := os.ReadFile(path)
		files[name] = string(data)
		return err
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return files
}

// otherFloe finds hooks and plugins that would run another floe than the one named.
var otherFloe = regexp.MustCompile(`:-floe|\|\| "floe"`)

func TestEveryAgentsHooksForASandboxStayInItsSetupAndNameFloeByItsPath(t *testing.T) {
	// The user's own home and settings, where nothing may end up.
	mine := t.TempDir()
	t.Setenv("HOME", mine)
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "GROK_HOME", "LETTA_MODS_DIR", "PI_CODING_AGENT_DIR", "GEMINI_CLI_HOME"} {
		t.Setenv(name, filepath.Join(mine, "elsewhere"))
	}
	for _, h := range sandboxHome(t).Harnesses() {
		h.home = sandboxHome(t)
		if err := installAll(t, h); err != nil {
			t.Errorf("%s: %v", h.Name, err)
			continue
		}
		settings, skill := inHome(t, h)
		if st, err := h.Status(settings); err != nil || !st.Current() {
			t.Errorf("%s: installed, its status is %+v, %v", h.Name, st, err)
		}
		if st, err := skill.State(); err != nil || st != SkillCurrent {
			t.Errorf("%s: its skill is %v, %v", h.Name, st, err)
		}
		named := false
		for name, text := range tree(t, h.home.folder) {
			named = named || strings.Contains(text, testFloe)
			if other := otherFloe.FindString(text); other != "" {
				t.Errorf("%s: %s has %s", h.Name, name, other)
			}
		}
		if !named {
			t.Errorf("%s: nothing names floe by its path", h.Name)
		}
		if info, err := os.Stat(filepath.Dir(h.home.folder)); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("%s: others can look in .fsb: %v, %v", h.Name, info, err)
		}
		moved := h
		moved.home.floe = "/usr/local/bin/floe"
		if st, err := moved.Status(settings); err != nil || st.Current() || st.None() {
			t.Errorf("%s: once floe has moved its status is %+v, %v", h.Name, st, err)
		}

		if err := uninstallAll(t, h); err != nil {
			t.Errorf("%s: uninstall: %v", h.Name, err)
		}
		for name, text := range tree(t, h.home.folder) {
			if !strings.Contains(name, firstBackup) && (hasOurs([]byte(text)) || strings.Contains(text, "Installed by floe")) {
				t.Errorf("%s: left %s with\n%s", h.Name, name, text)
			}
		}
	}
	if left := tree(t, mine); len(left) > 0 {
		t.Errorf("the user's own home has %v", slices.Collect(maps.Keys(left)))
	}
}

// Each file and directory that an install makes is in turn a link to one of the user's
// outside, with that there and without. This goes by what an install writes, so that a new
// agent, or a new file of one, is in it too.
func TestNoLinkInASetupLeadsFloeOutOfIt(t *testing.T) {
	t.Parallel()
	for _, h := range (Home{}).Harnesses() {
		t.Run(h.Name, func(t *testing.T) {
			t.Parallel()
			h.home = sandboxHome(t)
			if err := installAll(t, h); err != nil {
				t.Fatal(err)
			}
			installed := tree(t, h.home.folder)
			links := map[string]bool{}
			for name := range installed {
				for ; name != "."; name = filepath.Dir(name) {
					links[name] = true
				}
			}
			for link := range links {
				for _, there := range []string{"nothing", "the user's", "floe's"} {
					t.Run(link+" to "+there, func(t *testing.T) { leadsNowhere(t, h, installed, link, there) })
				}
			}
		})
	}
}

// leadsNowhere moves what is at link out of a setup, to what the user has of their own,
// leaves a link in its place, and sees what floe does with it.
func leadsNowhere(t *testing.T, h Harness, installed map[string]string, link, there string) {
	h.home = sandboxHome(t)
	setup := h.home.folder
	outside := filepath.Join(filepath.Dir(filepath.Dir(setup)), "mine")
	for name, text := range installed {
		to := filepath.Join(setup, name)
		if below, err := filepath.Rel(link, name); err == nil && filepath.IsLocal(below) {
			if there == "nothing" {
				continue
			}
			to = filepath.Join(outside, below)
			if there == "the user's" {
				text = "{}"
			}
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	at := filepath.Join(setup, link)
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, at); err != nil {
		t.Fatal(err)
	}
	before := tree(t, filepath.Dir(filepath.Dir(setup)))

	// Of an older floe, so that there is something to write.
	older := h
	older.home.floe = "/old/floe"
	settings, skill := inHome(t, h)
	stErr := func() error { _, err := h.Status(settings); return err }()
	_, skillErr := skill.State()
	if stErr == nil && skillErr == nil {
		t.Errorf("its status does not tell of the link")
	}
	for what, err := range map[string]error{"install": installAll(t, h), "install of an older floe's": installAll(t, older)} {
		if err == nil {
			t.Errorf("%s: no error", what)
		}
	}
	_ = uninstallAll(t, h)
	for name, text := range tree(t, outside) {
		if before[filepath.Join("mine", name)] != text {
			t.Errorf("%s outside is now\n%s", name, text)
		}
	}
	if _, err := os.Stat(outside); there == "nothing" && err == nil {
		t.Error("something was made outside")
	}
	if there != "nothing" && len(tree(t, outside)) != len(installedBelow(installed, link)) {
		t.Errorf("outside there are now %v", slices.Collect(maps.Keys(tree(t, outside))))
	}
}

func installedBelow(installed map[string]string, dir string) (names []string) {
	for name := range installed {
		if below, err := filepath.Rel(dir, name); err == nil && filepath.IsLocal(below) {
			names = append(names, name)
		}
	}
	return names
}

// Settings that several agents share can be one file, and the whole setup can be kept
// elsewhere.
func TestALinkWithinASetupIsFollowed(t *testing.T) {
	t.Parallel()
	home := sandboxHome(t)
	dotfiles := filepath.Join(filepath.Dir(filepath.Dir(home.folder)), "dotfiles")
	for _, dir := range []string{filepath.Join(dotfiles, "shared"), filepath.Join(dotfiles, ".factory"), filepath.Dir(home.folder)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	real := filepath.Join(dotfiles, "shared", "droid.json")
	writeSettings(t, real, `{"mine": 1}`)
	link := filepath.Join(home.folder, ".factory", "settings.local.json")
	for at, to := range map[string]string{home.folder: dotfiles, filepath.Join(dotfiles, ".factory", "settings.local.json"): "../shared/droid.json"} {
		if err := os.Symlink(to, at); err != nil {
			t.Fatal(err)
		}
	}
	h := droid
	h.home = home
	if err := installAll(t, h); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 || !hasOurs(read(t, real)) {
		t.Errorf("the link is %v, %v, and the file behind it\n%s", info, err, read(t, real))
	}
	if err := uninstallAll(t, h); err != nil || string(read(t, real)) != `{"mine": 1}` {
		t.Errorf("uninstall: %v, left\n%s", err, read(t, real))
	}
}

// The user may have copied their own settings there, with the hooks for outside.
func TestHooksCopiedFromTheUsersOwnHomeAreOutOfDateInASetup(t *testing.T) {
	t.Parallel()
	h := droid
	h.home = sandboxHome(t)
	settings, _ := inHome(t, h)
	if _, err := droid.Install(settings); err != nil {
		t.Fatal(err)
	}
	if st, err := h.Status(settings); err != nil || st.Current() || st.Stale == 0 {
		t.Errorf("status: %+v, %v", st, err)
	}
	if _, err := h.Install(settings); err != nil || strings.Contains(string(read(t, settings)), shellProgram) {
		t.Errorf("install: %v, left\n%s", err, read(t, settings))
	}
}

// What a hook runs is exactly the program it was given, whatever is in its path, or the
// path is refused.
func TestPropertyAHookRunsTheFloeItNames(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ran := filepath.Join(root, "ran")
	for i, odd := range strings.Split(" |  |a b|é|#|&|;|*|~|!|%s|(|)|<|>|[a]|=|:-|,|^|'|\"|`|$|$HOME|\\|{|}|\n|\t|\x01|\xff|\u2028", "|") {
		dir := filepath.Join(root, fmt.Sprint(i), "x"+odd+"y")
		home := Home{folder: root, floe: filepath.Join(dir, "floe")}
		refused := strings.ContainsAny(odd, "'\"`$\\{}\n\t\x01\u2028") || odd == "\xff"
		if err := home.checkProgram(); (err != nil) != refused {
			t.Errorf("%q: %v, want refused %v", odd, err, refused)
		}
		if refused {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeScript(t, home.floe, `echo "$0" >'`+ran+`'`)
		for _, command := range []string{ClaudeCommand, CodexCommand, cursorHooks.command, antigravityCommand("Stop", "{}")} {
			_ = os.Remove(ran)
			cmd := exec.Command("/bin/sh", "-c", home.naming(command))
			cmd.Env = []string{"PATH=/bin:/usr/bin", "FLOE_PANE=1"}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%q: %v, %s", odd, err, out)
			}
			if got, _ := os.ReadFile(ran); string(got) != home.floe+"\n" {
				t.Errorf("%q: %s ran %q", odd, home.naming(command), got)
			}
		}
	}
}

func TestASandboxFindsFloeByAPathThatLasts(t *testing.T) {
	t.Parallel()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	cellar, brewed := filepath.Join(root, "Cellar", "floe"), filepath.Join(root, "bin", "floe")
	linked, own := filepath.Join(home, "bin", "floe"), filepath.Join(home, "go", "floe")
	for _, path := range []string{cellar, brewed, linked, own} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeSettings(t, cellar, "")
	writeSettings(t, own, "")
	for _, link := range []string{brewed, linked} {
		if err := os.Symlink(cellar, link); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ name, exe, onPath, want string }{
		{"Homebrew's link, as Linux tells what runs", cellar, brewed, brewed},
		{"Homebrew's link, as macOS does", brewed, brewed, brewed},
		{"another floe on PATH", own, brewed, own},
		{"none on PATH", cellar, "", cellar},
		{"a link in the home folder", linked, linked, cellar},
		{"a relative PATH", cellar, "bin/floe", cellar},
	} {
		if got := programInside(c.exe, c.onPath, home); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// An uninstall looks at each file before it takes any out, so this is not reached through
// one. It has to hold by itself all the same.
func TestNothingIsRemovedThroughALinkOutOfASetup(t *testing.T) {
	t.Parallel()
	home := sandboxHome(t)
	outside := t.TempDir()
	mine := filepath.Join(outside, "floe.json")
	writeSettings(t, mine, "mine")
	if err := os.MkdirAll(home.folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(home.folder, "hooks")); err != nil {
		t.Fatal(err)
	}
	if err := home.remove(filepath.Join(home.folder, "hooks", "floe.json")); err == nil || string(read(t, mine)) != "mine" {
		t.Errorf("removed: %v", err)
	}
}
