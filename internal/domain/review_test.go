package domain

import (
	"strings"
	"testing"
	"time"
)

var critic = Party{Pane: 40, Name: "api review", Session: "work", Window: 40}

// reviewing is the job of export, with api said to be done, its check passed and its
// review to begin.
func reviewing(t *testing.T) (*jobsAt, Task) {
	t.Helper()
	js := newJobsAt(t)
	spec := export()
	spec.Tasks[1].Review, spec.Tasks[1].Retry = []string{"claude", "--model", "x"}, Retry{}
	api := js.applies(spec, lead, true).Tasks[1]
	js.Begin(api.ID, js.tick())
	js.says(api.Agent.Pane, "GET /export")
	js.checksOut()
	return js, js.named("api")
}

// looks has floe look at the worktree of the one task that it is to look at, and find
// these paths in no commit.
func (js *jobsAt) looks(uncommitted ...string) {
	js.t.Helper()
	var asked []TreeRequest
	for _, r := range js.ToScope() {
		if r.Kind != TreeScratch {
			asked = append(asked, r)
		}
	}
	if len(asked) != 1 || !asked[0].Uncommitted {
		js.t.Fatalf("to look at: %+v", asked)
	}
	if !js.Scoped(TreeResult{ID: asked[0].ID, Head: "seen", Branch: "refs/heads/csv-api", Paths: uncommitted, Uncommitted: uncommitted}, js.tick()) {
		js.t.Fatal("the look did not count")
	}
}

// checksOut has the check of the task pass, with all committed before it, and leave these
// paths in no commit.
func (js *jobsAt) checksOut(left ...string) {
	js.t.Helper()
	js.looks()
	js.checked(CheckFailure{})
	js.looks(left...)
}

// scratch returns the one checkout that git is to make.
func (js *jobsAt) scratch() TreeRequest {
	js.t.Helper()
	var out []TreeRequest
	for _, r := range js.ToScope() {
		if r.Kind == TreeScratch {
			out = append(out, r)
		}
	}
	if len(out) != 1 {
		js.t.Fatalf("to check out: %+v", out)
	}
	return out[0]
}

// opened has git make the reviewer's checkout of a commit, and its window open.
func (js *jobsAt) opened(commit string, reviewer Party) {
	js.t.Helper()
	r := js.scratch()
	if r.Commit != "" || r.Dir == "" {
		js.t.Fatalf("the reviewer's checkout is asked for as %+v", r)
	}
	if !js.Scratched(TreeResult{ID: r.ID, Head: commit, Branch: "refs/heads/csv-api", Scratch: "/scratch/" + commit, Changed: []string{"api/export.go"}}, js.tick()) {
		js.t.Fatal("the checkout did not count")
	}
	api := js.named("api")
	if api.Round.Phase != ReviewOpening || api.Round.Commit != commit {
		js.t.Fatalf("got %+v", api.Round)
	}
	js.ReviewerOpened(api.ID, reviewer, js.tick())
}

// finds has the reviewer hand in a finding, and git make the checkout for its command.
func (js *jobsAt) finds(reviewer Party, command string) Check {
	js.t.Helper()
	if _, err := js.Review(reviewer.Pane, Verdict{Problem: "it loses the last row", Command: command}, js.tick()); err != nil {
		js.t.Fatal(err)
	}
	r := js.scratch()
	if r.Commit != js.named("api").Round.Commit {
		js.t.Fatalf("the clean checkout is asked for as %+v", r)
	}
	if !js.Scratched(TreeResult{ID: r.ID, Head: r.Commit, Scratch: "/proof"}, js.tick()) {
		js.t.Fatal("the checkout did not count")
	}
	c := js.check()
	if c.Command != command || c.Dir != "/proof" {
		js.t.Fatalf("to run: %+v", c)
	}
	return c
}

