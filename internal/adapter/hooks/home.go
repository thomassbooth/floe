package hooks

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/thomassbooth/floe/internal/atomicfile"
)

// Home is a home folder in which agents look for their hooks and skills. The zero
// Home is the user's own.
type Home struct {
	// folder is for a home that sandboxes get a copy of. Nothing outside it is read
	// or written through a link in it: an agent's settings there are often a link
	// to the user's own, which hooks for a sandbox must not end up in.
	folder string
	// floe is the program that hooks run where FLOE_BIN names none. "" is the one on
	// PATH, which a sandbox may not have.
	floe string
}

// SandboxHome is what fsb copies to the home of each project before a run.
func SandboxHome() (Home, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Home{}, fmt.Errorf("find the setup of fsb: %w", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return Home{}, fmt.Errorf("find floe binary: %w", err)
	}
	onPath, _ := exec.LookPath("floe")
	return Home{folder: filepath.Join(home, ".fsb", "setup"), floe: programInside(exe, onPath, home)}, nil
}

// programInside returns the path by which a sandbox finds floe, given the one that runs
// and the one on PATH. Of one in the home folder fsb opens only the file itself, not a
// link to it. Elsewhere the link is better, as Homebrew's outlives an upgrade.
func programInside(exe, onPath, home string) string {
	real := behindLink(exe)
	path := exe
	if filepath.IsAbs(onPath) && behindLink(onPath) == real {
		path = onPath
	}
	if isBelow(path, home) {
		return real
	}
	return path
}

// Folder is where a home for sandboxes is, or "" for the user's own.
func (h Home) Folder() string { return h.folder }

// HiddenProgram returns the program that hooks name if a sandbox does not have it unless
// told to, or else "". That is one in the user's home folder on Linux. On macOS a sandbox
// can run any program.
func (h Home) HiddenProgram() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil && (isBelow(h.floe, home) || isBelow(h.floe, behindLink(home))) {
		return h.floe
	}
	return ""
}

// Getenv is the environment of the agents. fsb passes none of the variables on by which
// they find their settings.
func (h Home) Getenv(name string) string {
	switch {
	case h.folder == "":
		return os.Getenv(name)
	case name == "HOME":
		return h.folder
	}
	return ""
}

// Harnesses are those whose hooks floe knows, in the order to list them.
func (h Home) Harnesses() []Harness {
	all := make([]Harness, len(harnesses))
	for i, harness := range harnesses {
		harness.home = h
		all[i] = harness
	}
	return all
}

// userHome is the home folder of the agents with an environment.
func userHome(getenv func(string) string) (string, error) {
	if getenv != nil {
		if home := getenv("HOME"); home != "" {
			return home, nil
		}
	}
	return os.UserHomeDir()
}

// The ways in which the hooks and plugins name the floe on PATH.
const (
	shellProgram = `${FLOE_BIN:-floe}`
	jsProgram    = `FLOE_BIN || "floe"`
)

// naming has a command, or the text of a plugin, run the floe of this home.
func (h Home) naming(text string) string {
	if h.floe == "" {
		return text
	}
	return strings.NewReplacer(
		shellProgram, `${FLOE_BIN:-`+h.floe+`}`,
		jsProgram, `FLOE_BIN || `+strconv.Quote(h.floe),
	).Replace(text)
}

// checkProgram refuses a path that would mean something else in a shell command, or in the
// JSON, TOML, Lua or JavaScript around one.
func (h Home) checkProgram() error {
	odd := func(r rune) bool { return !unicode.IsPrint(r) || strings.ContainsRune("\"'`$\\{}", r) }
	if h.floe != "" && (!utf8.ValidString(h.floe) || strings.ContainsFunc(h.floe, odd)) {
		return fmt.Errorf("hooks cannot name floe by the path %q: put it where the path has no quotes, braces, $ or backslashes", h.floe)
	}
	return nil
}

// real is the path behind any links, and an error for one that leads out of a home for
// sandboxes, or nowhere. The file need not be there.
func (h Home) real(path string) (string, error) {
	if h.folder == "" {
		return behindLink(path), nil
	}
	folder, err := followed(h.folder)
	if err != nil {
		return "", err
	}
	real, err := followed(path)
	if err != nil {
		return "", err
	}
	if real != folder && !isBelow(real, folder) {
		return "", fmt.Errorf("%s leads out of %s, to %s, which floe leaves alone: put a copy there in place of the link", path, h.folder, real)
	}
	return real, nil
}

// followed is where a path leads, also if the last parts of it are not there.
func followed(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if !errors.Is(err, os.ErrNotExist) {
		return real, err
	}
	if _, err := os.Lstat(path); err == nil {
		return "", fmt.Errorf("%s is a link that leads nowhere", path)
	}
	dir, err := followed(filepath.Dir(path))
	return filepath.Join(dir, filepath.Base(path)), err
}

func isBelow(path, dir string) bool {
	below, err := filepath.Rel(dir, path)
	return err == nil && below != "." && filepath.IsLocal(below)
}

func (h Home) read(path string) ([]byte, error) {
	real, err := h.real(path)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(real)
}

// write replaces a file whole. One that is a link (dotfiles) stays a link.
func (h Home) write(path string, data []byte, perm os.FileMode) error {
	real, err := h.real(path)
	if err != nil {
		return err
	}
	if err := h.make(); err != nil {
		return err
	}
	return atomicfile.Write(real, data, perm)
}

// make makes the folder as fsb does, closed to others.
func (h Home) make() error {
	if h.folder == "" {
		return nil
	}
	return os.MkdirAll(h.folder, 0o700)
}

// remove takes out a file, or a directory that is empty. Of a link it takes out that
// alone.
func (h Home) remove(path string) error {
	if _, err := h.real(filepath.Dir(path)); err != nil {
		return err
	}
	return os.Remove(path)
}
