package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

func proofText(j Job) string {
	var b strings.Builder
	for _, l := range j.Proof() {
		b.WriteString(strings.TrimRight(strings.Repeat("  ", l.Indent)+l.Text, " ") + "\n")
	}
	return b.String()
}

func TestAProofSaysHowMuchOfAJobFloeSawItself(t *testing.T) {
	at := time.Date(2026, 1, 2, 15, 4, 0, 0, time.UTC)
	job := Job{
		Name: "csv export", Leader: Party{Pane: 1, Name: heard.Outside("lead")},
		Criteria: []Criterion{
			{CriterionSpec: CriterionSpec{Name: "endpoint", Says: "GET /export returns the report as CSV", Check: "go test ./api/... -run Export", Before: BeforeFails}, State: CheckOver, Trial: ranFor(2*time.Second, 1), Run: ranFor(time.Second, 0)},
			{CriterionSpec: CriterionSpec{Name: "tests", Check: "make test", Before: BeforePasses}, State: CheckOver, Trial: ranFor(2*time.Second, 0), Run: ranFor(time.Second, 0)},
			{CriterionSpec: CriterionSpec{Name: "lint", Check: "make lint"}, State: CheckOver, Run: ranFor(time.Second, 0)},
			{CriterionSpec: CriterionSpec{Name: "wording", Says: "An error reads as the others do,\nshown: \"wording\""}},
			{CriterionSpec: CriterionSpec{Name: "docs", Check: "make docs", Before: BeforePasses}, State: CheckFailed, Failure: CheckFailure{How: "with exit code 2"}, Run: ranFor(time.Second, 2)},
		},
		Tasks: []Task{
			{Name: "api", State: TaskDone, Check: "go test", Run: ranFor(time.Second, 0), Review: []string{"claude"}, Reviews: Reviews{Rounds: 2, Counted: 1, Outcome: ReviewPassed, Commit: "beef", Findings: []Finding{{Commit: "c0ffee"}}}},
			{Name: "button", State: TaskDone},
		},
		Dropped: []Dropped{{At: at, Name: "gone", State: TaskStuck}},
	}
	want := `Proof of "csv export": 4 of 8 shown, 2 on someone's word, 1 failed, 1 dropped
  by floe alone, from what it ran and saw itself: floe job show 'csv export' has all of it

shown: "endpoint"
  says: GET /export returns the report as CSV
  runs: go test ./api/... -run Export
  failed before the work, and passes now
shown: "tests"
  runs: make test
  passed before the work, and passes now
shown: "lint"
  runs: make lint
  passes now, but was not run before the work
on someone's word: "wording"
  says: An error reads as the others do,
  | shown: "wording"
  no check, so for its leader or you to judge
failed: "docs"
  runs: make docs
  passed before the work, and now: failed with exit code 2
shown: task "api" - its check passed when it was done, and its reviewer passed it after 1 finding
on someone's word: task "button" - no check, so done on its agent's word
dropped: task "gone"
`
	if got := proofText(job); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := proofText(job); again != want {
		t.Errorf("a second time:\n%s", again)
	}
	if proof, receipt := len(job.Proof()), len(job.Receipt(time.UTC)); proof >= receipt {
		t.Errorf("the proof has %d lines, and the receipt %d", proof, receipt)
	}
}

