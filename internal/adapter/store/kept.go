package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/thomassbooth/floe/internal/atomicfile"
)

// kept is a file that floe keeps its state in, and that saving never replaces
// while it holds something that was neither loaded nor kept elsewhere.
type kept struct {
	path string
	// what the file holds, such as "sessions".
	what string
	// refused is why the file must not be saved over.
	refused error
}

// load has parse take in the file, and reports whether it did. A missing file
// is no error. One that parse cannot make sense of is moved aside, so that saving
// does not replace it, and the error says where to. One that cannot be read may be
// fine, so it stays and save refuses to replace it.
func (k *kept) load(parse func([]byte) error) (bool, error) {
	raw, err := os.ReadFile(k.path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		k.refused = err
		return false, fmt.Errorf("%s not restored, and none will be saved: %w", k.what, err)
	}
	if err := parse(raw); err != nil {
		aside, keepErr := k.Backup()
		if keepErr != nil {
			return false, fmt.Errorf("%s not restored: %w; %w", k.what, err, keepErr)
		}
		// The copy is safe, so a file that cannot be removed may be replaced.
		_ = os.Remove(k.path)
		return false, fmt.Errorf("%s not restored, kept in %s: %w", k.what, aside, err)
	}
	return true, nil
}

// Backup copies the file beside itself, under a name not yet taken, and
// returns the copy's path. If it fails, save refuses to replace the file.
func (k *kept) Backup() (string, error) {
	aside, err := k.backup()
	if err != nil {
		k.refused = err
		return "", fmt.Errorf("none will be saved, as %s could not be kept: %w", k.path, err)
	}
	return aside, nil
}

func (k *kept) backup() (string, error) {
	raw, err := os.ReadFile(k.path)
	if err != nil {
		return "", err
	}
	for n := 1; ; n++ {
		path := fmt.Sprintf("%s.backup-%d", k.path, n)
		c, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = c.Write(raw)
		// The original goes next, so the copy has to be on disk.
		if err := cmp.Or(err, c.Sync(), c.Close()); err != nil {
			_ = os.Remove(path)
			return "", err
		}
		return path, nil
	}
}

// refusal is nil again once someone has moved the file out of the way.
func (k *kept) refusal() error {
	if k.refused == nil {
		return nil
	}
	if _, err := os.Lstat(k.path); errors.Is(err, fs.ErrNotExist) {
		k.refused = nil
		return nil
	}
	return fmt.Errorf("%s not saved, to keep those in %s: %w", k.what, k.path, k.refused)
}

// Refused is why the file must not be saved over, or empty if it may be. Reading the file
// again need not tell, so a server passes this on to the next.
func (k *kept) Refused() string {
	if k.refusal() == nil {
		return ""
	}
	return k.refused.Error()
}

// Refuse has the file not saved over for a reason that Refused gave. Without one it may be.
func (k *kept) Refuse(why string) {
	k.refused = nil
	if why != "" {
		k.refused = errors.New(why)
	}
}

func (k *kept) save(v any) error {
	if err := k.refusal(); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("%s not saved: %w", k.what, err)
	}
	if err := atomicfile.Write(k.path, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("%s not saved: %w", k.what, err)
	}
	return nil
}
