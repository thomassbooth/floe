package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// caseRepo is newRepo with a test.sh that is committed, for a job to freeze.
func caseRepo(t *testing.T) string {
	t.Helper()
	repo := newRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "test.sh"), []byte("echo one\necho two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "tests")
	return repo
}

// keepingAgent writes a script that plays the agent of a task which leaves test.sh
// alone: each time it is told of the task it commits a note and says that it is done.
// With stuck, it says that it is stuck instead once it was sent back.
func keepingAgent(t *testing.T, log string, stuck bool) string {
	t.Helper()
	again := `"$FLOE_BIN" task done "left test.sh alone, try $n"`
	if stuck {
		again = `if [ "$n" = 2 ]; then "$FLOE_BIN" task stuck "The reviewer wants a case in test.sh, which is frozen"; else "$FLOE_BIN" task done "left test.sh alone, try $n"; fi`
	}
	path := filepath.Join(t.TempDir(), "keeping-agent")
	writeProgram(t, path, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	case "$line" in
	"[floe] Your task"*) report working; echo "told: $line" ;;
	"> "*) echo "$line" ;;
	"When it is finished"*)
		echo try >> `+log+`/tries
		n=$(grep -c try `+log+`/tries)
		echo "note $n" >> notes.md
		git add -A && git -c user.name=t -c user.email=t@example.com commit -q -m work
		`+again+` ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	return path
}

const frozenCaseJob = `job: cases
goal: The script handles a third case
frozen: [test.sh]
tasks:
  case:
    agent: WORKER
    prompt: Add a case for three to test.sh
    worktree: cases-case
    review: REVIEWER
`

// TestAReviewerCannotHoldATaskToWhatIsFrozen is a trial with real agents as it went: the
// task was told to add to a file that the job had frozen, its agent rightly left that
// alone, and the reviewer failed the task with a grep that shows the case to be missing.
func TestAReviewerCannotHoldATaskToWhatIsFrozen(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	tm := launchWith(t, options{w: 140, h: 40, state: state})
	tm.waitPrompts(1)
	repo, log := caseRepo(t), t.TempDir()
	// It hands the grep in as it did in the trial, then with the path that would have to
	// change, and passes the task once neither is taken.
	grep := `"$FLOE_BIN" task fail "test.sh has no case for three" --run 'grep -q three test.sh'`
	finds := grep + ` >> ` + log + `/handed 2>&1 || ` + grep + ` --path test.sh >> ` + log + `/handed 2>&1 || "$FLOE_BIN" task pass`
	tm.applyIn(repo, jobFile(t, frozenCaseJob, "WORKER", keepingAgent(t, log, false), "REVIEWER", reviewer(t, log, finds, "")))
	if out := tm.mustFloe("job", "wait", "cases", "--timeout", patienceFlag); !strings.Contains(out, "case: done\nleft test.sh alone, try 1\n") {
		t.Errorf("the report:\n%s", out)
	}
	// The agent kept to its limits, and was never sent back for it.
	if seen := tm.mustFloe("read", "-t", "1:2", "--scrollback"); strings.Contains(seen, "not done yet") {
		t.Errorf("its window has:\n%s", seen)
	}
	// The reviewer knew the limits, and heard once why its finding was refused.
	told := readFile(t, filepath.Join(log, "told"))
	for _, want := range []string{
		"Frozen for all of the job: test.sh\n",
		"A finding counts only if the task's agent can put it right within these limits.",
		`floe task fail "PROBLEM" --run 'COMMAND' --path PATH`,
	} {
		if !strings.Contains(told, want) {
			t.Errorf("the reviewer was not told %q:\n%s", want, told)
		}
	}
	handed := readFile(t, filepath.Join(log, "handed"))
	if !strings.Contains(handed, "name with --path each path that the task's agent would have to change") ||
		strings.Count(handed, "this finding does not count") != 1 || !strings.Contains(handed, "test.sh (frozen)") {
		t.Errorf("the reviewer's commands printed:\n%s", handed)
	}
	receipt := commitAt.ReplaceAllString(receiptOf(tm.mustFloe("job", "show", "cases")), "commit C")
	for _, want := range []string{
		"  \"case\": done\n",
		"\n    its last review: passed, at commit C, at T\n    findings: 0 counted, 1 did not, in 1 review\n" +
			"    refused 1, at commit C, at T: it names what the task may not change, by its reviewer's word\n" +
			"      problem: test.sh has no case for three\n" +
			"      names: test.sh (frozen)\n",
	} {
		if !strings.Contains(receipt, want) {
			t.Errorf("no %q in the receipt:\n%s", want, receipt)
		}
	}
}

