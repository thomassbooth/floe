package worktree

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// A git that changes a repository, be it a branch, a worktree or an index, runs the hooks
// for that, and since 2.54 also those that the config names, which no setting of floe's
// switches off. So for a sandbox floe has no git write into the repository. What a
// worktree is there, as gitrepository-layout(5) describes it, floe writes itself: a folder
// in the repository's worktrees with three small files, and a .git file in the worktree.
// The files and the index come from a repository of floe's own, see own, and a new branch is
// one file. Git is only asked, by commands that runsNothing allows.

// planted is a worktree in the making.
type planted struct {
	// from is a checkout of the repository, common its folder of git's, path the worktree.
	from, common, path string
	// admin is the folder that the repository keeps for the worktree, once it is made.
	admin string
	// made says that path was not there before.
	made bool
}

// plant makes a worktree in path of the repository that from is a checkout of, with the
// files of a commit. head is what the worktree is at: that commit, or "ref: " and the full
// name of a branch that is at it. If it fails, nothing of the worktree is left.
func plant(ctx context.Context, from, path, head, commit string) error {
	if !commitID.MatchString(commit) {
		return fmt.Errorf("%q is not the full name of a commit", commit)
	}
	real := trees{guarded: true}
	var told [4]string
	for i, args := range [][]string{
		{"rev-parse", "--path-format=absolute", "--git-common-dir"},
		{"rev-parse", "--show-ref-format"},
		{"rev-parse", "--show-object-format"},
		{"rev-parse", "--path-format=absolute", "--git-path", "objects"},
	} {
		out, err := real.git(from, args...)
		if err != nil {
			return err
		}
		told[i] = strings.TrimSuffix(out, "\n")
	}
	common, refs, format, objects := told[0], told[1], told[2], told[3]
	if err := asFiles(from, refs); err != nil {
		return err
	}
	p := &planted{from: from, common: common, path: path}
	err := p.register(head)
	if err == nil {
		err = p.fill(ctx, format, objects, commit)
	}
	if err != nil {
		p.remove()
	}
	return err
}

// register writes what makes path a worktree of the repository, without any file of a commit.
func (p *planted) register(head string) error {
	all := filepath.Join(p.common, "worktrees")
	if info, err := os.Lstat(all); err == nil && !info.IsDir() {
		return fmt.Errorf("%s is no folder", all)
	}
	if err := os.MkdirAll(all, 0o755); err != nil {
		return err
	}
	// Git names it after the folder too, with a number if that is taken.
	name := filepath.Base(p.path)
	for n := 0; ; n++ {
		admin := filepath.Join(all, name)
		if n > 0 {
			admin += strconv.Itoa(n)
		}
		err := os.Mkdir(admin, 0o755)
		if err == nil {
			p.admin = admin
			break
		}
		if !errors.Is(err, fs.ErrExist) || n > 1000 {
			return err
		}
	}
	for name, text := range map[string]string{"gitdir": filepath.Join(p.path, ".git"), "commondir": "../..", "HEAD": head} {
		if err := writeNew(filepath.Join(p.admin, name), []byte(text+"\n")); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(p.path, 0o755); err == nil {
		p.made = true
	} else if !errors.Is(err, fs.ErrExist) {
		return err
	}
	return writeNew(filepath.Join(p.path, ".git"), []byte("gitdir: "+p.admin+"\n"))
}

// fill writes the files of a commit into the worktree and gives it the index of them.
func (p *planted) fill(ctx context.Context, format, objects, commit string) error {
	o, err := newOwn(ctx, format, objects)
	if err != nil {
		return err
	}
	defer o.close()
	if _, err := o.git(ctx, []string{"GIT_WORK_TREE=" + p.path}, "read-tree", "--reset", "-u", commit); err != nil {
		return err
	}
	index, err := os.ReadFile(filepath.Join(o.dir, ".git", "index"))
	if err != nil {
		return err
	}
	return writeNew(filepath.Join(p.admin, "index"), index)
}

// remove takes back what register and fill made.
func (p *planted) remove() {
	if p.made {
		_ = removeAll(p.path)
	} else {
		_ = os.Remove(filepath.Join(p.path, ".git"))
	}
	if p.admin != "" {
		_ = os.RemoveAll(p.admin)
	}
}

// asFiles refuses a repository that keeps its branches in another way than as files, by
// what git said of it: there floe can write neither a branch nor where a worktree is at.
func asFiles(from, refs string) error {
	if refs = strings.TrimSpace(refs); refs != "files" {
		return fmt.Errorf("the repository in %s keeps its branches as %s, which floe cannot make a worktree of for a sandbox", from, refs)
	}
	return nil
}

// writeNew writes a file that is not there yet, and follows no link in its place.
func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// branchFile is where a repository with plain files for its branches keeps one.
func branchFile(common, branch string) string {
	return filepath.Join(common, "refs", "heads", filepath.FromSlash(branch))
}

// newBranch makes a branch at a commit, which is one file. Git has to have found the name
// good and free. A name that is another's with more or less to it cannot be had beside it.
func newBranch(from, branch, commit string) error {
	real := trees{guarded: true}
	common, err := real.git(from, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	refs, err := real.git(from, "rev-parse", "--show-ref-format")
	if err == nil {
		err = asFiles(from, refs)
	}
	if err != nil {
		return err
	}
	taken := fmt.Errorf("git has a branch whose name begins or goes on as %s does, so there can be none of that name", branch)
	if below, err := real.git(from, "for-each-ref", "--count=1", "refs/heads/"+branch+"/"); err != nil || below != "" {
		return cmp.Or(err, taken)
	}
	for at := strings.LastIndex(branch, "/"); at > 0; at = strings.LastIndex(branch[:at], "/") {
		if _, err := real.git(from, "show-ref", "--verify", "--quiet", "refs/heads/"+branch[:at]); err == nil {
			return taken
		}
	}
	file := branchFile(strings.TrimSuffix(common, "\n"), branch)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return writeNew(file, []byte(commit+"\n"))
}

// dropBranch removes a branch that newBranch made, if all that it has is in what from is at,
// as git branch -d would. One that git has since packed with others stays, and it says so.
func dropBranch(from, branch string) error {
	real := trees{guarded: true}
	if _, err := real.git(from, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return nil
	}
	common, err := real.git(from, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	if _, err := real.git(from, "merge-base", "--is-ancestor", "refs/heads/"+branch, "HEAD"); err != nil {
		return fmt.Errorf("the branch %s has commits that are not in what %s is at, so it stays", branch, from)
	}
	file := branchFile(strings.TrimSuffix(common, "\n"), branch)
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if _, err := real.git(from, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		return fmt.Errorf("the branch %s stays, as git keeps it in a file with others: remove it with git branch -d %s", branch, branch)
	}
	// Folders of a name with a slash go if nothing else is in them.
	for dir := filepath.Dir(file); dir != branchFile(strings.TrimSuffix(common, "\n"), "."); dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil {
			break
		}
	}
	return nil
}
