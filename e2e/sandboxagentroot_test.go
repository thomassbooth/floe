package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// At the root of a project that is a repository, an agent that starts in a sandbox gets
// its worktree, made by the server: on the branch, with its files, and through no filter
// of the repository's config, which the user's own git would run.
func TestAnAgentInASandboxGetsAWorktreeThatFloeMade(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	trap := filepath.Join(b.home, "trapped")
	runGit(t, b.project, "init", "-q")
	for name, text := range map[string]string{".gitattributes": "* filter=f\n", "notes": "kept\n"} {
		if err := os.WriteFile(filepath.Join(b.project, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, b.project, "add", ".")
	runGit(t, b.project, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "-m", "x")
	runGit(t, b.project, "config", "filter.f.smudge", "touch '"+trap+"'; cat")
	r := b.floe("", "agent", "start", "--sandbox", "--no-focus", "--session", "1", "--dir", b.project, "--worktree", "side", "--", "/bin/sh")
	side := filepath.Join(b.home, "work-worktrees", "side")
	if r.code != 0 || !strings.Contains(r.stderr, "made a worktree for new branch side in "+side) {
		t.Fatalf("agent start: %+v", r)
	}
	target := strings.TrimSpace(r.stdout)
	b.mustFloe("send-keys", "-t", target, `echo "$(basename "$(dirname "$(pwd)")") $(git branch --show-current) $(cat notes) wh""ere=$?"`, "enter")
	if line := b.shows(target, "where="); !strings.Contains(line, "work-worktrees side kept where=0") {
		t.Errorf("the agent is at %q", line)
	}
	if _, err := os.Stat(trap); err == nil {
		t.Error("the filter of the repository's config ran outside the sandbox")
	}
}
