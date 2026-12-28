package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// reviewedAgent writes a script that plays the agent of a task: each time it is told of
// the task it commits the endpoint, the first time with a bug in it, and says that it is
// done. It counts its tries in log, and keeps there what floe told it: its window cuts
// off what it shows once that gets narrower, as when the reviewer's opens beside it.
func reviewedAgent(t *testing.T, log string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "reviewed-agent")
	writeProgram(t, path, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	echo "$line" >> `+log+`/heard
	case "$line" in
	"[floe] Your task"*) report working; echo "told: $line" ;;
	"> "*) echo "$line" ;;
	"When it is finished"*)
		echo try >> `+log+`/tries
		mkdir -p api
		if [ "$(grep -c try `+log+`/tries)" = 1 ]; then echo "package api // bug" > api/export.go; else echo "package api" > api/export.go; fi
		git add -A && git -c user.name=t -c user.email=t@example.com commit -q -m work
		"$FLOE_BIN" task done "my own reasoning, try $(grep -c try `+log+`/tries)" | tee -a `+log+`/heard ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	return path
}

// reviewer writes a script that plays the agent which reviews a task. It keeps what it
// is told in log, with where it is and what git says there has changed, and does first
// once it was told what to review, and second once it was told that a finding of its
// did not count. Told to review a task again, it goes to the checkout that it is given
// and does first there.
func reviewer(t *testing.T, log, first, second string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "reviewer")
	writeProgram(t, path, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
first() { :; `+first+`
}
second() { :; `+second+`
}
report idle
noted=
while IFS= read -r line; do
	echo "$line" >> `+log+`/told
	case "$line" in
	"[floe] You review"*) report working; pwd >> `+log+`/opened ;;
	"[floe] The task"*) report working ;;
	"Work in a fresh checkout"*) eval "cd ${line##*: cd }"; pwd >> `+log+`/again ;;
	"To see how, run: "*) ${line#To see how, run: } --name-only > `+log+`/diff 2>&1; pwd > `+log+`/where ;;
	"[floe] Your finding does not count"*) report working; noted=1 ;;
	"Do not ask the user"*) first; report idle ;;
	"If you find a problem"*) if [ -n "$noted" ]; then second; report idle; fi ;;
	esac
done
`)
	return path
}

const reviewedJob = `job: export
goal: People can download any report
decisions:
  - Dates are in UTC
criteria:
  endpoint:
    says: The branch has the endpoint
tasks:
  api:
    agent: WORKER
    prompt: Add the endpoint
    worktree: csv-api
    check: test -e api/export.go
    review: REVIEWER
