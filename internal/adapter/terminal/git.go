package terminal

import (
	"os"
	"path/filepath"
	"strings"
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

// branchIn returns the branch a HEAD file names, or for a detached HEAD the
// short commit.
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
