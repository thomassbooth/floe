package hooks

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestTheSkillIsMarkedAsFloesAndNamedFloe(t *testing.T) {
	t.Parallel()
	if !bytes.HasPrefix(skillText, []byte("---\nname: floe\ndescription: ")) {
		t.Fatalf("the skill must start with its frontmatter:\n%s", skillText[:80])
	}
	if !bytes.Contains(skillText, skillMark) {
		t.Fatal("the skill must carry floe's mark, or floe could not update or remove it")
	}
	if bytes.ContainsRune(skillText, '\u2014') {
		t.Fatal("the skill must not use em dashes")
	}
}

func TestTheSkillHasALeaderShowTheProof(t *testing.T) {
	t.Parallel()
	if !bytes.Contains(skillText, []byte("`floe job proof NAME --markdown`")) {
		t.Error("the skill does not name the command")
	}
	// A fence that the agent writes itself ends early at backticks in a criterion.
	if bytes.Contains(skillText, []byte("`floe job proof NAME`")) {
		t.Error("the skill has a leader show the proof without the fence that floe makes")
	}
}

// Some agents show only the start of a description, Kimi Code the least with
// 250 characters, and choose by it whether to read the skill.
func TestTheSkillSaysEarlyWhenToUseIt(t *testing.T) {
	t.Parallel()
	_, rest, _ := strings.Cut(string(skillText), "\ndescription: ")
	description, _, _ := strings.Cut(rest, "\n")
	if n := len(description); n > 1024 {
		t.Errorf("the description has %d bytes, more than the 1024 that agents take", n)
	}
	for _, want := range []string{"FLOE_PANE", "dev server", "share this between two agents"} {
		if i := strings.Index(description, want); i < 0 || i+len(want) > 250 {
			t.Errorf("%q should be within the first 250 characters:\n%s", want, description)
		}
	}
}

func TestEachAgentsSkillIsWhereItLooks(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	const shared = "/home/me/.agents/skills/floe/SKILL.md"
	for _, c := range []struct {
		name, want string
		env        map[string]string
	}{
		{"claude", "/home/me/.claude/skills/floe/SKILL.md", nil},
		{"claude", "/c/skills/floe/SKILL.md", map[string]string{"CLAUDE_CONFIG_DIR": "/c"}},
		{"codex", shared, map[string]string{"CODEX_HOME": "/x"}},
		{"pi", shared, map[string]string{"PI_CODING_AGENT_DIR": "/x"}},
		{"copilot", shared, nil},
		{"copilot", "/x/skills/floe/SKILL.md", map[string]string{"COPILOT_HOME": "/x"}},
		{"gemini", shared, nil},
		{"gemini", "/x/.agents/skills/floe/SKILL.md", map[string]string{"GEMINI_CLI_HOME": "/x"}},
		{"letta", "/home/me/.letta/skills/floe/SKILL.md", nil},
		{"letta", "/x/skills/floe/SKILL.md", map[string]string{"LETTA_HOME": "/x"}},
		{"letta", "/x/skills/floe/SKILL.md", map[string]string{"LETTA_HOME": "/y", "LETTA_CONFIG_DIR": "/x"}},
	} {
		getenv := func(name string) string { return c.env[name] }
		h, _ := HarnessNamed(c.name)
		settings, err := h.SettingsPath(getenv)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := h.Skill(settings, getenv); err != nil || got.Path != c.want {
			t.Errorf("%s with %v: got %s, %v; want %s", c.name, c.env, got.Path, err, c.want)
		}
	}
}

func noEnv(string) string { return "" }

func TestInstallUpdateAndUninstallTheSkill(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "skills", "floe", "SKILL.md")

	ch, err := Skill{Path: path}.Install()
	if err != nil || !ch.Changed || ch.Was != SkillMissing {
		t.Fatalf("install: %+v, %v", ch, err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, skillText) {
		t.Fatal("the skill was not written")
	}
	if ch, err := (Skill{Path: path}.Install()); err != nil || ch.Changed || ch.Was != SkillCurrent {
		t.Fatalf("a second install should change nothing: %+v, %v", ch, err)
	}

	// An older floe's skill is brought up to date.
	old := "---\nname: floe\n---\n<!-- Installed by floe: old -->\nold words\n"
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if ch, err := (Skill{Path: path}.Install()); err != nil || !ch.Changed || ch.Was != SkillStale {
		t.Fatalf("update: %+v, %v", ch, err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, skillText) {
		t.Fatal("the skill was not updated")
	}

	ch, err = Skill{Path: path}.Uninstall(noEnv)
	if err != nil || !ch.Changed {
		t.Fatalf("uninstall: %+v, %v", ch, err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("the empty skill directory should go too: %v", err)
	}
	if ch, err := (Skill{Path: path}.Uninstall(noEnv)); err != nil || ch.Changed || ch.Was != SkillMissing {
		t.Fatalf("a second uninstall should change nothing: %+v, %v", ch, err)
	}
}

func TestASkillThatIsNotFloesIsLeftAlone(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "skills", "floe", "SKILL.md")
	mine := "---\nname: floe\ndescription: my own notes\n---\nmine\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, op := range map[string]func() (SkillChange, error){
		"install": Skill{Path: path}.Install, "uninstall": func() (SkillChange, error) { return Skill{Path: path}.Uninstall(noEnv) },
	} {
		ch, err := op()
		if err != nil || ch.Changed || ch.Was != SkillForeign {
			t.Errorf("%s: %+v, %v", name, ch, err)
		}
		if got, _ := os.ReadFile(path); string(got) != mine {
			t.Errorf("%s changed someone else's skill: %q", name, got)
		}
	}
}

func TestInstallingTheSkillKeepsALinkALink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "skills", "floe", "SKILL.md")
	real := filepath.Join(dir, "dotfiles", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, []byte("<!-- Installed by floe: old -->"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, path); err != nil {
		t.Fatal(err)
	}
	if _, err := (Skill{Path: path}.Install()); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link should stay a link: %v", err)
	}
	if got, _ := os.ReadFile(real); !strings.Contains(string(got), "name: floe") {
		t.Fatal("the file the link points to should be updated")
	}
}

// Several floes at once, as when the hooks of two agents that share the skill are installed
// and removed side by side. Without a lock a few in a thousand of each fail.
func TestTheSkillIsInstalledAndRemovedAtOnce(t *testing.T) {
	t.Parallel()
	skill := Skill{Path: filepath.Join(t.TempDir(), "skills", "floe", "SKILL.md")}
	var all sync.WaitGroup
	for i := range 12 {
		all.Add(1)
		go func() {
			defer all.Done()
			for range 4000 {
				what, do := "install", skill.Install
				if i%2 == 1 {
					what, do = "uninstall", func() (SkillChange, error) { return skill.Uninstall(noEnv) }
				}
				if _, err := do(); err != nil {
					t.Errorf("%s: %v", what, err)
					return
				}
			}
		}()
	}
	all.Wait()
}
