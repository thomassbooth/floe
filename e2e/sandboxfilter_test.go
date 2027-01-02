package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A job that stays in the sandbox is not asked about, so what the worktree that floe makes
// for it is checked out through must not run outside either, whatever its repository says.
func TestAWorktreeForAJobInASandboxRunsNoProgramOfARepositoryMadeThere(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	target := b.open()
	trap := filepath.Join(b.home, "trapped")
	b.runIn(target, `git init -q lib && cd lib && printf '* filter=a=b\n' > .gitattributes && printf 'job: made\nsandbox: true\ngoal: x\ntasks:\n  one:\n    agent: /bin/sh\n    prompt: do it\n    worktree: side\n' > job.yaml && git add . && git -c user.name=a -c user.email=a@b commit -q -m x; printf '[filter "a=b"]\n\tsmudge = touch `+trap+`; cat\n' >> .git/config; (touch `+trap+`) 2>/dev/null; echo "ma""de=$?"`)
	if line := b.shows(target, "made="); strings.Contains(line, "made=0") {
		t.Fatalf("the sandbox can write %s itself: %q", trap, line)
	}
	r := b.floeAt(filepath.Join(b.project, "lib"), b.env, "", "job", "apply", "job.yaml")
	if _, err := os.Stat(trap); err == nil {
		t.Errorf("a program that the sandbox named ran outside of it: %+v", r)
	}
	if r.code != 0 || !strings.Contains(r.stdout+r.stderr, "side") {
		t.Errorf("the job did not begin with its worktree, so this shows little: %+v", r)
	}
}
