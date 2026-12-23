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
var claudeSkillText []byte

// Skill is a file that teaches an agent to drive floe.
type Skill struct {
	// Path is where it goes, given the agent's settings file.
	Path func(settings string) string
	// Installed is what to tell the user once it is newly in place.
	Installed string
	text      []byte
}

var claudeSkill = &Skill{
	Path: func(settings string) string {
		return filepath.Join(filepath.Dir(settings), "skills", "floe", "SKILL.md")
	},
	Installed: `Claude Code in a floe window now knows how to open windows without taking
your focus, run commands in them and wait for their output, start and
coordinate other agents, and name its window after what it is doing.
`,
	text: claudeSkillText,
}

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

// State reports how the skill file at path stands.
func (s *Skill) State(path string) (SkillState, error) {
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return SkillMissing, nil
	case err != nil:
		return 0, err
	case bytes.Equal(data, s.text):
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

// Install writes or updates floe's skill at path atomically.
func (s *Skill) Install(path string) (SkillChange, error) {
	st, err := s.State(path)
	res := SkillChange{Path: path, Was: st}
	if err != nil || st == SkillCurrent || st == SkillForeign {
		return res, err
	}
	// A symlinked skill (dotfiles) stays a link.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if err := atomicfile.Write(path, s.text, 0o644); err != nil {
		return res, err
	}
	res.Changed = true
	return res, nil
}

// Uninstall removes floe's skill, and its directory once empty.
func (s *Skill) Uninstall(path string) (SkillChange, error) {
	st, err := s.State(path)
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
