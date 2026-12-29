package e2e

import (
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
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "20s"); !strings.Contains(out, "api: done\ntried 1\n") {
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
