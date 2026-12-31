package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestJobsInsideJobs(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40, sidebar: true})
	tm.waitPrompts(1)
	fake := fakeAgent(t)
	tm.typeLine(fake)
	tm.waitFor("fake agent ready")
	tm.mustFloe("rename-window", "-t", "1:1", "export")
	from := func(window int, args ...string) string {
		t.Helper()
		r := tm.floeIn(window, args...)
		if r.code != 0 {
			t.Fatalf("%q: %+v", args, r)
		}
		return strings.TrimSpace(r.stdout)
	}
	refused := func(window int, want string, args ...string) {
		t.Helper()
		before := tm.windowCount()
		if r := tm.floeIn(window, args...); r.code != 1 || !strings.Contains(r.stderr, want) {
			t.Errorf("%q: %+v, want %q", args, r, want)
		}
		if n := tm.windowCount(); n != before {
			t.Errorf("%q: %d windows, and %d before", args, n, before)
		}
	}
	one := func(job, task, more string) string {
		return jobFile(t, "job: "+job+"\ngoal: A goal\n"+more+"tasks:\n  "+task+":\n    agent: WORKER\n    prompt: Do it\n", "WORKER", fake)
	}
	ready := func(target string) {
		t.Helper()
		tm.mustFloe("wait-output", "-t", target, "--match", "got: If you cannot", "--timeout", patienceFlag)
	}

	// export leads api, in window 2, which is not to lead before its task is done.
	from(1, "job", "apply", "--lead", one("first", "api", ""))
	ready("1:2")
	second := one("second", "rows", "")
	refused(2, "while it works on a task", "job", "apply", "--lead", second)
	from(2, "task", "done", "GET /export")
	tm.waitFor("✓ api")
	from(2, "job", "apply", "--lead", second)
	ready("1:3")
	// The fake agent rests after every line, so rows may be at work or not.
	nested := regexp.MustCompile(` export +1/1 *\S*.*\n.* └ • api +0/1 .*\n.*   └ [•○] rows `)
	tm.waitUntil("the job inside the job", nested.MatchString)

	// It leads one at a time, and an agent below it leads none.
	refused(2, `still leads the job "second"`, "job", "apply", "--lead", one("third", "docs", ""))
	from(3, "task", "done", "ok")
	tm.waitFor("✓ rows")
	refused(3, "do the work yourself", "job", "apply", "--lead", one("third", "docs", ""))
	refused(3, "do the work yourself", "task", "give", "1:1", "Do it", "--name", "x")
	refused(3, "do the work yourself", "agent", "start", "--helper", "--no-focus", "--", fake)

	// A leader that it has opened stands by itself.
	from(3, "job", "apply", one("third", "docs", "leader: "+fake+"\n"))
	tm.waitUntil("the new leader by itself", func(s string) bool {
		return regexp.MustCompile(`(?m)^  \S third +0/1 `).MatchString(s) && regexp.MustCompile(` └ \S docs `).MatchString(s)
	})
}

func TestAHelperThatIsRefusedLeavesNoWorktree(t *testing.T) {
	t.Parallel()
	tm := launch(t, 140, 40)
	tm.waitPrompts(1)
	repo := newRepo(t)
	base := filepath.Dir(repo)
	fake := fakeAgent(t)
	tm.typeLine(fake)
	tm.waitFor("fake agent ready")
	for window := range 2 {
		r := tm.floeIn(window+1, "agent", "start", "--helper", "--no-focus", "--", fake)
		if r.code != 0 {
			t.Fatalf("start: %+v", r)
		}
		tm.mustFloe("agent", "wait", strings.TrimSpace(r.stdout), "--until", "idle", "--timeout", patienceFlag)
	}
	r := tm.floeIn(3, "agent", "start", "--helper", "--no-focus", "--dir", repo, "--worktree", "fix/login", "--", fake)
	if r.code != 1 || !strings.Contains(r.stderr, "do the work yourself") || strings.Contains(r.stderr, "made a worktree") {
		t.Errorf("start: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(base, "app-worktrees", "fix-login")); !os.IsNotExist(err) {
		t.Errorf("the worktree is left: %v", err)
	}
}