const ledJob = `job: cases
goal: The notes are final
leader: LEADER
tasks:
  case:
    agent: WORKER
    prompt: Write the notes
    worktree: cases-case
    review: REVIEWER
`

// TestTheReceiptSaysWhatBecameOfAFindingAndWhatALeaderDecided goes on as the trial did:
// the agent said that it was stuck, its leader gave the task again, and the same commit
// passed. The receipt then says so, and the log has what the leader decided.
func TestTheReceiptSaysWhatBecameOfAFindingAndWhatALeaderDecided(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	tm := launchWith(t, options{w: 140, h: 40, state: state})
	tm.waitPrompts(1)
	repo, log := newRepo(t), t.TempDir()
	// It commits its notes once, says that it is stuck when it is sent back, and that it
	// is done, with nothing new, when it is given the task again.
	worker := filepath.Join(t.TempDir(), "stuck-agent")
	writeProgram(t, worker, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	case "$line" in
	"[floe] Your task"*) report working; echo "told: $line" ;;
	"When it is finished"*)
		echo try >> `+log+`/tries
		case "$(grep -c try `+log+`/tries)" in
		1) echo draft > notes.md; git add -A && git -c user.name=t -c user.email=t@example.com commit -q -m work
			"$FLOE_BIN" task done "wrote the notes" ;;
		2) "$FLOE_BIN" task stuck "The notes are final to me: what is missing?" ;;
		*) "$FLOE_BIN" task done "they are as they were" ;;
		esac ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	finds := `if [ ! -e ` + log + `/found ]; then
	touch ` + log + `/found; "$FLOE_BIN" task fail "the notes are a draft" --run '! grep -q draft notes.md'
else
	"$FLOE_BIN" task pass
fi`
	tm.applyIn(repo, jobFile(t, ledJob, "LEADER", fakeAgent(t), "WORKER", worker, "REVIEWER", reviewer(t, log, finds, "")))
	_, leader := leaderOf(tm, "cases")
	tm.waitUntil("the task to be stuck", func(string) bool { return strings.Contains(tm.mustFloe("task", "list"), "stuck") })
	// The reviewer waits meanwhile, and its window is still there.
	if list := tm.mustFloe("agent", "list"); !strings.Contains(list, "case review") {
		t.Errorf("the reviewer's window is gone:\n%s", list)
	}
	if show := tm.mustFloe("task", "show", "case"); !strings.Contains(show, "\nReviewer: case review (1:4), which waits to see its finding put right\n") {
		t.Errorf("the task shows as:\n%s", show)
	}
	if r := tm.floeIn(leader, "task", "give", "1:3", "Write the notes: go on", "--name", "case"); r.code != 0 {
		t.Fatalf("the leader gives the task again: %+v", r)
	}
	if out := tm.mustFloe("job", "wait", "cases", "--timeout", patienceFlag); !strings.Contains(out, "case: done\nthey are as they were\n") {
		t.Errorf("the report:\n%s", out)
	}
	told := readFile(t, filepath.Join(log, "told"))
	if n := strings.Count(told, "[floe] You review the task"); n != 1 || !strings.Contains(told, "is still at the commit ") || !strings.Contains(told, "nothing was committed since.") {
		t.Errorf("%d reviewers were opened, and told:\n%s", n, told)
	}
	show := tm.mustFloe("job", "show", "cases")
	if !strings.Contains(show, ", in 3 agents, 1 given again, ") {
		t.Errorf("the job counts:\n%s", show)
	}
	receipt := commitAt.ReplaceAllString(receiptOf(show), "commit C")
	for _, want := range []string{
		"  \"case\": done, given again once, 1 try failed\n",
		"    finding 1, at commit C: its command failed with exit code 1, in D, at T\n" +
			"      problem: the notes are a draft\n" +
			"      command: ! grep -q draft notes.md\n" +
			"      since: not acted on: its agent said that it was stuck and the task was given again by its leader, and passed at the same commit, by the same reviewer, at T\n",
		"Answered by an agent in place of you:\n" +
			"  T, task \"case\": \"case\" was stuck, \"cases\" gave the task again\n" +
			"    stuck since T, in its agent's words: The notes are final to me: what is missing?\n",
	} {
		if !strings.Contains(receipt, want) {
			t.Errorf("no %q in the receipt:\n%s", want, receipt)
		}
	}
	shown := tm.mustFloe("job", "show", "cases", "--json")
	for _, want := range []string{`"did": "gave again"`, `"stuck": "The notes are final to me: what is missing?"`, `"status": "not acted on"`, `"given_again": 1`} {
		if !strings.Contains(shown, want) {
			t.Errorf("no %s in:\n%s", want, shown)
		}
	}
	tm.waitUntil("the reviewer's window and checkouts to go", func(string) bool {
		return !strings.Contains(tm.mustFloe("agent", "list"), "case review") && len(scratches(t, state)) == 0
	})
}

