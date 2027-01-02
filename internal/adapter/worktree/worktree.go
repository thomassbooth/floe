// Package worktree finds or makes the git worktree an agent works in, so
// several agents can share a repository, each on its own branch.
//
// Worktrees go in <repo>-worktrees/<branch> beside the repository, not
// inside it, so its tools, searches and file watchers never wander into
// other checkouts and no .gitignore needs to know about them.
package worktree

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Entry is one of a repository's worktrees.
type Entry struct {
	Path   string
	Branch string // "" for a detached HEAD
}

// Result is the worktree Ensure found or made.
type Result struct {
	Path               string
	Created, NewBranch bool
}

// Ensure returns the worktree with branch checked out in the repository
// holding from, making one if needed, and the branch from from's HEAD if it
// does not exist yet. A worktree deleted by hand is made again where it was.
func Ensure(from, branch string) (Result, error) { return trees{}.ensure(from, branch) }

// EnsureGuarded is Ensure for a repository that a sandbox works in, run by someone outside
// of it. from has to be the root of a checkout, and git looks at no repository above it. It
// gets nothing of git's from the environment and runs no hook. The worktree is the
// repository's main one or is where floe puts them, beside the repository: what the
// repository lists elsewhere is refused, as the sandbox can write that list.
//
// Git runs none of the programs that the repository's config names, such as a filter, so
// files that one would have changed are checked out as git holds them.
func EnsureGuarded(from, branch string) (Result, error) {
	return trees{guarded: true}.ensure(from, branch)
}

// trees says how git is run to find, make and remove worktrees.
type trees struct {
	// guarded is set for a repository that a sandbox works in.
	guarded bool
}

func (t trees) ensure(from, branch string) (Result, error) {
	git := t.git
	if t.guarded {
		if err := fit(); err != nil {
			return Result{}, err
		}
		if _, err := os.Lstat(filepath.Join(from, ".git")); err != nil {
			return Result{}, fmt.Errorf("%s is not the root of a git checkout: it holds no .git", from)
		}
	}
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
	for i, e := range list {
		if e.Branch != branch {
			continue
		}
		if t.guarded && i > 0 && filepath.Clean(e.Path) != Dir(list[0].Path, branch) {
			return Result{}, fmt.Errorf("branch %s is checked out in %s, which is not where floe keeps the worktrees of %s: pick another branch", branch, e.Path, list[0].Path)
		}
		// The main worktree need not hold a .git, but the others must.
		if _, err := os.Stat(filepath.Join(e.Path, ".git")); i > 0 && errors.Is(err, fs.ErrNotExist) {
			// Git keeps a deleted worktree listed. Forcing it once still
			// refuses a locked one, which may be on a disk not mounted.
			_, err := git(from, "worktree", "add", "--quiet", "--force", e.Path, branch)
			return Result{Path: e.Path, Created: err == nil}, err
		}
		return Result{Path: e.Path}, nil
	}
	path := Dir(list[0].Path, branch)
	if _, err := os.Stat(path); err == nil {
		return Result{}, fmt.Errorf("%s already exists but is not a worktree of branch %s; move it away or pick another branch", path, branch)
	}
	// If git fails, what is there may be another's, who was quicker.
	res := Result{Path: path}
	if _, err := git(from, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		_, err = git(from, "worktree", "add", path, branch)
		res.Created = err == nil
		return res, err
	}
	_, err = git(from, "worktree", "add", "-b", branch, path)
	res.Created, res.NewBranch = err == nil, err == nil
	return res, err
}

// Root is the top of the checkout that holds dir, or dir itself if none does.
func Root(dir string) string {
	out, err := git(dir, "rev-parse", "--show-toplevel")
	if root := strings.TrimSuffix(out, "\n"); err == nil && root != "" {
		return root
	}
	return dir
}

// Inside reports whether dir is in a checkout that git knows.
func Inside(dir string) bool {
	out, err := git(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

// Dir is where the worktree for branch goes, given the main worktree.
func Dir(main, branch string) string {
	main = filepath.Clean(main)
	return filepath.Join(filepath.Dir(main), filepath.Base(main)+"-worktrees", Slug(branch))
}

// Slug turns a branch name into one directory name, as "feature/login"
// into "feature-login".
func Slug(branch string) string {
	return strings.ReplaceAll(branch, "/", "-")
}

// parseList reads "git worktree list --porcelain", which lists the main
// worktree first.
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

// git runs git in dir with guard, as the checkout can hold repositories of an agent's own.
// For a repository that a sandbox works in it runs no hook and none of the programs that
// the config names for files, and fetches nothing.
func (t trees) git(dir string, args ...string) (string, error) {
	settings := slices.Clone(guard)
	if t.guarded {
		if err := fit(); err != nil {
			return "", err
		}
		quiet, err := silenced(dir)
		if err != nil {
			return "", err
		}
		settings = append(strict(), quiet...)
	}
	cmd := exec.Command("git", slices.Concat([]string{"-C", dir}, flags(settings...), args)...)
	if t.guarded {
		cmd.Env = append(withoutGit(), "GIT_TERMINAL_PROMPT=0", noFetch, "GIT_CEILING_DIRECTORIES="+filepath.Dir(filepath.Clean(dir)))
	}
	return output(cmd, args[0])
}

func git(dir string, args ...string) (string, error) { return trees{}.git(dir, args...) }

// output returns what a git command prints, or an error that begins with its name.
func output(cmd *exec.Cmd, name string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if name == "merge-tree" && exitedWith(err, 1) && stderr.Len() == 0 {
			return "", &conflicted{out: stdout.String(), err: err}
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" && errors.As(err, &exit) {
			return "", fmt.Errorf("git %s: %s", name, msg)
		}
		return "", fmt.Errorf("git %s: %w", name, err)
	}
	return stdout.String(), nil
}

// Undo removes a worktree that Ensure made, and its branch if that was new too. One
// that was there before is left alone, and so is work in it that is not committed.
func Undo(from, branch string, made Result) error { return trees{}.undo(from, branch, made) }

// UndoGuarded is Undo for what EnsureGuarded made.
func UndoGuarded(from, branch string, made Result) error {
	return trees{guarded: true}.undo(from, branch, made)
}

func (t trees) undo(from, branch string, made Result) error {
	git := t.git
	if !made.Created {
		return nil
	}
	if _, err := os.Stat(made.Path); err == nil {
		if _, err := git(from, "worktree", "remove", made.Path); err != nil {
			return err
		}
		// Only goes if nothing else is in it.
		_ = os.Remove(filepath.Dir(made.Path))
	}
	if !made.NewBranch {
		return nil
	}
	if _, err := git(from, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return nil
	}
	_, err := git(from, "branch", "--quiet", "-d", branch)
	return err
}
