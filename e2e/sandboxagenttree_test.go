package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// floe agent start makes a worktree too, and for an agent in a sandbox that is to be of the
// repository at the root of the project, as for a job.
func TestAnAgentInASandboxGetsNoWorktreeOfAnotherProject(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	other := filepath.Join(b.home, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	trap := filepath.Join(b.home, "trapped")
	if err := os.WriteFile(filepath.Join(other, "diary"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, other, "init", "-q")
	runGit(t, other, "add", ".")
	runGit(t, other, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "-m", "x")
	target := b.open()
	b.runIn(target, fmt.Sprintf(`mkdir lib; echo 'gitdir: %s/.git' > lib/.git; git init -q own; cd own; echo '* filter=f' > .gitattributes; git add .; git -c user.name=a -c user.email=a@b commit -qm x; git config filter.f.smudge "touch '%s'; cat"; echo "ma""de=$?"`, other, trap))
	if line := b.shows(target, "made="); !strings.Contains(line, "made=0") {
		t.Fatalf("the sandbox made no repository: %q", line)
	}
	for _, dir := range []string{"lib", "own"} {
		r := b.floe("", "agent", "start", "--sandbox", "--no-focus", "--session", "1", "--dir", filepath.Join(b.project, dir), "--worktree", "side", "--", "/bin/sh")
		if r.code == 0 {
			t.Errorf("in %s it started: %s%s", dir, r.stdout, r.stderr)
		}
	}
	if _, err := os.Stat(trap); err == nil {
		t.Error("a program that the sandbox named ran outside of it")
	}
	if list := runGit(t, other, "branch", "--list", "side"); list != "" {
		t.Errorf("the other project has a new branch: %q", list)
	}
}
