package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/thomassbooth/floe/internal/adapter/jobfile"
	"github.com/thomassbooth/floe/internal/adapter/worktree"
	"github.com/thomassbooth/floe/internal/domain"
)

// jobSource is what a job was read from: a file, or standard input if file is "".
type jobSource struct {
	file string
	text []byte
}

// place is where the project of a job's folder begins and whether that is in a git
// checkout. Where something has run in a sandbox, or the job is for one, that is what the
// sandbox says and not git: a .git or a setting in the folder can be the work of what ran
// there, and has git name any folder as the top.
type place struct {
	top   string
	inGit bool
}

func placeOf(dir string, sandbox bool, project func(dir string) (SandboxProject, bool)) place {
	if project != nil {
		if p, ok := project(dir); ok && (sandbox || p.Ran) {
			return place{top: p.Root, inGit: p.Repository}
		}
	}
	return place{top: worktree.Root(dir), inGit: worktree.Inside(dir)}
}

// saveAs returns where a job that was piped in belongs, in the project that begins at
// top, or "" for one from a file. It refuses if something else is there.
func (s jobSource) saveAs(top, job string) (string, error) {
	if s.file != "" {
		return "", nil
	}
	path := filepath.Join(top, domain.JobFile(job))
	there, err := os.ReadFile(path)
	if err != nil {
		// Where nothing can be saved a job can still be carried out.
		if _, missing := os.Lstat(path); missing != nil {
			return path, nil
		}
		return "", fmt.Errorf("job apply: nothing was applied, as the job may be written down already: %w", err)
	}
	if bytes.Equal(there, s.text) {
		return path, nil
	}
	if other, err := jobfile.Read(bytes.NewReader(there)); err == nil && other.Name != job {
		return "", fmt.Errorf("job apply: nothing was applied, as %s has another job, %q: give this one another name", path, other.Name)
	}
	return "", fmt.Errorf("job apply: nothing was applied, as the job %q is written down already, and not the same, in %s\nEdit that file and run: floe job apply %q", job, path, path)
}

// keep saves a job that was applied to path, unless that is "". One that was applied
// from floe's folder in the project is there already, but may lack its .gitignore.
func (s jobSource) keep(path string) error {
	if path == "" {
		file, err := filepath.Abs(s.file)
		if err != nil {
			return err
		}
		jobs := filepath.Dir(file)
		if filepath.Join(filepath.Base(filepath.Dir(jobs)), filepath.Base(jobs)) != filepath.Dir(domain.JobFile("any")) {
			return nil
		}
		_, err = writeNew(filepath.Join(filepath.Dir(jobs), ".gitignore"), []byte("*\n"))
		return err
	}
	jobs := filepath.Dir(path)
	if err := os.MkdirAll(jobs, 0o755); err != nil {
		return err
	}
	// It comes first, so that git never sees the job.
	if _, err := writeNew(filepath.Join(filepath.Dir(jobs), ".gitignore"), []byte("*\n")); err != nil {
		return err
	}
	saved, err := writeNew(path, s.text)
	if err != nil {
		return err
	}
	if saved {
		fmt.Fprintf(os.Stderr, "floe: saved the job in %s: to change it, edit that file and apply it\n", path)
		return nil
	}
	if there, err := os.ReadFile(path); err != nil || !bytes.Equal(there, s.text) {
		return errors.New("another file has appeared there")
	}
	return nil
}

// writeNew writes a file only if there is none, and reports whether it did.
func writeNew(path string, text []byte) (bool, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = f.Write(text)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(path)
		return false, err
	}
	return true, nil
}
