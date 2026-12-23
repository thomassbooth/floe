package hooks

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/thomassbooth/floe/internal/atomicfile"
)

// fileMark has to be in each of ownFiles, so that floe touches no other's.
var fileMark = []byte("Installed by floe:")

// ownFile is a file that is all floe's, as an agent's plugin is.
type ownFile struct {
	// name is its path below the harness's SettingsPath.
	name string
	text []byte
}

// ownFiles are in the order to write them in: a file comes after those it needs,
// as an agent may load it at once.
type ownFiles []ownFile

func (fs ownFiles) status(dir string) (Status, error) {
	var st Status
	for _, f := range fs {
		data, err := os.ReadFile(filepath.Join(dir, f.name))
		switch {
		case errors.Is(err, os.ErrNotExist):
			st.Missing = append(st.Missing, f.name)
		case err != nil:
			return Status{}, err
		case !bytes.Contains(data, fileMark):
			return Status{}, fmt.Errorf("%s is not floe's", filepath.Join(dir, f.name))
		case !bytes.Equal(data, f.text):
			st.Stale++
		default:
			st.Installed = append(st.Installed, f.name)
		}
	}
	return st, nil
}

// install writes nothing if any of the files is not floe's.
func (fs ownFiles) install(dir string) (Change, error) {
	ch := Change{Path: dir}
	st, err := fs.status(dir)
	if err != nil || st.Current() {
		return ch, err
	}
	for _, f := range fs {
		path := filepath.Join(dir, f.name)
		// A symlinked file (dotfiles) stays a link.
		if real, err := filepath.EvalSymlinks(path); err == nil {
			path = real
		}
		if err := atomicfile.Write(path, f.text, 0o644); err != nil {
			return ch, err
		}
		ch.Changed = true
	}
	return ch, nil
}

func (fs ownFiles) uninstall(dir string) (Change, error) {
	ch := Change{Path: dir}
	st, err := fs.status(dir)
	if err != nil || st.None() {
		return ch, err
	}
	// Backwards, so that what an agent loads goes before what that needs.
	for _, f := range slices.Backward(fs) {
		path := filepath.Join(dir, f.name)
		switch err := os.Remove(path); {
		case errors.Is(err, os.ErrNotExist):
			continue
		case err != nil:
			return ch, fmt.Errorf("remove floe's plugin: %w", err)
		}
		ch.Changed = true
		ch.Removed++
		// Fails, as intended, where the user keeps other files.
		if parent := filepath.Dir(f.name); parent != "." {
			_ = os.Remove(filepath.Dir(path))
		}
	}
	return ch, nil
}
