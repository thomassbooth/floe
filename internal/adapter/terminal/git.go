package terminal

import (
	"cmp"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// headFile finds the git HEAD file for dir, following a worktree's .git
// file to the directory it points to.
func headFile(dir string) (string, bool) {
	if dir == "" {
		return "", false
	}
	for d := filepath.Clean(dir); ; {
		dotGit := filepath.Join(d, ".git")
		if fi, err := os.Stat(dotGit); err == nil {
			if fi.IsDir() {
				return filepath.Join(dotGit, "HEAD"), true
			}
			// A worktree's .git is a file saying "gitdir: <path>".
			raw, err := readSmall(dotGit)
			if err != nil {
				return "", false
			}
			gitDir, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir:")
			if !ok {
				return "", false
			}
			gitDir = strings.TrimSpace(gitDir)
			if !filepath.IsAbs(gitDir) {
				gitDir = filepath.Join(d, gitDir)
			}
			return filepath.Join(gitDir, "HEAD"), true
		}
		up := filepath.Dir(d)
		if up == d {
			return "", false
		}
		d = up
	}
}

// readSmall reads the beginning of a file of git's. Whatever a program can put in its place,
// such as a pipe or a link to a device, neither holds up the watcher nor fills the memory.
func readSmall(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, cmp.Or(err, fs.ErrInvalid)
	}
	return io.ReadAll(io.LimitReader(f, 8<<10))
}

// branchIn returns the branch a HEAD file names, or for a detached HEAD the
// short commit.
func branchIn(head string) (string, bool) {
	raw, err := readSmall(head)
	if err != nil {
		return "", false
	}
	content := strings.TrimSpace(string(raw))
	if ref, ok := strings.CutPrefix(content, "ref:"); ok {
		ref = strings.TrimSpace(ref)
		if name, ok := strings.CutPrefix(ref, "refs/heads/"); ok && name != "" {
			return name, true
		}
		return "", false
	}
	const short = 7
	if len(content) >= short && strings.Trim(content, "0123456789abcdef") == "" {
		return content[:short], true
	}
	return "", false
}
