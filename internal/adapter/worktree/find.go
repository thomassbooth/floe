package worktree

import (
	"os"
	"path/filepath"
	"strings"
)

// Checkout is a git working tree. Two with the same Repo are worktrees of
// one repository.
type Checkout struct {
	Root string
	// Repo is the git directory all of the repository's worktrees share.
	Repo string
}

// SameRepo and SameRoot compare files rather than paths, which can differ in
// case for one directory on macOS.
func (c Checkout) SameRepo(o Checkout) bool { return sameFile(c.Repo, o.Repo) }
func (c Checkout) SameRoot(o Checkout) bool { return sameFile(c.Root, o.Root) }

func sameFile(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// Find returns the checkout holding dir. It reads git's files rather than
// run git, since a hook does it for every agent on every prompt.
func Find(dir string) (Checkout, bool) {
	if !filepath.IsAbs(dir) {
		return Checkout{}, false
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return Checkout{}, false
	}
	for {
		dotGit := filepath.Join(dir, ".git")
		if info, err := os.Stat(dotGit); err == nil {
			if info.IsDir() {
				return Checkout{Root: dir, Repo: resolve(dotGit)}, true
			}
			repo, ok := linkedRepo(dir, dotGit)
			return Checkout{Root: dir, Repo: repo}, ok
		}
		up := filepath.Dir(dir)
		if up == dir {
			return Checkout{}, false
		}
		dir = up
	}
}

// linkedRepo follows a worktree's .git file, which says "gitdir: <path>",
// and that directory's commondir file. A submodule has no commondir.
func linkedRepo(root, dotGit string) (string, bool) {
	raw, err := os.ReadFile(dotGit)
	if err != nil {
		return "", false
	}
	gitDir, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir:")
	if !ok {
		return "", false
	}
	gitDir = within(root, strings.TrimSpace(gitDir))
	if raw, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		gitDir = within(gitDir, strings.TrimSpace(string(raw)))
	}
	return resolve(gitDir), true
}

func within(base, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}

func resolve(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}