func TestATaskIsShownOnlyByWhatFloeSaw(t *testing.T) {
	at := time.Date(2026, 1, 2, 15, 4, 0, 0, time.UTC)
	all := []string{"e2e/**"}
	clean := Looked{At: at, Clean: true, Frozen: all}
	good := Task{Name: "api", State: TaskDone, Check: "go test", Run: ranFor(time.Second, 0), Base: "c0ffee", Begun: at, Looked: clean,
		Review: []string{"claude"}, Reviews: Reviews{Rounds: 1, Outcome: ReviewPassed, Commit: "beef"}}
	for name, tc := range map[string]struct {
		change func(*Task)
		want   string
	}{
		"as it should be": {func(*Task) {}, "shown: task \"api\" - its check passed when it was done, and its reviewer passed it\n"},
		"after findings": {func(t *Task) { t.Reviews.Counted, t.Reviews.Findings = 2, []Finding{{Commit: "a"}, {Commit: "b"}} },
			"shown: task \"api\" - its check passed when it was done, and its reviewer passed it after 2 findings\n"},
		"put back": {func(t *Task) { t.Breaches.Frozen = 1 },
			"shown: task \"api\" - its check passed when it was done, and its reviewer passed it. It had changed what it may not, and put that back\n"},
		"not put back": {func(t *Task) { t.Breaches.Touches, t.Looked.Clean = 1, false }, "failed: task \"api\" - changed what it may not, and floe has not seen that put back\n"},
		"more frozen since": {func(t *Task) { t.Looked.Frozen = nil },
			"on someone's word: task \"api\" - its check passed when it was done, but floe has not looked whether it changed what it may not\n"},
		"never looked at": {func(t *Task) { t.Looked, t.Base = Looked{}, "" },
			"on someone's word: task \"api\" - its check passed when it was done, but floe has not looked whether it changed what it may not\n"},
		"waived": {func(t *Task) { t.Reviews.Outcome = ReviewWaived },
			"failed: task \"api\" - passed without its reviewer's word, as none of its 3 findings counted, at commit beef\n"},
		"missed": {func(t *Task) { t.Reviews.Outcome, t.Reviews.Why = ReviewMissed, "its window closed" },
			"failed: task \"api\" - not reviewed, as its window closed\n"},
		"passed as it was": {func(t *Task) { t.Reviews.Counted, t.Reviews.Findings = 1, []Finding{{Commit: "beef"}} },
			"failed: task \"api\" - a reviewer passed it at the same commit in which floe saw the command of a finding fail\n"},
		"waived after a finding": {func(t *Task) { t.Reviews.Counted, t.Reviews.Outcome = 1, ReviewWaived },
			"failed: task \"api\" - 1 finding counted, and no reviewer has passed it since. Its last review: passed without its reviewer's word, as none of its 3 findings counted, at commit beef\n"},
		"its review taken out": {func(t *Task) { t.Review, t.Reviews = nil, Reviews{Rounds: 2, Counted: 2} },
			"failed: task \"api\" - 2 findings counted, and no reviewer has passed it since\n"},
		"no check, but a review": {func(t *Task) { t.Check, t.Run = "", CheckRun{} }, "on someone's word: task \"api\" - no check, so done on the word of its agent and its reviewer\n"},
		"no run kept":            {func(t *Task) { t.Run = CheckRun{} }, "on someone's word: task \"api\" - floe has no run of its check, so done on its agent's word\n"},
		"stuck":                  {func(t *Task) { t.State = TaskStuck }, "not done: task \"api\" - stuck\n"},
		"stopped":                {func(t *Task) { t.State = TaskStopped }, "not done: task \"api\" - stopped\n"},
		"reviewing":              {func(t *Task) { t.State = TaskReviewing }, "not done: task \"api\" - reviewing\n"},
	} {
		task := good
		tc.change(&task)
		got := proofText(Job{Name: "x", Frozen: all, Tasks: []Task{task}})
		if !strings.HasSuffix(got, "\n\n"+tc.want) {
			t.Errorf("%s: no %q at the end of:\n%s", name, tc.want, got)
		}
		if shown := strings.Contains(got, ": 1 of 1 shown\n"); shown != strings.HasPrefix(tc.want, "shown") {
			t.Errorf("%s: it is counted otherwise than it is called:\n%s", name, got)
		}
		if over := !strings.Contains(got, ", which is not over: "); over != (task.State == TaskDone) {
			t.Errorf("%s: whether the job is over:\n%s", name, got)
		}
	}
}

