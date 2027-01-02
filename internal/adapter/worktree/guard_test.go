package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// trap is a repository of an agent's own inside a checkout, as a sandbox can make one: its
// config names a program that watches files, and a folder of hooks. Git that goes into it
// runs those as whoever runs git.
type trap struct {
	// dir is the repository, and mark the file that its program makes.
	dir, mark string
}

// hooked fills a folder with hooks that leave files named after their arguments in the
// folder git runs them in, which for post-checkout is "1" and for post-index-change "0" or
// "1". They are links to touch, as a test writes no program of its own.
func hooked(t *testing.T) string {
	t.Helper()
	touch, err := exec.LookPath("touch")
	if err != nil {
		t.Skip("there is no touch to stand in for a hook")
	}
	hooks := t.TempDir()
	for _, name := range []string{"post-checkout", "post-index-change"} {
		if err := os.Symlink(touch, filepath.Join(hooks, name)); err != nil {
			t.Fatal(err)
		}
	}
	return hooks
}

// trapped puts a trap in the folder lib of a checkout and stages it there with git add, so
// that the checkout's index names it as a repository inside.
func trapped(t *testing.T, dir string) trap {
	t.Helper()
	in := trap{dir: filepath.Join(dir, "lib"), mark: filepath.Join(t.TempDir(), "ran")}
	hooks := hooked(t)
	run(t, dir, "init", "-q", "-b", "main", in.dir)
	write(t, in.dir, "lib.go", "package lib\n")
	commit(t, in.dir, "a library")
	run(t, in.dir, "config", "core.fsmonitor", "touch '"+in.mark+"'; :")
	run(t, in.dir, "config", "core.hooksPath", hooks)
	run(t, dir, "add", "lib")
	in.forget(t)
	return in
}

// forget removes what setting the trap up left behind.
func (in trap) forget(t *testing.T) {
	t.Helper()
	for _, left := range in.left() {
		if err := os.Remove(left); err != nil {
			t.Fatal(err)
		}
	}
}

// left are the files that the trap's programs made.
func (in trap) left() []string {
	var out []string
	for _, file := range []string{in.mark, filepath.Join(in.dir, "0"), filepath.Join(in.dir, "1")} {
		if _, err := os.Lstat(file); err == nil {
			out = append(out, file)
		}
	}
	return out
}

// quiet fails the test if the trap ran since it was set or last forgotten.
func (in trap) quiet(t *testing.T, during string) {
	t.Helper()
	if left := in.left(); len(left) > 0 {
		t.Errorf("%s ran what the repository inside names: it left %q", during, left)
		in.forget(t)
	}
}

func TestTheTrapRunsForGitAsAnyoneTypesIt(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	in := trapped(t, dir)
	run(t, dir, "status")
	if len(in.left()) == 0 {
		t.Fatal("a plain git status did not run the program of the repository inside, so the tests beside this one show nothing")
	}
}

func TestNoGitThatFloeRunsGoesIntoARepositoryInside(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	runners := map[string]func(dir string, args ...string) (string, error){
		"for a worktree":           trees{}.git,
		"for a sandbox's worktree": trees{ctx: forSandbox(context.Background(), plainly)}.git,
		"for what a task changed": func(dir string, args ...string) (string, error) {
			return checkout{root: dir}.git(ctx, "", nil, args...)
		},
		"in a checkout of its own": func(dir string, args ...string) (string, error) { return plainGit(ctx, dir, args...) },
	}
	for name, git := range runners {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, _ := project(t)
			in := trapped(t, dir)
			// The commands that go into a repository inside when anyone types them.
			for _, args := range [][]string{{"status"}, {"diff", "--name-only"}, {"diff", "--name-only", "HEAD"}} {
				// For a sandbox floe's git does not look through files at all.
				if _, err := git(dir, args...); (err != nil) != strings.Contains(name, "sandbox") {
					t.Fatal(err)
				}
				in.quiet(t, "git "+strings.Join(args, " "))
			}
		})
	}
}

func TestFindingAndMakingAWorktreeRunsNothingOfARepositoryInside(t *testing.T) {
	t.Parallel()
	for name, guarded := range map[string]bool{"as the user's own": false, "for a sandbox": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			make, undo := Ensure, Undo
			if guarded {
				make = func(from, branch string) (Result, error) { return EnsureGuarded(plainly, from, branch) }
				undo = func(from, branch string, made Result) error { return UndoGuarded(plainly, from, branch, made) }
			}
			dir, _ := project(t)
			in := trapped(t, dir)
			commit(t, dir, "with the library")
			in.forget(t)

			if got := Root(dir); got != dir {
				t.Fatalf("the root is %q", got)
			}
			in.quiet(t, "finding the root")
			if !Inside(dir) {
				t.Fatal("the checkout is taken for none")
			}
			in.quiet(t, "asking whether it is a checkout")

			made, err := make(dir, "feature")
			if err != nil || !made.Created || !made.NewBranch {
				t.Fatalf("got %+v, %v", made, err)
			}
			in.quiet(t, "making a worktree on a new branch")
			if again, err := make(dir, "feature"); err != nil || again.Path != made.Path || again.Created {
				t.Fatalf("got %+v, %v", again, err)
			}
			in.quiet(t, "finding the worktree of a branch")

			// A worktree that was deleted by hand is made again.
			if err := os.RemoveAll(made.Path); err != nil {
				t.Fatal(err)
			}
			if again, err := make(dir, "feature"); err != nil || !again.Created {
				t.Fatalf("got %+v, %v", again, err)
			}
			in.quiet(t, "making a deleted worktree again")

			run(t, dir, "branch", "-q", "there")
			there, err := make(dir, "there")
			if err != nil || !there.Created || there.NewBranch {
				t.Fatalf("got %+v, %v", there, err)
			}
			in.quiet(t, "making a worktree of a branch that is there")

			if err := undo(dir, "there", there); err != nil {
				t.Fatal(err)
			}
			if err := undo(dir, "feature", made); err != nil {
				t.Fatal(err)
			}
			in.quiet(t, "removing the worktrees and the new branch")
			if _, err := os.Stat(made.Path); err == nil {
				t.Error("the worktree is still there")
			}
		})
	}
}

