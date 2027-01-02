package worktree

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// commitID is what git calls a commit in full, by either of its hashes.
var commitID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// scratches is the folder with floe's own checkouts, one folder for each run of floe and
// in it one for each checkout. What an earlier run left goes when the next begins.
type scratches struct {
	root, run string
	// trees are the checkouts that are worktrees of a repository, with the folder that
	// they were made from, so that git there forgets them once they are removed.
	trees *sync.Map
	// ask is how git gets to a repository for a sandbox.
	ask Ask
}

func newScratches(root string) scratches {
	if root == "" {
		return scratches{}
	}
	// With its links followed, as a sandbox goes by the real path of a folder, and so does
	// whoever asks whether a checkout is in the project that it is run for.
	if err := os.MkdirAll(root, 0o700); err == nil {
		if real, err := filepath.EvalSymlinks(root); err == nil {
			root = real
		}
	}
	return scratches{root: root, run: filepath.Join(root, strconv.FormatInt(time.Now().UnixNano(), 36)+"-"+strconv.Itoa(os.Getpid())), trees: new(sync.Map)}
}

// sweep removes the checkouts of earlier runs, whose reviews ended with those.
func (s scratches) sweep() {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return
	}
	for _, e := range entries {
		if dir := filepath.Join(s.root, e.Name()); dir != s.run {
			_ = removeAll(dir)
		}
	}
}

// holds reports whether dir is a checkout of this run, and so floe's to remove.
func (s scratches) holds(dir string) bool {
	return s.run != "" && filepath.Dir(dir) == s.run
}

// scratch makes a checkout of a commit of the repository that the checkout in r.Dir
// belongs to, in a new folder, and says what List does of r.Dir. The new one is a
// repository of its own, with no branch or setting of the other: it only reads that
// one's objects, so that git can show there what changed, and whoever works in it can
// move no branch and write no file of the other by working there.
func (s scratches) scratch(ctx context.Context, r domain.TreeRequest) domain.TreeResult {
	out := domain.TreeResult{ID: r.ID}
	fail := func(err error) domain.TreeResult {
		out.Err, out.Scratch = err.Error(), ""
		return out
	}
	if s.run == "" {
		return fail(errors.New("floe has no folder of its own for checkouts"))
	}
	c, err := at(ctx, r.Dir, r.Repo)
	if err != nil {
		return fail(err)
	}
	commit := r.Commit
	if commit == "" {
		l, err := c.list(ctx, "")
		if err != nil {
			return fail(err)
		}
		out.Head, out.Branch, out.Paths, out.Links = l.Head, l.Branch, l.Paths, l.Links
		commit = l.Head
	}
	out.Head = commit
	for _, id := range []string{commit, cmp.Or(r.Since, commit)} {
		if !commitID.MatchString(id) {
			return fail(fmt.Errorf("%q is not the full name of a commit", id))
		}
	}
	store, err := c.git(ctx, "", nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return fail(err)
	}
	format, err := c.git(ctx, "", nil, "rev-parse", "--show-object-format")
	if err != nil {
		return fail(err)
	}
	objects := filepath.Join(strings.TrimSuffix(store, "\n"), "objects")
	if strings.ContainsAny(objects, "\n\"") {
		return fail(fmt.Errorf("git cannot share the objects in %q with another repository", objects))
	}
	dir := filepath.Join(s.run, strconv.Itoa(int(r.ID)))
	if r.Into != "" {
		if dir = r.Into; !s.renews(dir) || !r.Sandbox {
			return fail(fmt.Errorf("%s is no checkout that floe made for a sandbox", dir))
		}
		if err := empty(dir); err != nil {
			return fail(err)
		}
		_, _ = (trees{ctx: ctx}).git(r.Dir, "worktree", "prune")
	} else if err := os.MkdirAll(dir, 0o700); err != nil {
		return fail(err)
	}
	changed := func() error {
		if r.Since == "" {
			return nil
		}
		diff := []string{"diff", "--name-only", "--no-renames", "--ignore-submodules=dirty", "-z", r.Since, commit}
		var names string
		if r.Sandbox {
			o, err := newOwn(ctx, strings.TrimSpace(format), objects)
			if err != nil {
				return err
			}
			defer o.close()
			names, err = o.git(ctx, nil, diff...)
			if err != nil {
				return err
			}
		} else if names, err = plainGit(ctx, dir, diff...); err != nil {
			return err
		}
		out.Changed = slices.DeleteFunc(strings.Split(names, "\x00"), func(p string) bool { return p == "" })
		return nil
	}
	made := func() error {
		if r.Sandbox {
			if err := plant(ctx, r.Dir, dir, commit, commit); err != nil {
				return err
			}
			s.trees.Store(dir, r.Dir)
			return changed()
		}
		if _, err := plainGit(ctx, dir, "init", "--quiet", "--object-format="+strings.TrimSpace(format)); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, ".git", "objects", "info", "alternates"), []byte(objects+"\n"), 0o600); err != nil {
			return err
		}
		if _, err := plainGit(ctx, dir, "-c", "advice.detachedHead=false", "checkout", "--quiet", "--detach", commit); err != nil {
			return err
		}
		return changed()
	}
	if err := made(); err != nil {
		s.remove(dir)
		return fail(err)
	}
	out.Scratch = dir
	return out
}