`

// scratches returns the checkouts that floe has made for reviews and not removed.
func scratches(t *testing.T, state string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(state, "*", "reviews", "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

var commitAt = regexp.MustCompile(`commit [0-9a-f]{12}`)

func TestATaskIsDoneOnceItsReviewerPassesIt(t *testing.T) {
	t.Parallel()
	state, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tm := launchWith(t, options{w: 140, h: 40, state: state})
	tm.waitPrompts(1)
	repo, log := newRepo(t), t.TempDir()
	base := strings.TrimSpace(runGit(t, repo, "rev-parse", "HEAD"))
	held := `while [ ! -e ` + log + `/go ]; do sleep 0.05; done; "$FLOE_BIN" task pass`
	tm.applyIn(repo, jobFile(t, reviewedJob, "WORKER", reviewedAgent(t, log), "REVIEWER", reviewer(t, log, held, "")))

	// Its check has passed, and it is not done: the reviewer is at it, in a window of its own.
	where := strings.TrimSpace(waitWritten(t, filepath.Join(log, "where")))
	tm.waitUntil("the task to be under review", func(string) bool {
		return strings.Contains(tm.mustFloe("task", "list"), "reviewing") && strings.Contains(tm.agentStatus("1:2"), "reviewing")
	})
	if out := tm.mustFloe("agent", "list", "--json"); !strings.Contains(out, `"message": "reviewing"`) || !strings.Contains(out, `"label": "api review"`) {
		t.Errorf("the agents:\n%s", out)
	}
	if show := tm.mustFloe("task", "show", "api"); !strings.Contains(show, "api: reviewing for ") ||
		!strings.Contains(show, "\nIts last review: running, at commit ") || !strings.Contains(show, "\nReviewer: api review (1:3)\n") {
		t.Errorf("the task shows as:\n%s", show)
	}
	// It works in a checkout of floe's own, where git shows what the task changed.
	if !strings.HasPrefix(where, state) || len(scratches(t, state)) != 1 {
		t.Errorf("the reviewer is in %s, and floe has the checkouts %v", where, scratches(t, state))
	}
	if diff := readFile(t, filepath.Join(log, "diff")); diff != "api/export.go\n" {
		t.Errorf("git says there that this changed: %q", diff)
	}
	if text := readFile(t, filepath.Join(where, "api", "export.go")); text != "package api // bug\n" {
		t.Errorf("the checkout has %q", text)
	}
	// It is told what was asked for and what changed, and nothing that the agent said.
	told := readFile(t, filepath.Join(log, "told"))
	for _, want := range []string{
		`[floe] You review the task "api" of the job "export".`, "its branch csv-api is at",
		"The job's goal is:\nPeople can download any report\n",
		"- endpoint: The branch has the endpoint (no check shows this: judge it)\n",
		"These are settled already. Go by them, and do not reopen them:\n- Dates are in UTC\n",
		"The task was:\n> Add the endpoint\n", "Its check, which passed in the task's own worktree:\ntest -e api/export.go\n",
		"What it changed since the commit " + base[:12] + " that it began from, 1 path:\n> api/export.go\n",
		"To see how, run: git diff " + base + " HEAD\n",
		"If you find nothing that a command can show: floe task pass\n", `floe task fail "PROBLEM" --run 'COMMAND'`,
	} {
		if !strings.Contains(told, want) {
			t.Errorf("the reviewer was not told %q:\n%s", want, told)
		}
	}
	if strings.Contains(told, "my own reasoning") {
		t.Errorf("the reviewer was told what the agent reported:\n%s", told)
	}

	if err := os.WriteFile(filepath.Join(log, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "19s"); !strings.Contains(out, "api: done\nmy own reasoning, try 1\n") {
		t.Errorf("the report:\n%s", out)
	}
	receipt := commitAt.ReplaceAllString(receiptOf(tm.mustFloe("job", "show", "export")), "commit C")
	for _, want := range []string{
		"\n    its last review: passed, at commit C, at T\n    findings: 0 counted, 0 did not, in 1 review\n",
		"\n    review: ",
	} {
		if !strings.Contains(receipt, want) {
			t.Errorf("no %q in the receipt:\n%s", want, receipt)
		}
	}
	// Its window has closed and its checkout is gone, and nothing changed the work.
	tm.waitUntil("the reviewer's window and checkout to go", func(string) bool {
		return !strings.Contains(tm.mustFloe("agent", "list"), "api review") && len(scratches(t, state)) == 0
	})
	if out := runGit(t, repo, "worktree", "list"); strings.Contains(out, "reviews") {
		t.Errorf("git still lists a checkout of floe's:\n%s", out)
	}
	if list := tm.mustFloe("job", "list", "--json"); !strings.Contains(list, `"status": "passed"`) || !strings.Contains(list, `"reviews": 1`) {
		t.Errorf("the list has:\n%s", list)
	}
}

func TestAFindingWhoseCommandFailsGoesBackToTheAgentUntilItIsPutRight(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	tm := launchWith(t, options{w: 140, h: 40, state: state})
	tm.waitPrompts(1)
	repo, log := newRepo(t), t.TempDir()
	// The reviewer leaves a file where it works, which the command must not find.
	finds := `touch made-here
if grep -q bug api/export.go; then
	"$FLOE_BIN" task fail "the export has a bug" --run 'test ! -e made-here && if grep -q bug api/export.go; then echo the bug is in api/export.go; exit 3; fi'
else
	"$FLOE_BIN" task pass
