package sandbox

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// optionsFile is where fsb reads the user's own options, under the home folder. What is in
// FSB_OPTIONS counts only as far as a line there allows it, and fsb does not start at all with
// one that is not allowed.
var optionsFile = filepath.Join(".fsb", "options")

// marker is the comment before the lines that floe adds to the file.
const marker = "# Added by floe: a sandbox started in a floe window may reach that window's gate."

// Guests is what lets a sandbox that the user starts by hand in a window reach floe: the
// lines in fsb's options file that allow it, and the options for such a window.
type Guests struct {
	// Home is the user's home folder, and Gates the folder of the server's gates, with links
	// followed, as fsb compares it so.
	Home, Gates string
	// Pass are the variables that the sandbox is to get.
	Pass []string
}

// lines are those that the options file needs.
func (g Guests) lines() []string {
	out := []string{"may --socket " + g.Gates}
	for _, name := range g.Pass {
		out = append(out, "may --env "+name)
	}
	return out
}

// Missing returns the lines that fsb's options file lacks for a sandbox started by hand to
// reach floe. It is nil if all are there.
func (g Guests) Missing() ([]string, error) {
	has, err := g.read()
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, line := range g.lines() {
		if !slices.Contains(has, line) {
			missing = append(missing, line)
		}
	}
	return missing, nil
}

// read returns the lines of the file as fsb takes them: without the space around them.
func (g Guests) read() ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(g.Home, optionsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read fsb's options: %w", err)
	}
	var lines []string
	for line := range strings.SplitSeq(string(raw), "\n") {
		lines = append(lines, strings.Join(strings.Fields(line), " "))
	}
	return lines, nil
}

// Options returns what to put in FSB_OPTIONS of a window whose gate is at a path, or "" while
// the options file does not allow all of it: fsb would not start then.
func (g Guests) Options(gate string) string {
	if strings.ContainsAny(gate, "\n\r") || filepath.Dir(gate) != g.Gates {
		return ""
	}
	if missing, err := g.Missing(); err != nil || len(missing) > 0 {
		return ""
	}
	lines := []string{"--socket " + gate}
	for _, name := range g.Pass {
		lines = append(lines, "--env "+name)
	}
	return strings.Join(lines, "\n")
}

// Allow adds the lines that are missing to fsb's options file, and returns them. The file is
// the user's: all that is in it stays as it is.
func (g Guests) Allow() ([]string, error) {
	if strings.ContainsAny(g.Gates, "\n\r") || !filepath.IsAbs(g.Gates) {
		return nil, fmt.Errorf("the folder of floe's gates, %q, cannot be written in fsb's options", g.Gates)
	}
	missing, err := g.Missing()
	if err != nil || len(missing) == 0 {
		return nil, err
	}
	path := filepath.Join(g.Home, optionsFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("write fsb's options: %w", err)
	}
	was, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("write fsb's options: %w", err)
	}
	text := string(was)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if !strings.Contains(text, marker) {
		text += marker + "\n"
	}
	text += strings.Join(missing, "\n") + "\n"
	// Appended in place, so that a file which is a link into the user's dotfiles stays one.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("write fsb's options: %w", err)
	}
	if _, err := f.WriteString(text); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("write fsb's options: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("write fsb's options: %w", err)
	}
	return missing, nil
}

// Forget takes out of fsb's options file the lines that Allow adds, and its comment.
func (g Guests) Forget() error {
	path := filepath.Join(g.Home, optionsFile)
	was, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("write fsb's options: %w", err)
	}
	ours := append(g.lines(), marker)
	var kept []string
	for line := range strings.SplitSeq(strings.TrimSuffix(string(was), "\n"), "\n") {
		if !slices.Contains(ours, strings.Join(strings.Fields(line), " ")) {
			kept = append(kept, line)
		}
	}
	text := ""
	if len(kept) > 0 {
		text = strings.Join(kept, "\n") + "\n"
	}
	if text == string(was) {
		return nil
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return fmt.Errorf("write fsb's options: %w", err)
	}
	return nil
}
