package terminal

import (
	"os"
	"path/filepath"
	"strings"
)

// headFile finds the HEAD file of the git repository dir is in: .git/HEAD
// in the nearest directory up from dir that has a .git, or, when that .git
// is a file, as in a worktree, HEAD in the directory it points to. It
// reports false outside a repository.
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
			raw, err := os.ReadFile(dotGit)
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

// branchIn reads which branch a HEAD file names: the branch's name, or for
// a detached HEAD the commit, shortened as git shortens it. It reports
// false when the file cannot be read or says neither.
func branchIn(head string) (string, bool) {
	raw, err := os.ReadFile(head)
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