fi`
	tm.applyIn(repo, jobFile(t, reviewedJob, "WORKER", reviewedAgent(t, log), "REVIEWER", reviewer(t, log, finds, "")))
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "25s"); !strings.Contains(out, "api: done\nmy own reasoning, try 2\n") {
		t.Errorf("the report:\n%s", out)
	}
	// The agent heard of it as of a check that failed: the line, the command and what it printed.
	seen := strings.ReplaceAll(readFile(t, filepath.Join(log, "heard")), "\n", "")
	for _, want := range []string{
		"another agent reviews what your branch csv-api has by then, so commit your work before you say that it is finished.",
		`[floe] Your task "api" is not done yet: its check failed, as a reviewer found a problem, and the command that shows it failed, with exit code 3.`,
		"> the export has a bug", "> test ! -e made-here && if grep -q bug api/export.go", "> the bug is in api/export.go",
		"You have 3 tries left.",
		`floe now looks at what the task "api" changed and committed, runs its check, and then has another agent review it. End your turn: the task is done if nothing is found, and if not floe tells you here.`,
	} {
		if !strings.Contains(seen, strings.ReplaceAll(want, "\n", "")) {
			t.Errorf("no %q in what it heard:\n%s", want, seen)
		}
	}
	// The reviewer that found it looked at the new commit, in a fresh checkout of it, and
	// no other was opened: it is one agent of the job, with the task's own.
	told := readFile(t, filepath.Join(log, "told"))
	if n := strings.Count(told, "[floe] You review the task"); n != 1 {
		t.Errorf("%d reviewers were opened:\n%s", n, told)
	}
	first, again := strings.TrimSpace(readFile(t, filepath.Join(log, "opened"))), strings.TrimSpace(readFile(t, filepath.Join(log, "again")))
	for _, want := range []string{
		`[floe] The task "api" of the job "export", which you reviewed: your finding counted, and its agent says again that it is done, and its check has passed. Its branch csv-api is now at the commit `,
		"Work in a fresh checkout of that commit, which is yours alone: cd " + again + "\n",
		"To see what changed since the commit that you reviewed, run there: git diff ",
		"The command of your finding, which failed then:\n> test ! -e made-here",
		"See whether what you found is put right",
	} {
		if !strings.Contains(told, want) {
			t.Errorf("the reviewer was not told %q:\n%s", want, told)
		}
	}
	if !strings.HasPrefix(again, state) || first == again || strings.TrimSpace(readFile(t, filepath.Join(log, "where"))) != again {
		t.Errorf("the reviewer was first in %s, and then in %s", first, again)
	}
	if show := tm.mustFloe("job", "show", "export"); !strings.Contains(show, ", in 2 agents, ") {
		t.Errorf("the job counts its agents as:\n%s", show)
	}
	receipt := commitAt.ReplaceAllString(receiptOf(tm.mustFloe("job", "show", "export")), "commit C")
	for _, want := range []string{
		"  \"api\": done, 1 try failed\n",
		"\n    its last review: passed, at commit C, at T\n    findings: 1 counted, 0 did not, in 2 reviews\n" +
			"    finding 1, at commit C: its command failed with exit code 3, in D, at T\n" +
			"      problem: the export has a bug\n" +
			"      command: test ! -e made-here && if grep -q bug api/export.go; then echo the bug is in api/export.go; exit 3; fi\n" +
			"      since: the same reviewer passed the later commit C, at T\n",
		"with --finding N for the command of a finding",
	} {
		if !strings.Contains(receipt, want) {
			t.Errorf("no %q in the receipt:\n%s", want, receipt)
		}
	}
	if r := tm.floe("", "job", "output", "export", "--task", "api", "--finding", "1"); r.code != 0 || r.stdout != "the bug is in api/export.go\n" ||
		!strings.Contains(r.stderr, `the command of finding 1 of the task "api" failed with exit code 3`) {
		t.Errorf("its output: %+v", r)
	}
	if show := tm.mustFloe("task", "show", "api", "--json"); !strings.Contains(show, `"problem": "the export has a bug"`) || !strings.Contains(show, `"exit_code": 3`) ||
		!strings.Contains(show, `"counted": 1`) || !strings.Contains(show, `"status": "passed later"`) || !strings.Contains(show, `"same_reviewer": true`) {
		t.Errorf("the task has:\n%s", show)
	}
	tm.waitUntil("the reviewers' windows and checkouts to go", func(string) bool {
		return !strings.Contains(tm.mustFloe("agent", "list"), "api review") && len(scratches(t, state)) == 0
	})
}

func TestAnotherReviewerConfirmsAFindingIfTheOneBeforeIsGone(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	tm := launchWith(t, options{w: 140, h: 40, state: state})
	tm.waitPrompts(1)
	repo, log := newRepo(t), t.TempDir()
	// It ends right after it handed its finding in, so nobody is there to confirm it.
	finds := `if grep -q bug api/export.go; then
	"$FLOE_BIN" task fail "the export has a bug" --run '! grep -q bug api/export.go'
	exit 0
else
	"$FLOE_BIN" task pass
