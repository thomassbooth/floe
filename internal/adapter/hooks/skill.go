package hooks

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/thomassbooth/floe/internal/atomicfile"
)

//go:embed skill.md
var skillText []byte

// Skill is the file at Path that teaches agents to drive floe. All that floe
// writes have the same text, as some agents look in more than one place.
type Skill struct{ Path string }

// SkillInstalled is what to tell the user once a skill is newly in place.
const SkillInstalled = `An agent in a floe window that reads it knows how to open windows without
taking your focus, run commands in them and wait for their output, name its
window after what it is doing, and share work with other agents.
`

// Skill is where the agent looks for floe's skill, given where its hooks are.
func (h Harness) Skill(settings string, getenv func(string) string) (Skill, error) {
	find := h.skillDir
	if find == nil {
		find = sharedSkills
	}
	dir, err := find(settings, getenv)
	if err != nil {
		return Skill{}, fmt.Errorf("find the skills of %s: %w", h.Name, err)
	}
	return Skill{Path: filepath.Join(dir, "floe", "SKILL.md")}, nil
}

// sharedSkills is the directory of skills that most agents read.
func sharedSkills(_ string, _ func(string) string) (string, error) {
	return homePath("", ".agents", "skills")
}

// Same reports whether both are one file, as when a link has several agents share
// a directory of skills. The file need not be there.
func (s Skill) Same(other Skill) bool { return resolved(s.Path) == resolved(other.Path) }

func resolved(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	dir := filepath.Dir(path)
	if dir == path {
		return path
	}
	return filepath.Join(resolved(dir), filepath.Base(path))
}

// Users names the agents that have floe's hooks in their usual place and
// read this skill. One whose hooks cannot be read is taken to be one of them.
func (s Skill) Users(getenv func(string) string) []string {
	var users []string
	for _, h := range harnesses {
		settings, err := h.SettingsPath(getenv)
		if err != nil {
			continue
		}
		if at, err := h.Skill(settings, getenv); err != nil || !at.Same(s) {
			continue
		}
		if st, err := h.Status(settings); err != nil || !st.None() {
			users = append(users, h.Name)
		}
	}
	return users
}

// Skills are the places where some agent looks for floe's skill, each once.
func Skills(getenv func(string) string) []Skill {
	var all []Skill
	for _, h := range harnesses {
		settings, err := h.SettingsPath(getenv)
		if err != nil {
			continue
		}
		if s, err := h.Skill(settings, getenv); err == nil && !slices.ContainsFunc(all, s.Same) {
			all = append(all, s)
		}
	}
	return all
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

// State reports how the skill file stands.
func (s Skill) State() (SkillState, error) {
	data, err := os.ReadFile(s.Path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return SkillMissing, nil
	case err != nil:
		return 0, err
	case bytes.Equal(data, skillText):
		return SkillCurrent, nil
	case bytes.Contains(data, skillMark):
		return SkillStale, nil
	}
	return SkillForeign, nil
}

// SkillChange is what installing or removing the skill did.
type SkillChange struct {
	Was     SkillState
	Changed bool
}

// Install writes or updates floe's skill atomically.
func (s Skill) Install() (SkillChange, error) {
	st, err := s.State()
	res := SkillChange{Was: st}
	if err != nil || st == SkillCurrent || st == SkillForeign {
		return res, err
	}
	// A symlinked skill (dotfiles) stays a link.
	path := s.Path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if err := atomicfile.Write(path, skillText, 0o644); err != nil {
		return res, err
	}
	res.Changed = true
	return res, nil
}

// Uninstall removes floe's skill, and its directory once empty.
func (s Skill) Uninstall() (SkillChange, error) {
	st, err := s.State()
	res := SkillChange{Was: st}
	if err != nil || st == SkillMissing || st == SkillForeign {
		return res, err
	}
	if err := os.Remove(s.Path); err != nil {
		return res, fmt.Errorf("remove floe's skill: %w", err)
	}
	res.Changed = true
	// Fails, as intended, if the user keeps other files beside the skill.
	_ = os.Remove(filepath.Dir(s.Path))
	return res, nil
}