// A repository inside the worktree itself, which its agent made there, and not only in
// the repository that the worktree is of.
func TestRemovingAWorktreeRunsNothingOfARepositoryInsideIt(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	made, err := EnsureGuarded(plainly, dir, "feature")
	if err != nil {
		t.Fatal(err)
	}
	in := trapped(t, made.Path)
	// Git refuses to remove a worktree with a repository inside, which is all the same here.
	_ = UndoGuarded(plainly, dir, "feature", made)
	in.quiet(t, "removing a worktree")
	if _, err := EnsureGuarded(plainly, dir, "feature"); err != nil {
		t.Fatal(err)
	}
	in.quiet(t, "finding a worktree")
}

func TestAWorktreeForASandboxRunsNoHookOfItsRepository(t *testing.T) {
	t.Parallel()
	for name, guarded := range map[string]bool{"the user's own runs it": false, "for a sandbox": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, _ := project(t)
			run(t, dir, "config", "core.hooksPath", hooked(t))
			make := Ensure
			if guarded {
				make = func(from, branch string) (Result, error) { return EnsureGuarded(plainly, from, branch) }
			}
			made, err := make(dir, "feature")
			if err != nil {
				t.Fatal(err)
			}
			// The hook after a checkout leaves "1" where git ran it.
			_, err = os.Lstat(filepath.Join(made.Path, "1"))
			if ran := err == nil; ran == guarded {
				t.Errorf("the hook ran: %v", ran)
			}
		})
	}
}

func TestAWorktreeForASandboxIsOnlyWhereFloePutsThem(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	if _, err := EnsureGuarded(plainly, filepath.Join(dir, "api"), "feature"); err == nil || !strings.Contains(err.Error(), "not the root") {
		t.Errorf("a folder inside a checkout: %v", err)
	}
	// The list of worktrees is in the repository, which the sandbox writes.
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	run(t, dir, "worktree", "add", "-q", "-b", "away", elsewhere)
	if got, err := EnsureGuarded(plainly, dir, "away"); err == nil || !strings.Contains(err.Error(), "not where floe keeps") {
		t.Errorf("got %+v, %v", got, err)
	}
	if got, err := Ensure(dir, "away"); err != nil || got.Path == "" {
		t.Errorf("the user's own: %+v, %v", got, err)
	}
	// The repository's own branch is its main worktree, and one that floe made is found.
	if got, err := EnsureGuarded(plainly, dir, "main"); err != nil || got.Path != dir {
		t.Errorf("got %+v, %v", got, err)
	}
	made, err := EnsureGuarded(plainly, dir, "feature")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := EnsureGuarded(plainly, made.Path, "feature"); err != nil || got.Path != made.Path || got.Created {
		t.Errorf("from the worktree: %+v, %v", got, err)
	}
}

// All that the server asks of git about a task's worktree, with a repository inside that
// the base commit names too, so that floe lists what changed in it as well.
func TestWhatFloeAsksOfATasksWorktreeRunsNothingOfARepositoryInside(t *testing.T) {
	t.Parallel()
	dir, first := project(t)
	in := trapped(t, dir)
	base := commit(t, dir, "with the library")
	in.forget(t)
	write(t, dir, "api/export.go", "package api // more\n")
	write(t, in.dir, "lib.go", "package lib // more\n")
	second := commit(t, dir, "more")
	in.forget(t)
	write(t, dir, "notes.txt", "loose\n")

	g := NewGit(t.TempDir(), plainly)
	defer g.Close()
	ask := func(what string, r domain.TreeRequest) domain.TreeResult {
		t.Helper()
		r.Dir, r.Repo = dir, dir
		got := started(t, g, r)
		if got.Err != "" {
			t.Fatalf("%s: %s", what, got.Err)
		}
		in.quiet(t, what)
		return got
	}
	ask("asking for the commit of a worktree", domain.TreeRequest{ID: 1, Kind: domain.TreeHead})
	ask("listing what a task changed", domain.TreeRequest{ID: 2, Kind: domain.TreeChanges, Commit: base, Uncommitted: true, First: first, Merged: []string{base, second}})
	made := ask("making a checkout for a reviewer", domain.TreeRequest{ID: 3, Kind: domain.TreeScratch, Since: base})
	if made.Scratch == "" {
		t.Fatal("no checkout was made")
	}
	ask("making a checkout of a commit", domain.TreeRequest{ID: 4, Kind: domain.TreeScratch, Commit: second, Since: first})
	if got := started(t, g, domain.TreeRequest{ID: 5, Kind: domain.TreeDiscard, Dir: made.Scratch}); got.Err != "" {
		t.Fatal(got.Err)
	}
	in.quiet(t, "removing a checkout")
	if _, ok, err := MergeOf(context.Background(), dir, dir, []string{base, second}); err != nil || !ok {
		t.Fatalf("merging: %v %v", ok, err)
	}
	in.quiet(t, "merging what tasks did")
}