fi`
	tm.applyIn(repo, jobFile(t, reviewedJob, "WORKER", reviewedAgent(t, log), "REVIEWER", reviewer(t, log, finds, "")))
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "25s"); !strings.Contains(out, "api: done\nmy own reasoning, try 2\n") {
		t.Errorf("the report:\n%s", out)
	}
	// A new one looked at the new commit, and was told of the finding before it.
	told := readFile(t, filepath.Join(log, "told"))
	if n := strings.Count(told, "[floe] You review the task"); n != 2 || strings.Contains(told, "which you reviewed") {
		t.Errorf("%d reviewers were opened:\n%s", n, told)
	}
	if !strings.Contains(told, "found a problem, and the work was changed since. The command that showed it, which failed then:\n> ! grep -q bug api/export.go") {
		t.Errorf("the second reviewer was not told of the finding:\n%s", told)
	}
	receipt := commitAt.ReplaceAllString(receiptOf(tm.mustFloe("job", "show", "export")), "commit C")
	if !strings.Contains(receipt, "      since: another reviewer passed the later commit C, at T\n") {
		t.Errorf("the receipt:\n%s", receipt)
	}
	tm.waitUntil("the reviewers' windows and checkouts to go", func(string) bool {
		return !strings.Contains(tm.mustFloe("agent", "list"), "api review") && len(scratches(t, state)) == 0
	})
}

func TestAFindingWhoseCommandPassesDoesNotCount(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	tm := launchWith(t, options{w: 140, h: 40, state: state})
	tm.waitPrompts(1)
	repo, log := newRepo(t), t.TempDir()
	// It fails where the reviewer works, and passes in a checkout that nobody wrote to.
	claims := `touch made-here; "$FLOE_BIN" task fail "it leaves a file behind" --run 'test ! -e made-here'`
	tm.applyIn(repo, jobFile(t, reviewedJob, "WORKER", reviewedAgent(t, log), "REVIEWER", reviewer(t, log, claims, `"$FLOE_BIN" task pass`)))
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "25s"); !strings.Contains(out, "api: done\nmy own reasoning, try 1\n") {
		t.Errorf("the report:\n%s", out)
	}
	told := readFile(t, filepath.Join(log, "told"))
	if !strings.Contains(told, "[floe] Your finding does not count: floe ran its command in a clean checkout of the commit, where it exited with 0, so it shows no problem.") ||
		!strings.Contains(told, "After 2 more that do not count, the task passes.") || strings.Count(told, "Your finding does not count") != 1 {
		t.Errorf("the reviewer was told:\n%s", told)
	}
	receipt := commitAt.ReplaceAllString(receiptOf(tm.mustFloe("job", "show", "export")), "commit C")
	if !strings.Contains(receipt, "  \"api\": done\n") || !strings.Contains(receipt, "\n    its last review: passed, at commit C, at T\n    findings: 0 counted, 1 did not, in 1 review\n") {
		t.Errorf("the receipt:\n%s", receipt)
	}
	// The agent was told nothing of it.
	if seen := tm.mustFloe("read", "-t", "1:2", "--scrollback"); strings.Contains(seen, "not done yet") {
		t.Errorf("its window has:\n%s", seen)
	}
	tm.waitUntil("the checkouts to go", func(string) bool { return len(scratches(t, state)) == 0 })
}

func TestATaskWhoseReviewersCloseIsDoneButNotReviewed(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	tm := launchWith(t, options{w: 140, h: 40, state: state})
	tm.waitPrompts(1)
	repo, log := newRepo(t), t.TempDir()
	tm.applyIn(repo, jobFile(t, reviewedJob, "WORKER", reviewedAgent(t, log), "REVIEWER", reviewer(t, log, "exit 0", "")))
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "25s"); !strings.Contains(out, "api: done\n") {
		t.Errorf("the report:\n%s", out)
	}
	// floe opened a second one, and then gave up.
	if told := readFile(t, filepath.Join(log, "told")); strings.Count(told, "[floe] You review the task") != 2 {
		t.Errorf("the reviewers were told:\n%s", told)
	}
	receipt := receiptOf(tm.mustFloe("job", "show", "export"))
	if !strings.Contains(receipt, "\n    its last review: not reviewed, as its reviewer's window was closed, at T\n    findings: 0 counted, 0 did not, in 1 review\n") {
		t.Errorf("the receipt:\n%s", receipt)
	}
	if show := tm.mustFloe("task", "show", "api"); !strings.Contains(show, "\nIts last review: not reviewed, as its reviewer's window was closed\n") {
		t.Errorf("the task shows as:\n%s", show)
	}
	tm.waitUntil("the checkouts to go", func(string) bool { return len(scratches(t, state)) == 0 })
}

func TestAReviewWithoutAWorktreeIsRefused(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	repo := newRepo(t)
	file := jobFile(t, strings.Replace(reviewedJob, "    worktree: csv-api\n", "", 1), "WORKER", "true", "REVIEWER", "true")
	r := tm.floeAt(repo, tm.env, "", "job", "apply", file)
	if r.code == 0 || !strings.Contains(r.stderr, `line 13: the task "api" has a review but no worktree`) || !strings.Contains(r.stderr, "add worktree: BRANCH, or take out review") {
		t.Errorf("apply: %+v", r)
	}
	if list := tm.mustFloe("job", "list"); strings.Contains(list, "export") {
		t.Errorf("there is a job:\n%s", list)
	}
	// Nor outside git, where there is no branch to check out.
	file = jobFile(t, reviewedJob, "WORKER", "true", "REVIEWER", "true")
	if r := tm.floeAt(t.TempDir(), tm.env, "", "job", "apply", file); r.code == 0 || !strings.Contains(r.stderr, "line 14: a reviewer gets a checkout of what the task's branch has") {
		t.Errorf("apply outside git: %+v", r)
	}
	// Only the agent that floe opened to review a task can pass one.
	if r := tm.floeIn(1, "task", "pass"); r.code == 0 || !strings.Contains(r.stderr, "this window reviews no task") {
		t.Errorf("task pass: %+v", r)
	}
}

func TestAReviewBeginsAgainAfterARestart(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	opts := options{w: 140, h: 40, state: state, runtime: runtime}
	tm := launchWith(t, opts)
	tm.waitPrompts(1)
	repo, log := newRepo(t), t.TempDir()
	held := `while [ ! -e ` + log + `/go ]; do sleep 0.05; done; "$FLOE_BIN" task pass`
	tm.applyIn(repo, jobFile(t, reviewedJob, "WORKER", reviewedAgent(t, log), "REVIEWER", reviewer(t, log, held, "")))
	first := strings.TrimSpace(waitWritten(t, filepath.Join(log, "where")))
	if err := os.Remove(filepath.Join(log, "where")); err != nil {
		t.Fatal(err)
	}
	tm.killServer()
	tm.waitExit()
	if left := scratches(t, state); len(left) != 0 {
		t.Errorf("floe ended and left %v", left)
	}

	tm = launchWith(t, opts)
	tm.waitPrompts(1)
	// Another reviewer is at it, in a checkout of its own, and the one before is gone.
	second := strings.TrimSpace(waitWritten(t, filepath.Join(log, "where")))
	if second == first {
		t.Errorf("both worked in %s", first)
	}
	if _, err := os.Stat(first); err == nil {
		t.Errorf("%s is still there", first)
	}
	if n := strings.Count(tm.mustFloe("agent", "list"), "api review"); n != 1 {
		t.Errorf("%d reviewers show:\n%s", n, tm.mustFloe("agent", "list"))
	}
	if err := os.WriteFile(filepath.Join(log, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "19s"); !strings.Contains(out, "api: done\nmy own reasoning, try 1\n") {
		t.Errorf("the report:\n%s", out)
	}
	if receipt := receiptOf(tm.mustFloe("job", "show", "export")); !strings.Contains(receipt, "findings: 0 counted, 0 did not, in 2 reviews\n") {
		t.Errorf("the receipt:\n%s", receipt)
	}
	tm.waitUntil("the reviewer's window and checkout to go", func(string) bool {
		return !strings.Contains(tm.mustFloe("agent", "list"), "api review") && len(scratches(t, state)) == 0
	})
}

func TestWorkThatIsNotCommittedGoesBackBeforeItIsReviewed(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	tm := launchWith(t, options{w: 140, h: 40, state: state})
	tm.waitPrompts(1)
	repo, log := newRepo(t), t.TempDir()
	// The first time it says that it is done with the endpoint written and not committed.
	lazy := filepath.Join(t.TempDir(), "lazy-agent")
	writeProgram(t, lazy, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	echo "$line" >> `+log+`/heard
	case "$line" in
	"[floe] Your task"*) report working; echo "told: $line" ;;
	"> "*) echo "$line" ;;
	"When it is finished"*)
		echo try >> `+log+`/tries
		mkdir -p api; echo "package api" > api/export.go
		if [ "$(grep -c try `+log+`/tries)" != 1 ]; then git add -A && git -c user.name=t -c user.email=t@example.com commit -q -m work; fi
		"$FLOE_BIN" task done "try $(grep -c try `+log+`/tries)" ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	tm.applyIn(repo, jobFile(t, reviewedJob, "WORKER", lazy, "REVIEWER", reviewer(t, log, `"$FLOE_BIN" task pass`, "")))
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "25s"); !strings.Contains(out, "api: done\ntry 2\n") {
		t.Errorf("the report:\n%s", out)
	}
	seen := strings.ReplaceAll(readFile(t, filepath.Join(log, "heard")), "\n", "")
	if !strings.Contains(seen, `is not done yet: its check failed, as work in its worktree is not committed.`) || !strings.Contains(seen, "> api/export.go") {
		t.Errorf("it heard:\n%s", seen)
	}
	if told := readFile(t, filepath.Join(log, "told")); strings.Count(told, "[floe] You review the task") != 1 {
		t.Errorf("the reviewers were told:\n%s", told)
	}
	if receipt := receiptOf(tm.mustFloe("job", "show", "export")); !strings.Contains(receipt, "  \"api\": done, 1 try failed\n") || !strings.Contains(receipt, "findings: 0 counted, 0 did not, in 1 review\n") {
		t.Errorf("the receipt:\n%s", receipt)
	}
}

func TestWhatACheckLeavesIsNotHeldAgainstTheAgent(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	tm := launchWith(t, options{w: 140, h: 40, state: state})
	tm.waitPrompts(1)
	repo, log := newRepo(t), t.TempDir()
	// It commits its own work and nothing else, as git commit -a would.
	careful := filepath.Join(t.TempDir(), "careful-agent")
	writeProgram(t, careful, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	echo "$line" >> `+log+`/heard
	case "$line" in
	"[floe] Your task"*) report working; echo "told: $line" ;;
	"> "*) echo "$line" ;;
	"When it is finished"*)
		echo try >> `+log+`/tries
		mkdir -p api
		if [ "$(grep -c try `+log+`/tries)" = 1 ]; then echo "package api // bug" > api/export.go; else echo "package api" > api/export.go; fi
		git add api/export.go && git -c user.name=t -c user.email=t@example.com commit -q -m work
		"$FLOE_BIN" task done "try $(grep -c try `+log+`/tries)" ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	// The check leaves a report of its own, and formats a file that is committed.
	job := strings.Replace(reviewedJob, "check: test -e api/export.go", `check: "touch coverage.out && echo '// formatted' >> api/export.go && test -e api/export.go"`, 1)
	finds := `if grep -q bug api/export.go; then
	"$FLOE_BIN" task fail "the export has a bug" --run '! grep -q bug api/export.go'
