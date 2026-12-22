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

//go:embed claude_skill.md
var claudeSkill []byte

// skillMark lets floe touch only skill files it wrote itself.
var skillMark = []byte("<!-- Installed by floe:")

// SkillState is how a skill file stands.
type SkillState int

// The states of a skill file. SkillStale is floe's skill from another
// floe version, and SkillForeign a file that is not floe's.
const (
	SkillMissing SkillState = iota
	SkillCurrent
	SkillStale
	SkillForeign
)

// ClaudeSkillPath is where floe's skill goes, beside a Claude Code settings file.
func ClaudeSkillPath(settings string) string {
	return filepath.Join(filepath.Dir(settings), "skills", "floe", "SKILL.md")
}

// ReadSkillState reports how the skill file at path stands.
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
	Path    string
	Was     SkillState
	Changed bool
}

// InstallClaudeSkill writes or updates floe's skill at path atomically.
func InstallClaudeSkill(path string) (SkillChange, error) {
	st, err := ReadSkillState(path)
	res := SkillChange{Path: path, Was: st}
	if err != nil || st == SkillCurrent || st == SkillForeign {
		return res, err
	}
	// A symlinked skill (dotfiles) stays a link.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if err := atomicfile.Write(path, claudeSkill, 0o644); err != nil {
		return res, err
	}
	res.Changed = true
	return res, nil
}

// UninstallClaudeSkill removes floe's skill, and its directory once empty.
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
	// Fails, as intended, if the user keeps other files beside the skill.
	_ = os.Remove(filepath.Dir(path))
	return res, nil
}