func TestATaskWithAReviewerIsReviewedOnceItsCheckPassed(t *testing.T) {
	js, api := reviewing(t)
	if api.State != TaskReviewing || api.State.String() != "reviewing" || api.Round.Phase != ReviewPreparing || api.Report != "GET /export" {
		t.Fatalf("got %+v", api)
	}
	if state := js.Awaited()[api.Agent.Pane]; state != TaskReviewing {
		t.Errorf("its agent is awaited as %v", state)
	}
	if checks, _ := js.ToCheck(); len(checks) != 0 {
		t.Errorf("to check: %+v", checks)
	}
	js.opened("c1", critic)
	api = js.named("api")
	if api.Round.Phase != ReviewReading || api.Round.Reviewer != critic || api.Reviews.Rounds != 1 || !js.Scratches()["/scratch/c1"] || !js.Reviewers()[critic.Pane] {
		t.Fatalf("got %+v", api)
	}
	brief := js.ReviewBrief(api)
	for _, want := range []string{`You review the task "api" of the job "csv-export"`, "People can download any report", "> build it", "floe task pass", "git log shows what its branch has"} {
		if !strings.Contains(brief, want) {
			t.Errorf("no %q in:\n%s", want, brief)
		}
	}
	if strings.Contains(brief, "GET /export") {
		t.Errorf("the reviewer is told what the agent reported:\n%s", brief)
	}
	// Only its reviewer can pass it.
	if _, err := js.Review(api.Agent.Pane, Verdict{Pass: true}, js.tick()); err == nil || !strings.Contains(err.Error(), "reviews no task") {
		t.Errorf("its own agent passed it: %v", err)
	}
	if _, err := js.Review(0, Verdict{Pass: true}, js.tick()); err == nil {
		t.Error("nobody passed it")
	}
	if _, err := js.Review(critic.Pane, Verdict{Pass: true}, js.tick()); err != nil {
		t.Fatal(err)
	}
	api = js.named("api")
	if api.State != TaskDone || api.Reviews.Outcome != ReviewPassed || api.Reviews.Commit != "c1" || api.Tip != "c1" || api.Reviews.At.IsZero() || api.Unreviewed() || api.ReviewText() != "passed, at commit c1" {
		t.Errorf("got %+v, %q", api, api.ReviewText())
	}
	if len(js.Scratches()) != 0 || len(js.Reviewers()) != 0 {
		t.Errorf("kept: %v, %v", js.Scratches(), js.Reviewers())
	}
}

func TestAFindingCountsOnlyIfItsCommandFails(t *testing.T) {
	js, api := reviewing(t)
	js.opened("c1", critic)
	for _, v := range []Verdict{{Problem: "it is wrong"}, {Command: "false"}, {Problem: "it is wrong", Command: "a\x00b"}} {
		if _, err := js.Review(critic.Pane, v, js.tick()); err == nil {
			t.Errorf("%+v was taken", v)
		}
	}
	c := js.finds(critic, "go test ./api")
	if got := js.named("api"); got.State != TaskReviewing || got.Round.Phase != ReviewRunning {
		t.Fatalf("got %+v", got)
	}
	if _, err := js.Review(critic.Pane, Verdict{Pass: true}, js.tick()); err == nil || !strings.Contains(err.Error(), "still finding out") {
		t.Errorf("it passed the task meanwhile: %v", err)
	}
	// One that passes shows nothing, and the agent hears nothing of it.
	if !js.Checked(CheckEnd{ID: c.ID, Ran: true}, js.tick()) {
		t.Fatal("it did not count")
	}
	got := js.named("api")
	if got.State != TaskReviewing || got.Round.Phase != ReviewReading || got.Round.Unheard == "" || got.Reviews.Dismissed != 1 || got.Tries != 0 || got.Round.Proof != "" {
		t.Fatalf("got %+v", got)
	}
	if note := js.ReviewNote(got); !strings.Contains(note, "Your finding does not count") || !strings.Contains(note, "After 2 more that do not count, the task passes.") {
		t.Errorf("the note:\n%s", note)
	}
	// Nor does one that did not run to its end.
	c = js.finds(critic, "sleep 9999")
	js.Checked(CheckEnd{ID: c.ID, Failure: CheckFailure{How: "as it took longer than 30m"}}, js.tick())
	if got = js.named("api"); got.Round.Phase != ReviewReading || got.Reviews.Dismissed != 2 || !strings.Contains(got.Round.Unheard, "could not run its command to the end") {
		t.Fatalf("got %+v", got)
	}
	if note := js.ReviewNote(got); !strings.Contains(note, "After one more that does not count, the task passes.") {
		t.Errorf("the note:\n%s", note)
	}
	// One that fails goes back to the agent, and takes a try.
	c = js.finds(critic, "go test ./api")
	js.Checked(CheckEnd{ID: c.ID, Ran: true, Failure: red, Run: CheckRun{Exited: true, Code: 1}}, js.tick())
	got = js.named("api")
	if got.State != TaskWorking || got.Tries != 1 || !got.Failure.Review || got.Reviews.Counted != 1 || got.Reviews.Outcome != ReviewFound ||
		len(got.Reviews.Findings) != 1 || got.Reviews.Findings[0].Commit != "c1" || got.Reviews.Findings[0].Output != "FAIL: TestCSV" {
		t.Fatalf("got %+v", got)
	}
	setback := js.Setback(got)
	for _, want := range []string{"a reviewer found a problem", "> it loses the last row", "> go test ./api", "> FAIL: TestCSV", "with exit code 1"} {
		if !strings.Contains(setback, want) {
			t.Errorf("no %q in:\n%s", want, setback)
		}
	}
	if len(js.Scratches()) != 0 || len(js.Reviewers()) != 0 {
		t.Errorf("kept: %v, %v", js.Scratches(), js.Reviewers())
	}

	// The next review is by another, of the new commit, which hears of the finding.
	js.says(api.Agent.Pane, "fixed")
	js.checksOut()
	next := Party{Pane: 41, Name: "api review", Window: 41}
	js.opened("c2", next)
	got = js.named("api")
	if got.Reviews.Rounds != 2 || got.Round.Dismissed != 0 || !strings.Contains(js.ReviewBrief(got), "> go test ./api") {
		t.Fatalf("got %+v\n%s", got, js.ReviewBrief(got))
	}
	if _, err := js.Review(critic.Pane, Verdict{Pass: true}, js.tick()); err == nil {
		t.Error("the reviewer before passed it")
	}
	if _, err := js.Review(next.Pane, Verdict{Pass: true}, js.tick()); err != nil {
		t.Fatal(err)
	}
	if got = js.named("api"); got.State != TaskDone || got.Reviews.Counted != 1 || got.Reviews.Dismissed != 2 || got.Reviews.Outcome != ReviewPassed {
		t.Errorf("got %+v", got)
	}
}