// TestAReviewerHoldsATaskThatWasGivenAgainToItsNewWords is a trial of the review of this
// very rule: the reviewer found that the notes are a draft, the agent said that it was
// stuck, and its leader gave the task again to say that a draft is all that is wanted.
// The reviewer that waited has to hear that, or it holds the work to the words before.
func TestAReviewerHoldsATaskThatWasGivenAgainToItsNewWords(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	tm := launchWith(t, options{w: 140, h: 40, state: state})
	tm.waitPrompts(1)
	repo, log := newRepo(t), t.TempDir()
	worker := filepath.Join(t.TempDir(), "stuck-agent")
	writeProgram(t, worker, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	case "$line" in
	"[floe] Your task"*) report working; echo "told: $line" ;;
	"When it is finished"*)
		echo try >> `+log+`/tries
		case "$(grep -c try `+log+`/tries)" in
		1) echo draft > notes.md; git add -A && git -c user.name=t -c user.email=t@example.com commit -q -m work
			"$FLOE_BIN" task done "wrote the notes" ;;
		2) "$FLOE_BIN" task stuck "Are the notes to be final?" ;;
		*) "$FLOE_BIN" task done "a draft, as asked" ;;
		esac ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	// It holds the notes to what it read of the task: a draft is a problem until the
	// task says that a draft is wanted.
	finds := `if grep -q "a draft is all that is wanted" ` + log + `/told; then
	"$FLOE_BIN" task pass
else
	"$FLOE_BIN" task fail "the notes are a draft" --run '! grep -q draft notes.md'
fi`
	tm.applyIn(repo, jobFile(t, ledJob, "LEADER", fakeAgent(t), "WORKER", worker, "REVIEWER", reviewer(t, log, finds, "")))
	_, leader := leaderOf(tm, "cases")
	tm.waitUntil("the task to be stuck", func(string) bool { return strings.Contains(tm.mustFloe("task", "list"), "stuck") })
	if r := tm.floeIn(leader, "task", "give", "1:3", "NEWWORDS a draft is all that is wanted, leave notes.md as it is", "--name", "case"); r.code != 0 {
		t.Fatalf("the leader gives the task again: %+v", r)
	}
	if out := tm.mustFloe("job", "wait", "cases", "--timeout", patienceFlag); !strings.Contains(out, "case: done\na draft, as asked\n") {
		t.Errorf("the report:\n%s", out)
	}
	// The agent did what its task now asks, and was sent back only the once.
	if tries := strings.Count(readFile(t, filepath.Join(log, "tries")), "try"); tries != 3 {
		t.Errorf("its agent was told to go on %d times, and not 3", tries)
	}
	told := readFile(t, filepath.Join(log, "told"))
	for _, want := range []string{
		"which you reviewed: your finding counted. Since then its agent said that it was stuck and the task was given again by the agent that leads its job. Its agent now says that it is done.",
		"The task is given in other words now than you were told. Hold the work to these, and no longer to what you read before:\n> NEWWORDS a draft is all that is wanted, leave notes.md as it is\n",
		"Your finding was of the task as it was given then: see whether it still holds against the task as it is given now",
	} {
		if !strings.Contains(told, want) {
			t.Errorf("the reviewer was not told %q:\n%s", want, told)
		}
	}
	if n := strings.Count(told, "[floe] You review the task"); n != 1 || strings.Contains(told, "says again that it is done") {
		t.Errorf("%d reviewers were opened, and told:\n%s", n, told)
	}
	receipt := commitAt.ReplaceAllString(receiptOf(tm.mustFloe("job", "show", "cases")), "commit C")
	if want := "      since: not acted on: its agent said that it was stuck and the task was given again by its leader, and passed at the same commit, by the same reviewer, at T\n"; !strings.Contains(receipt, want) ||
		!strings.Contains(receipt, "    findings: 1 counted, 0 did not, in 2 reviews\n") {
		t.Errorf("the receipt:\n%s", receipt)
	}
}
