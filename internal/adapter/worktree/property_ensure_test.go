package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Asked for a branch, floe has a worktree with just that one checked out, asked again it
// has the same, and undone there is what was there before.
func TestAWorktreeIsOfItsBranchAndCanBeUndone(t *testing.T) {
	t.Parallel()
	dir := repo(t)
	// Names that git could take for something else than a branch.
	run(t, dir, "tag", "tagged")
	run(t, dir, "update-ref", "refs/remotes/origin/theirs", "HEAD")
	names := []string{"feature/x", "tagged", "theirs", "refs/heads/x", "é", "a'b", "$(x)", "worktree"}
	for i, name := range names {
		exists := i%2 == 1
		if exists {
			run(t, dir, "branch", name)
		}
		before := run(t, dir, "for-each-ref")
		made, err := Ensure(dir, name)
		if err != nil || !made.Created || made.NewBranch == exists {
			t.Errorf("%s: %+v, %v", name, made, err)
			continue
		}
		if head := run(t, made.Path, "symbolic-ref", "HEAD"); head != "refs/heads/"+name {
			t.Errorf("%s: %s is checked out", name, head)
		}
		if again, err := Ensure(made.Path, name); err != nil || again.Created || again.Path != made.Path {
			t.Errorf("%s again: %+v, %v", name, again, err)
		}
		if err := Undo(dir, name, made); err != nil {
			t.Errorf("%s undone: %v", name, err)
		}
		if after := run(t, dir, "for-each-ref"); after != before {
			t.Errorf("%s leaves\n%s\nwhere there was\n%s", name, after, before)
		}
		if _, err := os.Stat(filepath.Dir(made.Path)); err == nil || strings.Contains(run(t, dir, "worktree", "list"), made.Path) {
			t.Errorf("%s leaves its worktree", name)
		}
	}
}