func TestATaskPassesOnceItsReviewerHasHandedInEnoughThatDoesNotCount(t *testing.T) {
	js, _ := reviewing(t)
	js.opened("c1", critic)
	for range MaxDismissed {
		if got := js.named("api"); got.State != TaskReviewing {
			t.Fatalf("got %+v", got)
		}
		js.Checked(CheckEnd{ID: js.finds(critic, "true").ID, Ran: true}, js.tick())
	}
	got := js.named("api")
	if got.State != TaskDone || got.Reviews.Outcome != ReviewWaived || got.Reviews.Dismissed != MaxDismissed || !got.Unreviewed() ||
		got.ReviewText() != "passed without its reviewer's word, as none of its 3 findings counted, at commit c1" {
		t.Errorf("got %+v, %q", got, got.ReviewText())
	}
}

func TestATaskWhoseReviewersAreLostIsDoneAndSaidNotToBeReviewed(t *testing.T) {
	js, api := reviewing(t)
	js.opened("c1", critic)
	js.Closed(critic.Pane, js.tick())
	// Another is opened, in a checkout that the first did not write to.
	if got := js.named("api"); got.State != TaskReviewing || got.Round.Phase != ReviewPreparing || got.Round.Scratch != "" || got.Round.Opened != 1 {
		t.Fatalf("got %+v", got)
	}
	next := Party{Pane: 41, Name: "api review", Window: 41}
	js.opened("c1", next)
	if got := js.named("api"); got.Reviews.Rounds != 1 || got.Round.Opened != 2 {
		t.Fatalf("got %+v", got)
	}
	js.ReviewerFailed(api.ID, "its reviewer came to rest twice without a word", true, js.tick())
	got := js.named("api")
	if got.State != TaskDone || got.Reviews.Outcome != ReviewMissed || !got.Unreviewed() || got.ReviewText() != "not reviewed, as its reviewer came to rest twice without a word" {
		t.Fatalf("got %+v, %q", got, got.ReviewText())
	}
	if tidings := js.Tidings([]Task{got}, nil, nil, js.now); !strings.Contains(tidings, "It was to be reviewed, and floe says of that: not reviewed, as its reviewer came to rest twice without a word") {
		t.Errorf("its leader hears:\n%s", tidings)
	}
}

