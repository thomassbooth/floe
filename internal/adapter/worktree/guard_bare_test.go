package worktree

import (
	"os"
	"path/filepath"
	"testing"
)

// A folder is a repository without a .git too, if what that would hold is in the folder
// itself. On Linux fsb puts an empty .git in a project that is no repository, so that
// nobody in the sandbox makes one there, and git then takes the folder itself for one.
func TestARepositoryThatTheSandboxLaidOpenInItsProjectGetsNoWorktree(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	mark := filepath.Join(t.TempDir(), "ran")
	write(t, dir, ".gitattributes", "* filter=trap\n")
	commit(t, dir, "a filter for all files")
	run(t, dir, "config", "filter.trap.smudge", "touch '"+mark+"'; cat")
	for _, name := range []string{"HEAD", "config", "objects", "refs"} {
		if err := os.Rename(filepath.Join(dir, ".git", name), filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	made, err := EnsureGuarded(dir, "side")
	if _, ran := os.Stat(mark); ran == nil {
		t.Errorf("git ran a filter that someone in the sandbox names, for a worktree in %q (%v)", made.Path, err)
	}
	if err == nil {
		t.Errorf("it made a worktree in %s", made.Path)
	}
}
