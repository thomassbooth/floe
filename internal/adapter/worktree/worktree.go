// Package worktree finds or makes the git worktree an agent works in, so
// several agents can work on one repository side by side, each on a
// branch of its own.
//
// A branch's worktree goes in a directory beside the repository named
// after it, as <repo>-worktrees/<branch>. Beside rather than inside, so
// the repository's own tools, searches and file watchers never wander
// into the other checkouts, and no .gitignore needs to know about them;
// and named after the repository, so worktrees of different repositories
// never meet and are easy to find and clean up.
package worktree

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Entry is one of a repository's worktrees.
type Entry struct {
	Path string
	// Branch is the branch checked out, or "" for a detached HEAD.
	Branch string
}

// Result is the worktree Ensure found or made.
type Result struct {
	Path string
	// Created is set when Ensure made it, and NewBranch when it also made
	// the branch.
	Created, NewBranch bool
}

// Ensure returns the worktree that has branch checked out, in the
// repository holding the directory from. When there is none it makes one
// in <repo>-worktrees, starting the branch from the HEAD of from if the
// branch does not exist yet.
func Ensure(from, branch string) (Result, error) {
	if _, err := git(from, "check-ref-format", "--branch", branch); err != nil {
		return Result{}, fmt.Errorf("%q is not a branch name git allows", branch)
	}
	out, err := git(from, "worktree", "list", "--porcelain")
	if err != nil {
		return Result{}, err
	}
	list := parseList(out)
	if len(list) == 0 {
		return Result{}, fmt.Errorf("%s: git listed no worktrees", from)
	}
	for _, e := range list {
		if e.Branch == branch {
			return Result{Path: e.Path}, nil
		}
	}
	path := Dir(list[0].Path, branch)
	if _, err := os.Stat(path); err == nil {
		return Result{}, fmt.Errorf("%s already exists but is not a worktree of branch %s; move it away or pick another branch", path, branch)
	}
	res := Result{Path: path, Created: true}
	if _, err := git(from, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		_, err = git(from, "worktree", "add", path, branch)
		return res, err
	}
	res.NewBranch = true
	_, err = git(from, "worktree", "add", "-b", branch, path)
	return res, err
}

// Dir is where the worktree for branch goes, for the repository whose
// main worktree is main: <repo>-worktrees/<branch> beside it.
func Dir(main, branch string) string {
	main = filepath.Clean(main)
	return filepath.Join(filepath.Dir(main), filepath.Base(main)+"-worktrees", Slug(branch))
}

// Slug turns a branch name into one directory name: "feature/login"
// becomes "feature-login".
func Slug(branch string) string {
	return strings.ReplaceAll(branch, "/", "-")
}

// parseList reads "git worktree list --porcelain": records of "key value"
// lines, separated by blank lines, the main worktree first.
func parseList(out string) []Entry {
	var list []Entry
	var cur *Entry
	for line := range strings.SplitSeq(out, "\n") {
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "worktree":
			list = append(list, Entry{Path: value})
			cur = &list[len(list)-1]
		case "branch":
			if cur != nil {
				cur.Branch = strings.TrimPrefix(value, "refs/heads/")
			}
		case "":
			cur = nil
		}
	}
	return list
}

// git runs git in dir and returns what it printed, or an error with what
// it said went wrong.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if msg := strings.TrimSpace(stderr.String()); msg != "" && errors.As(err, &exit) {
			return "", fmt.Errorf("git %s: %s", args[0], msg)
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return stdout.String(), nil
}
