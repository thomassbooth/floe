// Package settings stores client choices such as the theme in a JSON file,
// reads floe.conf, and knows where floe's config files live.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/thomassbooth/floe/internal/atomicfile"
)

// File is a settings file on disk, safe for concurrent use.
type File struct {
	path string
	mu   sync.Mutex
	data data
	// broken refuses saves while the file cannot be read, so a mistake
	// being fixed by hand is never overwritten.
	broken error
}

// data must only gain optional fields, so older files still load.
type data struct {
	Theme string `json:"theme,omitempty"`
}

// DefaultPath returns the settings file's path.
func DefaultPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

// KeybindsPath returns the path of keybinds.conf, which floe only reads.
func KeybindsPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "keybinds.conf"), nil
}

// Dir returns floe's config directory, following XDG even on macOS.
func Dir() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "floe"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find settings: %w", err)
	}
	return filepath.Join(home, ".config", "floe"), nil
}

// Open loads the settings file at path. One that cannot be read comes back
// empty with the error, and is not saved over until Reload finds it fixed.
func Open(path string) (*File, error) {
	f := &File{path: path}
	return f, f.Reload()
}

// Reload reads the file again, keeping the old values if it cannot be read.
func (f *File) Reload() error {
	d, err := load(f.path)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.broken = err
	if err == nil {
		f.data = d
	}
	return err
}

func load(path string) (data, error) {
	var d data
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return d, fmt.Errorf("read settings: %w", err)
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return d, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return d, nil
}

// Theme returns the saved theme name, if one was chosen.
func (f *File) Theme() (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.data.Theme, f.data.Theme != ""
}

// SetTheme saves the theme name.
func (f *File) SetTheme(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.broken != nil {
		return fmt.Errorf("not saving settings until this is fixed: %w", f.broken)
	}
	next := f.data
	next.Theme = name
	if err := f.save(next); err != nil {
		return err
	}
	f.data = next
	return nil
}

func (f *File) save(d data) error {
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	if err := atomicfile.Write(f.path, append(raw, '\n'), 0o644); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	return nil
}
