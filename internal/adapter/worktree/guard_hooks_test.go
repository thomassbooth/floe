package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// Since 2.54 git also runs hooks that its config names, which no folder of hooks is needed
// for. Whichever git is installed, none of them runs for a sandbox.
//
// Not parallel: where the git on the PATH is older, it runs with the one that FLOE_TEST_GIT names.
func TestNoHookThatTheConfigNamesRunsForASandbox(t *testing.T) {
	if newer := os.Getenv("FLOE_TEST_GIT"); newer != "" {
		if info, err := os.Stat(newer); err != nil || info.IsDir() || filepath.Base(newer) != "git" {
			t.Fatalf("FLOE_TEST_GIT is %q, which is no program called git", newer)
		}
		t.Setenv("PATH", filepath.Dir(newer)+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	dir, _ := project(t)
	marks := t.TempDir()
	var config strings.Builder
	for _, event := range []string{"post-checkout", "post-index-change", "reference-transaction"} {
		config.WriteString("[hook \"my-" + event + "\"]\n\tevent = " + event + "\n\tcommand = \"touch '" + filepath.Join(marks, event) + "'; :\"\n")
	}
	appendTo(t, filepath.Join(dir, ".git", "config"), config.String())
	quiet := func(during string) {
		t.Helper()
		left, err := os.ReadDir(marks)
		if err != nil {
			t.Fatal(err)
		}
		for _, mark := range left {
			t.Errorf("%s ran the %s hook of the config", during, mark.Name())
			if err := os.Remove(filepath.Join(marks, mark.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	run(t, dir, "branch", "control")
	if !ran(filepath.Join(marks, "reference-transaction")) {
		t.Skipf("SKIPPED, and so not shown: %s runs no hooks that its config names, which git does from 2.54 on. Set FLOE_TEST_GIT to the path of such a git to run this", strings.TrimSpace(run(t, dir, "--version")))
	}
	if err := os.Remove(filepath.Join(marks, "reference-transaction")); err != nil {
		t.Fatal(err)
	}
	quiet("the control")
	made, err := EnsureGuarded(plainly, dir, "side")
	if err != nil {
		t.Fatal(err)
	}
	quiet("making a worktree")
	g := NewGit(t.TempDir(), plainly)
	defer g.Close()
	g.Start(domain.TreeRequest{ID: 1, Kind: domain.TreeScratch, Dir: dir, Repo: dir, Sandbox: true})
	if got := take(t, g); got.Err != "" {
		t.Fatal(got.Err)
	}
	quiet("making a reviewer's checkout")
	g.Start(domain.TreeRequest{ID: 2, Kind: domain.TreeHead, Dir: dir, Repo: dir, Sandbox: true})
	take(t, g)
	quiet("asking for the commit")
	if err := UndoGuarded(plainly, dir, "side", made); err != nil {
		t.Fatal(err)
	}
	quiet("undoing a worktree")
}
