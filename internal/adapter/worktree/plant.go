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
//
// Which repository that is floe never finds out itself: see Held.

// gitFolder is a repository's folder of git's, to write into without following a link: a
// sandbox can have put one at any step below it, and a file made through it would be made
// in another folder.
type gitFolder struct {
	// above is the folder that holds it, which nothing gets out of, and name its name there.
	above *os.Root
	name  string
}

func openGitFolder(common string) (*gitFolder, error) {
	above, err := os.OpenRoot(filepath.Dir(common))
	if err != nil {
		return nil, err
	}
	g := &gitFolder{above: above, name: filepath.Base(common)}
	if err := g.folder("", false); err != nil {
		above.Close()
		return nil, err
	}
	return g, nil
}

func (g *gitFolder) close() { _ = g.above.Close() }

func (g *gitFolder) at(rel string) string { return filepath.Join(g.name, rel) }

// folder sees that every step down to a folder in it is a folder and no link, and makes
// those that are missing if it is told to.
func (g *gitFolder) folder(rel string, make bool) error {
	at := ""
	for _, step := range strings.Split(filepath.ToSlash(g.at(rel)), "/") {
		at = filepath.Join(at, step)
		info, err := g.above.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) && make {
			if err = g.above.Mkdir(at, 0o755); err == nil {
				continue
			}
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%s in the repository is no folder of its own, so floe writes nothing there for a sandbox", at)
		}
	}
	return nil
}

// writeNew writes a file that is not there yet, in a folder that is one at every step.
func (g *gitFolder) writeNew(rel string, data []byte) error {
	if err := g.folder(filepath.Dir(rel), true); err != nil {
		return err
	}
	f, err := g.above.OpenFile(g.at(rel), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// prunable says why git is not to prune the worktrees of a repository for a sandbox, if so:
// it empties what a link among them leads to, which can be a folder of another repository.
func prunable(common string) error {
	g, err := openGitFolder(common)
	if err != nil {
		return err
	}
	defer g.close()
	if err := g.folder("worktrees", false); err != nil {
		return err
	}
	entries, err := fs.ReadDir(g.above.FS(), filepath.ToSlash(g.at("worktrees")))
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			return fmt.Errorf("%s among the repository's worktrees is no folder of its own, so floe has git prune none of them for a sandbox", e.Name())
		}
	}
	return nil
}

// planted is a worktree in the making.
type planted struct {
	git *gitFolder
	// common is the repository's folder of git's and path the worktree.
	common, path string
	// admin is the folder that the repository keeps for the worktree, once it is made, as
	// a path in the folder of git's.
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
	h, err := heldNow(ctx, from)
	if err != nil {
		return err
	}
	real := trees{ctx: ctx}
	var told [2]string
	for i, what := range []string{"--show-ref-format", "--show-object-format"} {
		out, err := real.git(from, "rev-parse", what)
		if err != nil {
			return err
		}
		told[i] = strings.TrimSuffix(out, "\n")
	}
	if err := asFiles(from, told[0]); err != nil {
		return err
	}
	g, err := openGitFolder(h.Common)
	if err != nil {
		return err
	}
	defer g.close()
	p := &planted{git: g, common: h.Common, path: path}
	err = p.register(head)
	if err == nil {
		err = p.fill(ctx, told[1], filepath.Join(h.Common, "objects"), commit)
	}
	if err != nil {
		p.remove()
	}
	return err
}

// register writes what makes path a worktree of the repository, without any file of a commit.
func (p *planted) register(head string) error {
	if err := p.git.folder("worktrees", true); err != nil {
		return err
	}
	// Git names it after the folder too, with a number if that is taken.
	name := filepath.Base(p.path)
	for n := 0; ; n++ {
		admin := filepath.Join("worktrees", name)
		if n > 0 {
			admin += strconv.Itoa(n)
		}
		err := p.git.above.Mkdir(p.git.at(admin), 0o755)
		if err == nil {
			p.admin = admin
			break
		}
		if !errors.Is(err, fs.ErrExist) || n > 1000 {
			return err
		}
	}
	for name, text := range map[string]string{"gitdir": filepath.Join(p.path, ".git"), "commondir": "../..", "HEAD": head} {
		if err := p.git.writeNew(filepath.Join(p.admin, name), []byte(text+"\n")); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(p.path, 0o755); err == nil {
		p.made = true
	} else if info, lerr := os.Lstat(p.path); lerr != nil || !info.IsDir() {
		return err
	}
	return writeNew(filepath.Join(p.path, ".git"), []byte("gitdir: "+filepath.Join(p.common, p.admin)+"\n"))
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
	return p.git.writeNew(filepath.Join(p.admin, "index"), index)
}

// remove takes back what register and fill made.
func (p *planted) remove() {
	if p.made {
		_ = removeAll(p.path)
	} else {
		_ = os.Remove(filepath.Join(p.path, ".git"))
	}
	if p.admin != "" {
		_ = p.git.above.RemoveAll(p.git.at(p.admin))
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

// branchFile is where a repository with plain files for its branches keeps one, in its
// folder of git's.
func branchFile(branch string) string {
	return filepath.Join("refs", "heads", filepath.FromSlash(branch))
}

// newBranch makes a branch at a commit, which is one file. Git has to have found the name
// good and free. A name that is another's with more or less to it cannot be had beside it.
func newBranch(ctx context.Context, from, branch, commit string) error {
	h, err := heldNow(ctx, from)
	if err != nil {
		return err
	}
	real := trees{ctx: ctx}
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
	g, err := openGitFolder(h.Common)
	if err != nil {
		return err
	}
	defer g.close()
	return g.writeNew(branchFile(branch), []byte(commit+"\n"))
}

// dropBranch removes a branch that newBranch made, if all that it has is in what from is at,
// as git branch -d would. One that git has since packed with others stays, and it says so.
func dropBranch(ctx context.Context, from, branch string) error {
	real := trees{ctx: ctx}
	if _, err := real.git(from, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return nil
	}
	h, err := heldNow(ctx, from)
	if err != nil {
		return err
	}
	if _, err := real.git(from, "merge-base", "--is-ancestor", "refs/heads/"+branch, "HEAD"); err != nil {
		return fmt.Errorf("the branch %s has commits that are not in what %s is at, so it stays", branch, from)
	}
	g, err := openGitFolder(h.Common)
	if err != nil {
		return err
	}
	defer g.close()
	file := branchFile(branch)
	if err := g.folder(filepath.Dir(file), false); err != nil {
		return err
	}
	if err := g.above.Remove(g.at(file)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if _, err := real.git(from, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		return fmt.Errorf("the branch %s stays, as git keeps it in a file with others: remove it with git branch -d %s", branch, branch)
	}
	// Folders of a name with a slash go if nothing else is in them.
	for dir := filepath.Dir(file); dir != branchFile("."); dir = filepath.Dir(dir) {
		if g.above.Remove(g.at(dir)) != nil {
			break
		}
	}
	return nil
}
