package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// proofJob has a criterion that only the work makes pass, one that nobody but a person
// can judge, and a task with a check. What it says would be markup in a pull request.
const proofJob = `job: export
goal: People can download any report
criteria:
  endpoint:
    says: "The folder has the ` + "```" + ` endpoint, as @someone asked in #12"
    check: "test -e tries && echo ` + "`date`" + `"
    before: fails
  wording:
    says: An error reads as the one of the print button does
tasks:
  api:
    agent: WORKER
    prompt: Add the endpoint
    check: test -e tries
`

const wantProof = `Proof of "export": 2 of 3 shown, 1 on someone's word
  by floe alone, from what it ran and saw itself: floe job show export has all of it

shown: "endpoint"
  says: The folder has the ` + "```" + ` endpoint, as @someone asked in #12
  runs: test -e tries && echo ` + "`date`" + `
  failed before the work, and passes now
on someone's word: "wording"
  says: An error reads as the one of the print button does
  no check, so for you to judge
shown: task "api" - its check passed when it was done
`

func TestJobProofShowsWhatFloeSawOfAJob(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	tm := launchWith(t, options{w: 140, h: 40, state: state, runtime: runtime})
	tm.waitPrompts(1)
	tm.applyIn(t.TempDir(), jobFile(t, proofJob, "WORKER", checkedAgent(t)))
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "25s"); !strings.Contains(out, "api: done\ntried 1\n") {
		t.Errorf("the reports:\n%s", out)
	}
	if got := tm.mustFloe("job", "proof", "export"); got != wantProof {
		t.Errorf("the proof:\n%s\nwant:\n%s", got, wantProof)
	}
	if got, want := tm.mustFloe("job", "proof", "export", "--markdown"), "````text\n"+wantProof+"````\n"; got != want {
		t.Errorf("as Markdown:\n%s\nwant:\n%s", got, want)
	}
	if r := tm.floe("", "job", "proof", "nope"); r.code == 0 || r.stdout != "" {
		t.Errorf("of a job that there is not: %+v", r)
	}

	tm.killServer()
	again := launchWith(t, options{w: 140, h: 40, state: state, runtime: runtime})
	again.waitPrompts(1)
	if got := again.mustFloe("job", "proof", "export"); got != wantProof {
		t.Errorf("after a restart:\n%s\nwant:\n%s", got, wantProof)
	}
}

func TestJobProofOfAJobThatIsNotOverSaysSo(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	// Its agent never says that it is done.
	tm.applyIn(t.TempDir(), jobFile(t, proofJob, "WORKER", fakeAgent(t)))
	got := tm.mustFloe("job", "proof", "export")
	for _, want := range []string{
		"Proof of \"export\", which is not over: 0 of 3 shown, 1 on someone's word, 2 not done\n",
		"not done: \"endpoint\"\n", "  failed before the work, and has not run on the finished work yet\n", "not done: task \"api\" - ",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}

// draftJob has a task whose reviewer finds something, and one beside it that is not done
// before the test says so.
const draftJob = `job: cases
goal: The notes are final
leader: LEADER
tasks:
  other:
    agent: OTHER
    prompt: Hold the rest up
  case:
    agent: WORKER
    prompt: Write the notes
    worktree: cases-case
    check: test -e notes.md
`

func TestJobProofKeepsAFindingWhoseReviewWasTakenOut(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	repo, log := newRepo(t), t.TempDir()
	other, worker := filepath.Join(t.TempDir(), "holding-agent"), filepath.Join(t.TempDir(), "stuck-agent")
	writeProgram(t, other, `"$FLOE_BIN" agent report idle --kind fake
while IFS= read -r line; do
	case "$line" in
	"When it is finished"*) while [ ! -e `+log+`/go ]; do sleep 0.05; done; "$FLOE_BIN" task done "held" ;;
	esac
done
`)
	// It commits a draft, is stuck once that is found, and then done with nothing new.
	writeProgram(t, worker, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	case "$line" in
	"[floe] Your task"*) report working ;;
	"When it is finished"*)
		echo try >> `+log+`/tries
		case "$(grep -c try `+log+`/tries)" in
		1) echo draft > notes.md; git add -A && git -c user.name=t -c user.email=t@example.com commit -q -m work
			"$FLOE_BIN" task done "wrote the notes" ;;
		2) "$FLOE_BIN" task stuck "They are final to me" ;;
		*) "$FLOE_BIN" task done "they are as they were" ;;
		esac ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	programs := []string{"LEADER", fakeAgent(t), "OTHER", other, "WORKER", worker,
		"REVIEWER", reviewer(t, log, `"$FLOE_BIN" task fail "the notes are a draft" --run '! grep -q draft notes.md'`, "")}
	tm.applyIn(repo, jobFile(t, draftJob+"    review: REVIEWER\n", programs...))
	_, leader := leaderOf(tm, "cases")
	tm.waitUntil("the task to be stuck", func(string) bool { return strings.Contains(tm.mustFloe("task", "list"), "stuck") })

	// Its leader gives it again and, while it waits, takes out its review.
	target, _ := leaderOf(tm, "case")
	if r := tm.floeIn(leader, "task", "give", target, "Write the notes", "--name", "case", "--after", "other"); r.code != 0 {
		t.Fatalf("the leader gives the task again: %+v", r)
	}
	tm.applyIn(repo, jobFile(t, draftJob+"    after: [other]\n", programs...), fmt.Sprintf("FLOE_PANE=%d", leader))
	if err := os.WriteFile(filepath.Join(log, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out := tm.mustFloe("job", "wait", "cases", "--timeout", "25s"); !strings.Contains(out, "case: done\nthey are as they were\n") {
		t.Errorf("the reports:\n%s", out)
	}
	got := tm.mustFloe("job", "proof", "cases")
	for _, want := range []string{
		"Proof of \"cases\": 0 of 2 shown, 1 on someone's word, 1 failed\n",
		"failed: task \"case\" - 1 finding counted, and no reviewer has passed it since\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}