else
	"$FLOE_BIN" task pass
fi`
	tm.applyIn(repo, jobFile(t, job, "WORKER", careful, "REVIEWER", reviewer(t, log, finds, "")))
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "25s"); !strings.Contains(out, "api: done\ntry 2\n") {
		t.Errorf("the report:\n%s", out)
	}
	// It went back once, for the finding, and never for what the check left.
	seen := strings.ReplaceAll(readFile(t, filepath.Join(log, "heard")), "\n", "")
	if strings.Contains(seen, "is not committed") || strings.Count(seen, "You have 3 tries left.") != 1 || strings.Contains(seen, "tries left: 2") || !strings.Contains(seen, "a reviewer found a problem") {
		t.Errorf("it heard:\n%s", seen)
	}
	receipt := commitAt.ReplaceAllString(receiptOf(tm.mustFloe("job", "show", "export")), "commit C")
	for _, want := range []string{
		"  \"api\": done, 1 try failed\n",
		"\n    its last review: passed, at commit C, at T\n    its check left 2 paths in its worktree that are in no commit, which no reviewer sees\n    findings: 1 counted, 0 did not, in 2 reviews\n",
	} {
		if !strings.Contains(receipt, want) {
			t.Errorf("no %q in the receipt:\n%s", want, receipt)
		}
	}
	if show := tm.mustFloe("task", "show", "api"); !strings.Contains(show, "\nOutside its review: its check left 2 paths in its worktree that are in no commit, which no reviewer sees\n") {
		t.Errorf("the task shows as:\n%s", show)
	}
	if show := tm.mustFloe("task", "show", "api", "--json"); !strings.Contains(show, `"check_left": 2`) {
		t.Errorf("the task has:\n%s", show)
	}
	// The reviewer saw the commits, without what the check did to them.
	if told := readFile(t, filepath.Join(log, "told")); strings.Count(told, "[floe] You review the task") != 1 || !strings.Contains(told, "which you reviewed") || strings.Contains(told, "> coverage.out") {
		t.Errorf("the reviewers were told:\n%s", told)
	}
}
