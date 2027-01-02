// Package worktree finds or makes the git worktree an agent works in, so
// several agents can share a repository, each on its own branch.
//
// Worktrees go in <repo>-worktrees/<branch> beside the repository, not
// inside it, so its tools, searches and file watchers never wander into
// other checkouts and no .gitignore needs to know about them.
package worktree

import (
	"bytes"
	"cmp"
	"context"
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
func EnsureGuarded(ask Ask, from, branch string) (Result, error) {
	return trees{ctx: forSandbox(context.Background(), ask)}.ensure(from, branch)
}

// trees says how git is run to find, make and remove worktrees.
type trees struct {
	// ctx is one of forSandbox for a repository that a sandbox works in.
	ctx context.Context
}

func (t trees) guarded() bool { return t.ctx != nil && sandboxed(t.ctx) }

func (t trees) ensure(from, branch string) (Result, error) {
	git := t.git
	// For a sandbox the repository is where it is held to be, not where git lists it.
	main := ""
	if t.guarded() {
		if err := fit(); err != nil {
			return Result{}, err
		}
		h, err := held(t.ctx, from)
		if err != nil {
			return Result{}, err
		}
		main = filepath.Dir(h.Common)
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
	main = cmp.Or(main, list[0].Path)
	for i, e := range list {
		if e.Branch != branch {
			continue
		}
		if t.guarded() && i > 0 && filepath.Clean(e.Path) != Dir(main, branch) {
			return Result{}, fmt.Errorf("branch %s is checked out in %s, which is not where floe keeps the worktrees of %s: pick another branch", branch, e.Path, list[0].Path)
		}
		// The main worktree need not hold a .git, but the others must.
		if _, err := os.Stat(filepath.Join(e.Path, ".git")); i > 0 && errors.Is(err, fs.ErrNotExist) {
			// Git keeps a deleted worktree listed. Forcing it once still
			// refuses a locked one, which may be on a disk not mounted.
			var err error
			if t.guarded() {
				if _, err = git(from, "worktree", "prune"); err == nil {
					err = plantBranch(t.ctx, from, e.Path, branch, false)
				}
			} else {
				err = t.add(from, "--quiet", "--force", e.Path, branch)
			}
			return Result{Path: e.Path, Created: err == nil}, err
		}
		return Result{Path: e.Path}, nil
	}
	path := Dir(main, branch)
	if _, err := os.Stat(path); err == nil {
		return Result{}, fmt.Errorf("%s already exists but is not a worktree of branch %s; move it away or pick another branch", path, branch)
	}
	// If git fails, what is there may be another's, who was quicker.
	res := Result{Path: path}
	_, err = git(from, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	fresh := err != nil
	switch {
	case t.guarded():
		err = plantBranch(t.ctx, from, path, branch, fresh)
	case fresh:
		err = t.add(from, "-b", branch, path)
	default:
		err = t.add(from, path, branch)
	}
	res.Created, res.NewBranch = err == nil, err == nil && fresh
	return res, err
}

// add makes a worktree in path with the arguments of git worktree add.
func (t trees) add(from string, args ...string) error {
	_, err := t.git(from, append([]string{"worktree", "add"}, args...)...)
	return err
}

// plantBranch is add for a sandbox, by plant: a worktree in path at a branch, which is made
// at the commit that from is at if it is new.
func plantBranch(ctx context.Context, from, path, branch string, fresh bool) error {
	real := trees{ctx: ctx}
	at := "refs/heads/" + branch
	if fresh {
		at = "HEAD"
	}
	commit, err := real.git(from, "rev-parse", "--verify", at+"^{commit}")
	if err != nil {
		return err
	}
	commit = strings.TrimSpace(commit)
	if fresh {
		if err := newBranch(ctx, from, branch, commit); err != nil {
			return err
		}
	}
	err = plant(ctx, from, path, "ref: refs/heads/"+branch, commit)
	if err != nil && fresh {
		_ = dropBranch(ctx, from, branch)
	}
	return err
}

// forget removes the folder of a worktree and has its repository forget it.
func (t trees) forget(from, path string) {
	if removeAll(path) == nil {
		_, _ = t.git(from, "worktree", "prune")
		// Only goes if nothing else is in it.
		_ = os.Remove(filepath.Dir(path))
	}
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
// For a repository that a sandbox works in it runs no hook and fetches nothing. It is to be
// given nothing there that reads a file's contents for git: see own.
func (t trees) git(dir string, args ...string) (string, error) {
	if !t.guarded() {
		return output(exec.Command("git", slices.Concat([]string{"-C", dir}, flags(guard...), args)...), args[0])
	}
	if err := fit(); err != nil {
		return "", err
	}
	if err := runsNothing(args); err != nil {
		return "", err
	}
	h, err := held(t.ctx, dir)
	if err != nil {
		return "", err
	}
	if len(args) > 1 && args[0] == "worktree" && args[1] == "prune" {
		// The one git that changes the repository for a sandbox: not through a link.
		g, err := openGitFolder(h.Common)
		if err != nil {
			return "", err
		}
		err = g.folder("worktrees", false)
		g.close()
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		} else if err != nil {
			return "", err
		}
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = h.Root
	cmd.Env = append(withoutGit(), "GIT_TERMINAL_PROMPT=0", noFetch)
	cmd.Env = append(cmd.Env, counted(strict()...)...)
	cmd.Env = append(cmd.Env, h.env()...)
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
func UndoGuarded(ask Ask, from, branch string, made Result) error {
	return trees{ctx: forSandbox(context.Background(), ask)}.undo(from, branch, made)
}

func (t trees) undo(from, branch string, made Result) error {
	git := t.git
	if !made.Created {
		return nil
	}
	if _, err := os.Stat(made.Path); err == nil && t.guarded() {
		// git would look through the files for changes, with the programs that the config
		// names for them. floe looks itself.
		l, err := List(t.ctx, made.Path, from, "")
		if err != nil {
			return err
		}
		if len(l.Paths) > 0 {
			return fmt.Errorf("the worktree %s has changes that are not committed, so it stays", made.Path)
		}
		t.forget(from, made.Path)
	} else if err == nil {
		if _, err := git(from, "worktree", "remove", made.Path); err != nil {
			return err
		}
		// Only goes if nothing else is in it.
		_ = os.Remove(filepath.Dir(made.Path))
	}
	if !made.NewBranch {
		return nil
	}
	if t.guarded() {
		return dropBranch(t.ctx, from, branch)
	}
	if _, err := git(from, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return nil
	}
	_, err := git(from, "branch", "--quiet", "-d", branch)
	return err
}
