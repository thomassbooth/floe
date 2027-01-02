package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A folder's .git can lead to another repository of the user's. What is in a sandbox writes
// that file, so a job applied in the folder must get no worktree of the other project.
func TestAJobInASandboxGetsNoWorktreeOfAnotherProject(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	other := filepath.Join(b.home, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "diary"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, other, "init", "-q")
	runGit(t, other, "add", ".")
	runGit(t, other, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "-m", "x")
	target := b.open()
	b.runIn(target, fmt.Sprintf(`mkdir lib; echo 'gitdir: %s/.git' > lib/.git; printf 'job: made\nsandbox: true\ngoal: x\ntasks:\n  one:\n    agent: /bin/sh\n    prompt: do it\n    worktree: side\n' > lib/job.yaml; cat %s/diary; echo "ma""de=$?"`, other, other))
	if line := b.shows(target, "made="); strings.Contains(line, "made=0") {
		t.Fatalf("the sandbox reads the other project itself: %q", line)
	}
	r := b.floeAt(filepath.Join(b.project, "lib"), b.env, "", "job", "apply", "job.yaml")
	if r.code == 0 {
		b.mustFloe("send-keys", "-t", "1:3", `echo more >> diary; echo "$(cat diary)" "re""ad=$?"`, "enter")
		t.Errorf("the job began, and its agent says %q", b.shows("1:3", "read="))
	}
	for _, dir := range []string{"other-worktrees", "work/lib-worktrees"} {
		if files, err := filepath.Glob(filepath.Join(b.home, dir, "*", "*")); err != nil || len(files) > 0 {
			t.Errorf("the job has the files %q of another project, %v", files, err)
		}
	}
	if list := runGit(t, other, "branch", "--list", "side"); list != "" {
		t.Errorf("the other project has a new branch: %q", list)
	}
}
