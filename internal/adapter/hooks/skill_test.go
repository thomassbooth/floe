package hooks

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheSkillIsMarkedAsFloesAndNamedFloe(t *testing.T) {
	if !bytes.HasPrefix(claudeSkillText, []byte("---\nname: floe\ndescription: ")) {
		t.Fatalf("the skill must start with its frontmatter:\n%s", claudeSkillText[:80])
	}
	if !bytes.Contains(claudeSkillText, skillMark) {
		t.Fatal("the skill must carry floe's mark, or floe could not update or remove it")
	}
	if bytes.ContainsRune(claudeSkillText, '\u2014') {
		t.Fatal("the skill must not use em dashes")
	}
}

func TestClaudeSkillPathIsBesideTheSettings(t *testing.T) {
	if got := claudeSkill.Path("/home/me/.claude/settings.json"); got != "/home/me/.claude/skills/floe/SKILL.md" {
		t.Fatalf("got %s", got)
	}
}

func TestInstallUpdateAndUninstallTheSkill(t *testing.T) {
	path := claudeSkill.Path(filepath.Join(t.TempDir(), "settings.json"))

	ch, err := claudeSkill.Install(path)
	if err != nil || !ch.Changed || ch.Was != SkillMissing {
		t.Fatalf("install: %+v, %v", ch, err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, claudeSkillText) {
		t.Fatal("the skill was not written")
	}
	if ch, err := claudeSkill.Install(path); err != nil || ch.Changed || ch.Was != SkillCurrent {
		t.Fatalf("a second install should change nothing: %+v, %v", ch, err)
	}

	// An older floe's skill is brought up to date.
	old := "---\nname: floe\n---\n<!-- Installed by floe: old -->\nold words\n"
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if ch, err := claudeSkill.Install(path); err != nil || !ch.Changed || ch.Was != SkillStale {
		t.Fatalf("update: %+v, %v", ch, err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, claudeSkillText) {
		t.Fatal("the skill was not updated")
	}

	ch, err = claudeSkill.Uninstall(path)
	if err != nil || !ch.Changed {
		t.Fatalf("uninstall: %+v, %v", ch, err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("the empty skill directory should go too: %v", err)
	}
	if ch, err := claudeSkill.Uninstall(path); err != nil || ch.Changed || ch.Was != SkillMissing {
		t.Fatalf("a second uninstall should change nothing: %+v, %v", ch, err)
	}
}

func TestASkillThatIsNotFloesIsLeftAlone(t *testing.T) {
	path := claudeSkill.Path(filepath.Join(t.TempDir(), "settings.json"))
	mine := "---\nname: floe\ndescription: my own notes\n---\nmine\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, op := range map[string]func(string) (SkillChange, error){
		"install": claudeSkill.Install, "uninstall": claudeSkill.Uninstall,
	} {
		ch, err := op(path)
		if err != nil || ch.Changed || ch.Was != SkillForeign {
			t.Errorf("%s: %+v, %v", name, ch, err)
		}
		if got, _ := os.ReadFile(path); string(got) != mine {
			t.Errorf("%s changed someone else's skill: %q", name, got)
		}
	}
}

func TestInstallingTheSkillKeepsALinkALink(t *testing.T) {
	dir := t.TempDir()
	path := claudeSkill.Path(filepath.Join(dir, "settings.json"))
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
	if _, err := claudeSkill.Install(path); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link should stay a link: %v", err)
	}
	if got, _ := os.ReadFile(real); !strings.Contains(string(got), "name: floe") {
		t.Fatal("the file the link points to should be updated")
	}
}
