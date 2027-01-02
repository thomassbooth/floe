package worktree

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// snapshot is all that is below a folder: each path with what kind it is and what it holds.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		what := d.Type().String()
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			what, _ = os.Readlink(path)
		case d.Type().IsRegular():
			text, _ := os.ReadFile(path)
			what = fmt.Sprintf("%x", sha256.Sum256(text))
		}
		fmt.Fprintln(&all, rel, what)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return all.String()
}

// elsewhere makes another repository of the user's, which no sandbox was let into.
func elsewhere(t *testing.T) string {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	for _, dir := range []string{other, filepath.Join(other, ".git-worktrees")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	run(t, other, "init", "-q")
	write(t, other, "diary", "mine\n")
	commit(t, other, "mine")
	for _, dir := range []string{"worktrees", "refs/heads/team"} {
		if err := os.MkdirAll(filepath.Join(other, ".git", dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return other
}

// linkTo puts a link to a folder of another repository in the place of one in this one's
// folder of git's, as a sandbox that can write there may.
func linkTo(t *testing.T, dir, other, spot string) {
	t.Helper()
	at := filepath.Join(dir, ".git", spot)
	if err := os.RemoveAll(at); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, ".git", spot), at); err != nil {
		t.Fatal(err)
	}
}

// The sandbox can write in its repository's folder of git's, also a link in the place of
// the folder of worktrees or of branches, which would have floe make them in another
// repository of the user's.
func TestFloeWritesThroughNoLinkInTheRepositoryOfASandbox(t *testing.T) {
	t.Parallel()
	for _, spot := range []string{"worktrees", "refs", "refs/heads", "refs/heads/team"} {
		t.Run(spot, func(t *testing.T) {
			t.Parallel()
			dir, _ := project(t)
			other := elsewhere(t)
			// At a commit and on no branch, so that git there needs none of the other's.
			run(t, dir, "checkout", "-q", "--detach")
			before := snapshot(t, other)
			linkTo(t, dir, other, spot)
			made, err := EnsureGuarded(plainly, dir, "team/side")
			if err == nil {
				t.Errorf("floe made %+v through the link", made)
			}
			if after := snapshot(t, other); after != before {
				t.Errorf("the other repository changed, after %v:\n%s\nwas:\n%s", err, after, before)
			}
			if _, err := os.Lstat(Dir(dir, "team/side")); err == nil {
				t.Error("a worktree is left of what failed")
			}
		})
	}
}

// Nor does it take a branch away through a link that came since it made the branch.
func TestFloeRemovesNoBranchThroughALinkInTheRepositoryOfASandbox(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	other := elsewhere(t)
	made, err := EnsureGuarded(plainly, dir, "team/side")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, ".git", "refs", "heads", "team", "side"), []byte(base+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, other)
	linkTo(t, dir, other, "refs/heads/team")
	_ = UndoGuarded(plainly, dir, "team/side", made)
	if after := snapshot(t, other); after != before {
		t.Errorf("the other repository changed:\n%s\nwas:\n%s", after, before)
	}
}

// vouching answers as the program for sandboxes does: for the root of the project and the
// worktrees of its repository, and for no folder below it, whatever that holds.
func vouching(root string) Ask {
	return func(dir string) (Held, error) {
		if real, err := filepath.EvalSymlinks(dir); err != nil || real != root && !strings.HasPrefix(real, root+"-worktrees/") {
			return Held{}, fmt.Errorf("%s gets no worktree in a sandbox: %v", dir, err)
		}
		return plainly(dir)
	}
}

// Whatever a sandbox lays out below its project and in its repository's folder of git's,
// be it .git files, links or commondir files that lead to another repository: floe, asked for
// a worktree, a reviewer's checkout, what changed and to undo it, in any folder of the
// project, writes nothing in the other repository or beside it.
func TestPropertyFloeWritesNothingOutsideTheRepositoryThatIsHeldForASandbox(t *testing.T) {
	t.Parallel()
	const trials = 24
	for seed := range uint64(trials) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewPCG(seed, 7))
			dir, _ := project(t)
			other := elsewhere(t)
			git := filepath.Join(other, ".git")
			run(t, dir, "checkout", "-q", "--detach")
			var laid []string
			folders := []string{dir}
			for _, lay := range []struct {
				name string
				do   func()
			}{
				{"a .git file below", func() {
					write(t, dir, "below/file/.git", "gitdir: "+git+"\n")
					folders = append(folders, filepath.Join(dir, "below/file"))
				}},
				{"a link as .git below", func() {
					write(t, dir, "below/link/x", "")
					if err := os.Symlink(git, filepath.Join(dir, "below/link/.git")); err != nil {
						t.Fatal(err)
					}
					folders = append(folders, filepath.Join(dir, "below/link"))
				}},
				{"a commondir below", func() {
					write(t, dir, "below/common/.git/HEAD", "ref: refs/heads/main\n")
					write(t, dir, "below/common/.git/commondir", git+"\n")
					folders = append(folders, filepath.Join(dir, "below/common"))
				}},
				{"a link to the other folder", func() {
					if err := os.Symlink(other, filepath.Join(dir, "lib")); err != nil {
						t.Fatal(err)
					}
					folders = append(folders, filepath.Join(dir, "lib"))
				}},
				{"a commondir in its own", func() { write(t, dir, ".git/commondir", git+"\n") }},
				{"worktrees a link", func() { linkTo(t, dir, other, "worktrees") }},
				{"branches a link", func() { linkTo(t, dir, other, "refs/heads") }},
				{"a folder of branches a link", func() { linkTo(t, dir, other, "refs/heads/team") }},
			} {
				if r.IntN(3) == 0 {
					lay.do()
					laid = append(laid, lay.name)
				}
			}
			before := snapshot(t, filepath.Dir(other))
			g := NewGit(t.TempDir(), vouching(dir))
			defer g.Close()
			for step := range 6 {
				in := folders[r.IntN(len(folders))]
				branch := []string{"side", "team/side"}[r.IntN(2)]
				switch r.IntN(4) {
				case 0:
					if made, err := EnsureGuarded(vouching(dir), in, branch); err == nil && r.IntN(2) == 0 {
						_ = UndoGuarded(vouching(dir), in, branch, made)
					}
				case 1:
					g.Start(domain.TreeRequest{ID: domain.CheckID(step + 1), Kind: domain.TreeScratch, Dir: in, Repo: in, Sandbox: true})
					take(t, g)
				case 2:
					_, _ = List(forSandbox(context.Background(), vouching(dir)), in, dir, "")
				case 3:
					_ = UndoGuarded(vouching(dir), in, branch, Result{Path: Dir(dir, branch), Created: true, NewBranch: true})
				}
			}
			if after := snapshot(t, filepath.Dir(other)); after != before {
				t.Errorf("with %q, the other repository changed:\n%s\nwas:\n%s", laid, after, before)
			}
		})
	}
}

// git worktree prune empties the folder that a link among a repository's worktrees leads
// to. floe has git prune after it removed a worktree, and for a sandbox not past a link.
func TestFloePrunesNoWorktreesPastALinkForASandbox(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	made, err := EnsureGuarded(plainly, dir, "side")
	if err != nil {
		t.Fatal(err)
	}
	away := filepath.Join(t.TempDir(), "away")
	write(t, away, "gitdir", "/no/such/folder/.git\n")
	write(t, away, "diary", "mine\n")
	if err := os.Symlink(away, filepath.Join(dir, ".git", "worktrees", "stale")); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, away)
	if err := UndoGuarded(plainly, dir, "side", made); err != nil {
		t.Logf("undoing it: %v", err)
	}
	if after := snapshot(t, away); after != before {
		t.Errorf("the folder that the link leads to has\n%s\nand had\n%s", after, before)
	}
}