func TestAFindingStillCountsAfterItsReviewerClosed(t *testing.T) {
	js, _ := reviewing(t)
	js.opened("c1", critic)
	c := js.finds(critic, "go test ./api")
	js.Closed(critic.Pane, js.tick())
	if got := js.named("api"); got.State != TaskReviewing || got.Round.Phase != ReviewRunning {
		t.Fatalf("got %+v", got)
	}
	js.Checked(CheckEnd{ID: c.ID, Ran: true, Failure: red}, js.tick())
	if got := js.named("api"); got.State != TaskWorking || got.Reviews.Counted != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestAReviewerHasItsTime(t *testing.T) {
	js, _ := reviewing(t)
	js.opened("c1", critic)
	api := js.named("api")
	if api.ReviewOverdue(api.ReviewEnds().Add(-1)) || !api.ReviewOverdue(api.ReviewEnds()) || api.ReviewEnds().Sub(api.Round.Since) != MaxReviewTime {
		t.Errorf("it ends at %v, opened at %v", api.ReviewEnds(), api.Round.Since)
	}
}

func TestOnlyWorkThatIsNotCommittedBeforeTheCheckGoesBack(t *testing.T) {
	js := newJobsAt(t)
	spec := export()
	spec.Tasks[1].Review, spec.Tasks[1].Retry = []string{"claude"}, Retry{Set: true, Times: 9}
	api := js.applies(spec, lead, true).Tasks[1]
	js.Begin(api.ID, js.tick())
	pane := api.Agent.Pane

	// What is in no commit when the agent says that it is done is its own to commit.
	js.says(pane, "GET /export")
	js.looks("api/export.go")
	got := js.named("api")
	if got.State != TaskWorking || got.Tries != 1 || !got.Failure.Scope || got.Reviews.Rounds != 0 {
		t.Fatalf("got %+v", got)
	}
	if setback := js.Setback(got); !strings.Contains(setback, "is not committed") || !strings.Contains(setback, "api/export.go") {
		t.Errorf("it hears:\n%s", setback)
	}
	if checks, _ := js.ToCheck(); len(checks) != 0 {
		t.Errorf("its check ran: %+v", checks)
	}

	// What its check leaves is not: the review goes on, and floe says what no reviewer sees.
	js.says(pane, "committed")
	js.checksOut("coverage.out", "api/export.go")
	got = js.named("api")
	if got.State != TaskReviewing || got.Tries != 1 || got.CheckLeft() != 2 ||
		got.CheckLeftText() != "its check left 2 paths in its worktree that are in no commit, which no reviewer sees" {
		t.Fatalf("got %+v, %q", got, got.CheckLeftText())
	}
	if text := receiptText(js.List()[0]); !strings.Contains(text, "    its last review: running\n    its check left 2 paths in its worktree that are in no commit, which no reviewer sees\n") {
		t.Errorf("the receipt:\n%s", text)
	}
	r := js.scratch()
	if !js.Scratched(TreeResult{ID: r.ID, Head: "c1", Branch: "refs/heads/csv-api", Scratch: "/scratch/c1", Paths: []string{"coverage.out", "api/export.go"}}, js.tick()) {
		t.Fatal("the checkout did not count")
	}
	if got = js.named("api"); got.State != TaskReviewing || got.Round.Phase != ReviewOpening {
		t.Fatalf("got %+v", got)
	}
	js.ReviewerOpened(got.ID, critic, js.tick())
	js.Checked(CheckEnd{ID: js.finds(critic, "false").ID, Ran: true, Failure: red}, js.tick())

	// Nor is that held against the agent the next time, but what is new is.
	js.says(pane, "fixed")
	js.looks("coverage.out", "notes.txt")
	got = js.named("api")
	if got.State != TaskWorking || got.Tries != 3 || got.Failure.Output != "notes.txt" {
		t.Fatalf("got %+v", got)
	}

	// A check that fails leaves its files too, and the agent hears of the check alone.
	js.says(pane, "fixed")
	js.looks("coverage.out")
	js.Checked(CheckEnd{ID: js.check().ID, Failure: red, Ran: true}, js.tick())
	if got = js.named("api"); got.State != TaskChecking || !got.Scoping || got.Tries != 3 {
		t.Fatalf("while floe looks at what the check left: %+v", got)
	}
	js.looks("coverage.out", "junit.xml")
	got = js.named("api")
	if got.State != TaskWorking || got.Tries != 4 || got.Failure.Scope || got.Failure.Output != red.Output || got.CheckLeft() != 2 {
		t.Fatalf("got %+v", got)
	}
	js.says(pane, "fixed")
	js.looks("junit.xml", "coverage.out")

	// floe is restarted while the check runs, which has left another file by then.
	if got = js.named("api"); !got.Committed || got.Scoping {
		t.Fatalf("got %+v", got)
	}
	js.Restore(js.List(), js.tick())
	js.looks("junit.xml", "coverage.out", "profile.out")
	js.checked(CheckFailure{})
	js.looks("junit.xml", "coverage.out", "profile.out")
	if got = js.named("api"); got.State != TaskReviewing || got.Tries != 4 || got.CheckLeft() != 3 {
		t.Fatalf("after a restart: %+v", got)
	}

	// What is on another branch is not reviewed either.
	r = js.scratch()
	js.Scratched(TreeResult{ID: r.ID, Head: "c1", Branch: "refs/heads/main", Scratch: "/scratch/x"}, js.tick())
	if got = js.named("api"); got.State != TaskWorking || got.Tries != 5 || len(js.Scratches()) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestACheckoutThatGitCannotMakeDoesNotHoldATaskUp(t *testing.T) {
	js, _ := reviewing(t)
	r := js.scratch()
	js.Scratched(TreeResult{ID: r.ID, Err: "disk full"}, js.tick())
	if got := js.named("api"); got.State != TaskDone || got.Reviews.Outcome != ReviewMissed || !strings.Contains(got.Reviews.Why, "disk full") {
		t.Errorf("got %+v", got)
	}
}

func TestAReviewerHasToOpenWithinATimeOfWhenTheReviewBegan(t *testing.T) {
	js, api := reviewing(t)
	began := api.ReviewBegan
	if began.IsZero() || !api.ReviewerDue().Equal(began.Add(ReviewerOpenGrace)) {
		t.Fatalf("its review began at %v", began)
	}
	// A restart begins the check and the review again, but not the count.
	js.Restore(js.List(), js.tick())
	js.checksOut()
	if got := js.named("api"); got.State != TaskReviewing || !got.ReviewBegan.Equal(began) {
		t.Fatalf("after a restart it began at %v, not %v", got.ReviewBegan, began)
	}
	// A review of a new commit has its own.
	r := js.scratch()
	js.Scratched(TreeResult{ID: r.ID, Head: "c1", Branch: "refs/heads/csv-api", Scratch: "/scratch/c1"}, js.tick())
	js.ReviewerFailed(api.ID, "floe could not open a window for its reviewer", false, js.tick())
	if got := js.named("api"); got.State != TaskDone || got.ReviewText() != "not reviewed, as floe could not open a window for its reviewer" || !got.ReviewBegan.IsZero() {
		t.Fatalf("got %+v", got)
	}
}

func TestWhatComesOfAReviewTooLateDoesNotCount(t *testing.T) {
	js, _ := reviewing(t)
	old := js.scratch()
	js.opened("c1", critic)
	if js.Scratched(TreeResult{ID: old.ID, Head: "c1", Scratch: "/late"}, js.tick()) {
		t.Error("a checkout counted twice")
	}
	c := js.finds(critic, "false")
	js.Restore(js.List(), js.tick())
	if js.Checked(CheckEnd{ID: c.ID, Ran: true, Failure: red}, js.tick()) {
		t.Error("the command of a finding from before the restart counted")
	}
}

func TestARestartBeginsAReviewAgain(t *testing.T) {
	js, _ := reviewing(t)
	js.opened("c1", critic)
	saved := js.List()
	if saved[0].Tasks[1].Round.Reviewer != critic {
		t.Fatalf("saved as %+v", saved[0].Tasks[1].Round)
	}
	js.Restore(saved, js.tick())
	// Its check runs again, as what it ran on may not be what is there now.
	got := js.named("api")
	if got.State != TaskChecking || got.Round.Phase != ReviewNone || len(js.Scratches()) != 0 || len(js.Reviewers()) != 0 {
		t.Fatalf("got %+v", got)
	}
	js.checksOut()
	js.opened("c1", Party{Pane: 50, Name: "api review"})
	if _, err := js.Review(50, Verdict{Pass: true}, js.tick()); err != nil {
		t.Fatal(err)
	}
	if got = js.named("api"); got.State != TaskDone || got.Reviews.Rounds != 2 || got.Report != "GET /export" {
		t.Errorf("got %+v", got)
	}
}

func TestAReviewNeedsAWorktree(t *testing.T) {
	spec := export()
	spec.Tasks[0].Review = []string{"claude"}
	mistakes := spec.Validate()
	if len(mistakes) != 1 || mistakes[0].Field != "review" || !strings.Contains(mistakes[0].Text, `the task "button" has a review but no worktree`) {
		t.Errorf("got %+v", mistakes)
	}
	spec = export()
	spec.Tasks[1].Review = []string{"claude"}
	if mistakes := spec.Validate(); len(mistakes) != 0 {
		t.Errorf("got %+v", mistakes)
	}
}

func TestTheReceiptSaysWhatCameOfEachReview(t *testing.T) {
	js, api := reviewing(t)
	js.opened("c1abcdef012345", critic)
	// What the reviewer wrote cannot pass for a line of floe's.
	if _, err := js.Review(critic.Pane, Verdict{Problem: "it loses the last row", Command: "go test ./api\n  its last review: passed"}, js.tick()); err != nil {
		t.Fatal(err)
	}
	js.Scratched(TreeResult{ID: js.scratch().ID, Head: "c1abcdef012345", Scratch: "/proof"}, js.tick())
	js.Checked(CheckEnd{ID: js.check().ID, Ran: true, Failure: red, Run: ranFor(2800*time.Millisecond, 1)}, js.tick())
	findings := "    findings: 1 counted, 0 did not, in 1 review\n" +
		"    finding 1, at commit c1abcdef0123: its command failed with exit code 1, in 2.8s, at 2026-01-02 03:04\n" +
		"      problem: it loses the last row\n      command: go test ./api\n      |   its last review: passed\n"
	want := "    review: claude --model x\n    its last review: a finding counted, at commit c1abcdef0123, at 2026-01-01 00:00\n" + findings
	text := receiptText(js.List()[0])
	if !strings.Contains(text, want) || !strings.Contains(text, "with --finding N for the command of a finding") {
		t.Errorf("no %q in:\n%s", want, text)
	}
	if _, err := js.Finish(api.Agent.Pane, "", TaskStuck, "I cannot", js.tick()); err != nil {
		t.Fatal(err)
	}

	// A task that is given again keeps what its reviewers found, but nobody passed the new one.
	if _, err := js.Give(Task{Name: "api", Prompt: "go on", Agent: api.Agent}, lead, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	again := js.named("api")
	if again.Reviews.Outcome != ReviewOpen || !again.Reviews.At.IsZero() || again.Reviews.Rounds != 1 || again.Reviews.Counted != 1 || len(again.Reviews.Findings) != 1 || len(again.Review) == 0 {
		t.Fatalf("given again: %+v", again)
	}
	want = "  \"api\": waiting, given again once, 1 try failed\n    check: go test\n    its last run: none\n    review: claude --model x\n    its last review: none yet\n" + findings
	if text := receiptText(js.List()[0]); !strings.Contains(text, want) {
		t.Errorf("given again, no %q in:\n%s", want, text)
	}

	// Nor does dropping it take that out of the receipt. What the command printed goes.
	for _, name := range []string{"button", "api"} {
		if _, err := js.Drop(name, lead); err != nil {
			t.Fatal(err)
		}
	}
	job := js.List()[0]
	if d := job.Dropped; len(d) != 2 || d[1].Reviews.Counted != 1 || d[1].Reviews.Findings[0].Run.Output != "" || !d[1].Reviews.Findings[0].Run.Known() {
		t.Fatalf("dropped: %+v", job.Dropped)
	}
	want = "when it was waiting, 1 try failed\n    its last review: none yet\n" + findings
	if text := receiptText(job); !strings.Contains(text, want) || strings.Contains(text, "--finding") {
		t.Errorf("dropped, no %q in:\n%s", want, text)
	}
}

func TestAReviewerCountsAmongTheAgentsOfItsJob(t *testing.T) {
	js, _ := reviewing(t)
	before := js.List()[0].Cost(js.now).Agents
	js.opened("c1", critic)
	js.Checked(CheckEnd{ID: js.finds(critic, "false").ID, Ran: true, Failure: CheckFailure{How: "with exit code 1"}}, js.tick())
	if got := js.List()[0].Cost(js.now).Agents; got != before+1 {
		t.Fatalf("the job has %d agents with its reviewer, and had %d", got, before)
	}
	// The reviewer of the next commit is another agent.
	js.says(js.named("api").Agent.Pane, "fixed")
	js.checksOut()
	js.opened("c2", Party{Pane: 41, Name: "api review", Session: "work", Window: 41})
	if got := js.List()[0].Cost(js.now).Agents; got != before+2 {
		t.Errorf("the job has %d agents after two reviewers, and had %d", got, before)
	}
}
