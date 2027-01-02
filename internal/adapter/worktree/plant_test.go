package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A worktree that floe wrote for a sandbox is one to git: listed at its branch, with all
// files and nothing to commit, and a commit made there is on the branch.
func TestAWorktreeForASandboxIsOneThatGitKnows(t *testing.T) {
	t.Parallel()
	for _, branch := range []string{"side", "fix/deep/name"} {
		t.Run(branch, func(t *testing.T) {
			t.Parallel()
			dir, base := project(t)
			if err := os.Symlink("Makefile", filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}
			base = commit(t, dir, "a link")
			made, err := EnsureGuarded(plainly, dir, branch)
			if err != nil || !made.Created || !made.NewBranch || made.Path != Dir(dir, branch) {
				t.Fatalf("made %+v, %v", made, err)
			}
			if list := run(t, dir, "worktree", "list", "--porcelain"); !strings.Contains(list, "worktree "+made.Path+"\nHEAD "+base+"\nbranch refs/heads/"+branch) {
				t.Errorf("git lists:\n%s", list)
			}
			if out := run(t, made.Path, "status", "--porcelain"); out != "" {
				t.Errorf("git status there: %q", out)
			}
			if to, err := os.Readlink(filepath.Join(made.Path, "link")); err != nil || to != "Makefile" {
				t.Errorf("the link leads to %q, %v", to, err)
			}
			write(t, made.Path, "new.txt", "more\n")
			tip := commit(t, made.Path, "more")
			if got := run(t, dir, "rev-parse", "refs/heads/"+branch); got != tip || got == base {
				t.Errorf("the branch is at %s after a commit %s in its worktree", got, tip)
			}
			run(t, dir, "fsck", "--strict", "--no-dangling")
			// Asked again, it is the one that is there, and a second one has a folder of its own.
			if again, err := EnsureGuarded(plainly, dir, branch); err != nil || again.Created || again.Path != made.Path {
				t.Errorf("asked again: %+v, %v", again, err)
			}
			if other, err := EnsureGuarded(plainly, dir, branch+"-2"); err != nil || !other.Created {
				t.Errorf("a second one: %+v, %v", other, err)
			}
			// Its folder lost, git still lists it, and floe makes it again at the branch.
			if err := os.RemoveAll(made.Path); err != nil {
				t.Fatal(err)
			}
			back, err := EnsureGuarded(plainly, dir, branch)
			if err != nil || !back.Created || back.NewBranch || back.Path != made.Path {
				t.Fatalf("made again: %+v, %v", back, err)
			}
			if got := run(t, back.Path, "rev-parse", "HEAD"); got != tip {
				t.Errorf("made again it is at %s, not %s", got, tip)
			}
			if out := run(t, back.Path, "status", "--porcelain"); out != "" {
				t.Errorf("git status there: %q", out)
			}
		})
	}
}

// A branch is one file only where no other has a name that begins or goes on the same way,
// and only in a repository that keeps its branches as files.
func TestABranchForASandboxIsRefusedWhereItCannotBeAFile(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	run(t, dir, "branch", "held")
	run(t, dir, "branch", "deep/held")
	run(t, dir, "pack-refs", "--all")
	for _, branch := range []string{"held/more", "deep"} {
		made, err := EnsureGuarded(plainly, dir, branch)
		if err == nil || made.Created {
			t.Errorf("%s was made beside a branch that is in its way: %+v", branch, made)
		}
		if _, err := os.Stat(Dir(dir, branch)); err == nil {
			t.Errorf("a worktree was left for %s", branch)
		}
	}
	run(t, dir, "fsck", "--strict", "--no-dangling")
	if list := run(t, dir, "worktree", "list"); strings.Count(list, "\n") != 0 {
		t.Errorf("git lists more than the repository:\n%s", list)
	}

	tables := filepath.Join(t.TempDir(), "tables")
	run(t, filepath.Dir(tables), "init", "-q", "-b", "main", "--ref-format=reftable", tables)
	run(t, tables, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "first")
	if made, err := EnsureGuarded(plainly, tables, "side"); err == nil || !strings.Contains(err.Error(), "reftable") {
		t.Errorf("in a repository without files for its branches: %+v, %v", made, err)
	}
	if out := run(t, tables, "branch", "--list", "side"); out != "" {
		t.Errorf("a branch was left there: %q", out)
	}
}

// Undone, the branch goes with the worktree, unless it has commits of its own or git has
// since put it in a file with others.
func TestABranchThatFloeMadeForASandboxGoesWhenItIsUndone(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	for branch, then := range map[string]func(path string) (stays string){
		"plain":     func(string) string { return "" },
		"a/b/plain": func(string) string { return "" },
		"packed": func(string) string {
			run(t, dir, "pack-refs", "--all")
			return "git branch -d"
		},
		"ahead": func(path string) string {
			commit(t, path, "more")
			return "commits"
		},
	} {
		made, err := EnsureGuarded(plainly, dir, branch)
		if err != nil {
			t.Fatal(err)
		}
		stays := then(made.Path)
		err = UndoGuarded(plainly, dir, branch, made)
		if stays == "" && err != nil || stays != "" && (err == nil || !strings.Contains(err.Error(), stays)) {
			t.Errorf("%s: %v", branch, err)
		}
		if _, err := os.Stat(made.Path); err == nil {
			t.Errorf("%s: the worktree is still there", branch)
		}
		if out := run(t, dir, "branch", "--list", branch); (out == "") != (stays == "") {
			t.Errorf("%s: git lists %q", branch, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "refs", "heads", "a")); err == nil {
		t.Error("the folders of a branch with slashes were left")
	}
	run(t, dir, "fsck", "--strict", "--no-dangling")
}