// renews reports whether dir is a checkout of this run that is a worktree of a repository,
// which can be made anew where it is.
func (s scratches) renews(dir string) bool {
	_, tree := s.trees.Load(dir)
	return tree && s.holds(dir)
}

// empty removes all that is in a folder and leaves the folder, which whoever is in a
// sandbox that was given it can then still get to. git is not asked: what is in there is
// the sandbox's to write, also what says which repository it is a checkout of.
func empty(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := removeAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// discard removes a checkout that scratch made, and nothing else.
func (s scratches) discard(r domain.TreeRequest) domain.TreeResult {
	out := domain.TreeResult{ID: r.ID}
	if !s.holds(r.Dir) {
		out.Err = fmt.Sprintf("%s is no checkout that floe made", r.Dir)
		return out
	}
	// A program that was at work there can still be writing as it ends.
	var err error
	for range 10 {
		if err = s.remove(r.Dir); err == nil {
			return out
		}
		time.Sleep(200 * time.Millisecond)
	}
	out.Err = err.Error()
	return out
}

// remove removes a checkout, and has the repository that it was a worktree of forget it.
func (s scratches) remove(dir string) error {
	err := removeAll(dir)
	if from, ok := s.trees.LoadAndDelete(dir); ok && err == nil {
		_, _ = (trees{ctx: forSandbox(context.Background(), s.ask)}).git(from.(string), "worktree", "prune")
	} else if ok {
		s.trees.Store(dir, from)
	}
	return err
}

// removeAll removes a folder and all in it, also what was made so that it cannot be
// written to, as the files of Go's modules are.
func removeAll(dir string) error {
	if err := os.RemoveAll(dir); err == nil {
		return nil
	}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// plainGit runs git in a folder of floe's own, with nothing of git's from the server's
// environment, no hook and guard, and without fetching what a filter such as Git LFS's would.
func plainGit(ctx context.Context, dir string, args ...string) (string, error) {
	if sandboxed(ctx) {
		return "", errors.New("floe runs this git for no sandbox: it goes by the .git that it finds")
	}
	settings := append(slices.Clone(guard), unhooked)
	env := append(withoutGit(), "GIT_TERMINAL_PROMPT=0", "GIT_LFS_SKIP_SMUDGE=1", "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir))
	cmd := exec.CommandContext(ctx, "git", append(flags(settings...), args...)...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = killGrace
	name := args[0]
	if name == "-c" && len(args) > 2 {
		name = args[2]
	}
	return output(cmd, name)
}