func TestTakingOutAReviewDoesNotTakeItsFindingOutOfTheProof(t *testing.T) {
	js, api := found(t)
	if _, err := js.Finish(api.Agent.Pane, "", TaskStuck, heard.Outside("It is right as it is"), js.tick()); err != nil {
		t.Fatal(err)
	}
	if _, err := js.Give(Task{Name: "api", Prompt: "build it", Agent: api.Agent}, lead, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	spec := export()
	spec.Tasks[1].Retry, spec.Tasks[1].Check = Retry{}, "true"
	js.applies(spec, Party{}, false)
	again := js.named("api")
	js.Begin(again.ID, js.tick())
	js.says(again.Agent.Pane, "as it was")
	if !js.Checked(CheckEnd{ID: js.check().ID, Ran: true, Run: ranFor(time.Second, 0)}, js.tick()) {
		t.Fatal("the check did not count")
	}
	if got := js.named("api"); got.State != TaskDone || len(got.Review) != 0 {
		t.Fatalf("got %+v", got)
	}
	if got := proofText(js.List()[0]); !strings.Contains(got, "\nfailed: task \"api\" - 1 finding counted, and no reviewer has passed it since\n") {
		t.Errorf("the proof:\n%s", got)
	}
}

func TestAJobThatIsNotOverHasAProofThatSaysSo(t *testing.T) {
	js := newJobsAt(t)
	js.trials = map[string]Trial{"export": failed, "tests": passed}
	js.applies(withCriteria(), Party{}, false)
	job := js.List()[0]
	got := proofText(job)
	for _, want := range []string{
		`Proof of "csv-export", which is not over: 0 of 5 shown, 1 on someone's word, 4 not done` + "\n",
		"not done: \"export\"\n", "  failed before the work, and has not run on the finished work yet\n", "  passed before the work, and has not run on the finished work yet\n",
		"no check, so for you to judge\n", "not done: task \"api\" - waiting\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}

	js.finish()
	js.check()
	if got := proofText(js.List()[0]); !strings.Contains(got, ", which is not over: ") || !strings.Contains(got, "  failed before the work, and is running now\n") {
		t.Errorf("while its checks run:\n%s", got)
	}

	// A run from before there was more to do shows nothing of the work as it is.
	early := Job{Name: "x", Criteria: []Criterion{{CriterionSpec: CriterionSpec{Check: "true"}, State: CheckOver, Run: ranFor(time.Second, 0)}}, Tasks: []Task{{Name: "more"}}}
	if got := proofText(early); !strings.Contains(got, ": 0 of 2 shown, 2 not done\n") || !strings.Contains(got, "\nnot done: the job's one check\n") {
		t.Errorf("with a task to come:\n%s", got)
	}
	if got := proofText(Job{Name: "x"}); got != "Proof of \"x\", which is not over: it has nothing to show yet\n" {
		t.Errorf("without anything: %q", got)
	}
	old := Job{Name: "x", Criteria: []Criterion{{CriterionSpec: CriterionSpec{Check: "true"}, State: CheckOver}}, Tasks: []Task{{Name: "api", State: TaskDone}}}
	if got := proofText(old); !strings.Contains(got, ": 0 of 2 shown, 2 on someone's word\n") {
		t.Errorf("a job of which floe kept no run:\n%s", got)
	}
}

func TestAProofStaysShortAndNobodysWordsPassForFloes(t *testing.T) {
	long := strings.Repeat("x", maxProofLine+1)
	job := Job{Name: "x", DroppedLost: 2, Criteria: []Criterion{
		{CriterionSpec: CriterionSpec{Name: "a\": shown", Says: "one\ntwo\u202e\n\nshown: all", Check: long}},
	}}
	for range maxProofDropped + 1 {
		job.Dropped = append(job.Dropped, Dropped{Name: "d"})
	}
	got := proofText(job)
	for _, want := range []string{
		`not done: "a\": shown"` + "\n  says: one\n  | two\n  which goes on: floe job show has all of it\n  runs: " + strings.Repeat("x", maxProofLine-1) + "…\n  which goes on: floe job show has all of it\n",
		"\ndropped: tasks " + strings.Repeat(`"d", `, maxProofDropped-1) + "\"d\" and 3 before\n", ", 13 dropped\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if got := proofText(Job{Name: "x", DroppedLost: 1}); !strings.Contains(got, ": 0 of 1 shown, 1 dropped\n") || !strings.HasSuffix(got, "\ndropped: 1 task\n") {
		t.Errorf("with only the count of one that was dropped:\n%s", got)
	}
}
