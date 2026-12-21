package hooks

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/thomassbooth/floe/internal/atomicfile"
)

// claudeSkill is floe's skill for Claude Code, which teaches an agent
// running in a floe window to drive floe.
//
//go:embed claude_skill.md
var claudeSkill []byte

// skillMark is in every skill floe writes, so that it changes or removes
// only its own and leaves alone one that someone else put there.
var skillMark = []byte("<!-- Installed by floe:")

// SkillState is how a skill file stands.
type SkillState int

const (
	// SkillMissing is no file.
	SkillMissing SkillState = iota
	// SkillCurrent is floe's skill, as this floe would write it.
	SkillCurrent
	// SkillStale is floe's skill from another floe, to be updated.
	SkillStale
	// SkillForeign is a file that is not floe's.
	SkillForeign
)

// ClaudeSkillPath is where floe's skill goes for the Claude Code settings
// file at settings: skills/floe/SKILL.md beside it, which for the user's
// settings is in Claude Code's own directory.
func ClaudeSkillPath(settings string) string {
	return filepath.Join(filepath.Dir(settings), "skills", "floe", "SKILL.md")
}

// ReadSkillState says how the skill file at path stands.
func ReadSkillState(path string) (SkillState, error) {
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return SkillMissing, nil
	case err != nil:
		return 0, err
	case bytes.Equal(data, claudeSkill):
		return SkillCurrent, nil
	case bytes.Contains(data, skillMark):
		return SkillStale, nil
	}
	return SkillForeign, nil
}

// SkillChange is what installing or removing the skill did.
type SkillChange struct {
	Path string
	// Was is how the file stood before.
	Was SkillState
	// Changed is set when the file was written or removed.
	Changed bool
}

// InstallClaudeSkill writes floe's skill at path, or brings floe's older
// one up to date, in one step so Claude Code never reads half of it. A
// file there that is not floe's is left as it is.
func InstallClaudeSkill(path string) (SkillChange, error) {
	st, err := ReadSkillState(path)
	res := SkillChange{Path: path, Was: st}
	if err != nil || st == SkillCurrent || st == SkillForeign {
		return res, err
	}
	// A skill kept with dotfiles, as a link, stays one.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if err := atomicfile.Write(path, claudeSkill, 0o644); err != nil {
		return res, err
	}
	res.Changed = true
	return res, nil
}

// UninstallClaudeSkill removes floe's skill at path, and its directory
// once empty. A file there that is not floe's is left as it is.
func UninstallClaudeSkill(path string) (SkillChange, error) {
	st, err := ReadSkillState(path)
	res := SkillChange{Path: path, Was: st}
	if err != nil || st == SkillMissing || st == SkillForeign {
		return res, err
	}
	if err := os.Remove(path); err != nil {
		return res, fmt.Errorf("remove floe's skill: %w", err)
	}
	res.Changed = true
	// Only if nothing else is in it: someone may keep files of their own
	// beside the skill.
	_ = os.Remove(filepath.Dir(path))
	return res, nil
}
