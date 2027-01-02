package hooks

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"
)

//go:embed skill.md
var skillText []byte

// Skill is the file at Path that teaches agents to drive floe. All that floe
// writes have the same text, as some agents look in more than one place.
type Skill struct {
	Path string
	home Home
}

// SkillInstalled is what to tell the user once a skill is newly in place.
const SkillInstalled = `An agent in a floe window that reads it knows how to open windows without
taking your focus, run commands in them and wait for their output, name its
window after what it is doing, and share work with other agents.
`

// SandboxInstalled is what to tell the user after that, and what an install says of the
// agent, if it was for sandboxes.
const SandboxInstalled = `In a sandbox all this holds from the next run of fsb, which first copies
~/.fsb/setup to the home of each project. There it takes the place of a file by
the same name.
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
	return Skill{Path: filepath.Join(dir, "floe", "SKILL.md"), home: h.home}, nil
}

// sharedSkills is the directory of skills that most agents read.
func sharedSkills(_ string, getenv func(string) string) (string, error) {
	return homePath(getenv, "", ".agents", "skills")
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
	for _, h := range s.home.Harnesses() {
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
func (h Home) Skills(getenv func(string) string) []Skill {
	var all []Skill
	for _, agent := range h.Harnesses() {
		settings, err := agent.SettingsPath(getenv)
		if err != nil {
			continue
		}
		if s, err := agent.Skill(settings, getenv); err == nil && !slices.ContainsFunc(all, s.Same) {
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
	data, err := s.home.read(s.Path)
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
	// KeptFor names the agents that still read a skill which so was not removed.
	KeptFor []string
}

// lock has one floe at a time change the skill, until the returned function is called.
// Most agents share one skill, so without it the directory that one floe has just made
// for it can be removed by another before the file is there.
func (s Skill) lock() (unlock func()) {
	// The directory of all skills, as that of floe's own is what goes. If it cannot be
	// made or read, what comes next says why.
	dir := filepath.Dir(filepath.Dir(s.Path))
	dir, err := s.home.real(dir)
	if err != nil {
		return func() {}
	}
	_ = s.home.make()
	_ = os.MkdirAll(dir, 0o755)
	d, err := os.Open(dir)
	if err != nil {
		return func() {}
	}
	// Some network file systems have no locks, and do without.
	for errors.Is(syscall.Flock(int(d.Fd()), syscall.LOCK_EX), syscall.EINTR) {
	}
	return func() { d.Close() }
}

// Install writes or updates floe's skill atomically.
func (s Skill) Install() (SkillChange, error) {
	defer s.lock()()
	st, err := s.State()
	res := SkillChange{Was: st}
	if err != nil || st == SkillCurrent || st == SkillForeign {
		return res, err
	}
	if err := s.home.write(s.Path, skillText, 0o644); err != nil {
		return res, err
	}
	res.Changed = true
	return res, nil
}

// Uninstall removes floe's skill, and its directory once empty, unless an agent that
// has floe's hooks still reads it.
func (s Skill) Uninstall(getenv func(string) string) (SkillChange, error) {
	if st, err := s.State(); err == nil && st == SkillMissing {
		return SkillChange{}, nil // and no directory is made only to lock it
	}
	defer s.lock()()
	st, err := s.State()
	res := SkillChange{Was: st, KeptFor: s.Users(getenv)}
	if len(res.KeptFor) > 0 {
		return res, nil
	}
	if err != nil || st == SkillMissing || st == SkillForeign {
		return res, err
	}
	if err := s.home.remove(s.Path); err != nil {
		return res, fmt.Errorf("remove floe's skill: %w", err)
	}
	res.Changed = true
	// Fails, as intended, if the user keeps other files beside the skill.
	_ = s.home.remove(filepath.Dir(s.Path))
	return res, nil
}
