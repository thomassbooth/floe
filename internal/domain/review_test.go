package domain

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

var critic = Party{Pane: 40, Name: heard.Outside("api review"), Session: "work", Window: 40}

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
	if api.State != TaskReviewing || api.State.String() != "reviewing" || api.Round.Phase != ReviewPreparing || api.Report.ForUser() != "GET /export" {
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
	// Its reviewer stays, in its folder, to see what comes of the finding.
	if !js.Scratches()["/scratch/c1"] || len(js.Scratches()) != 1 || !js.Reviewers()[critic.Pane] {
		t.Errorf("kept: %v, %v", js.Scratches(), js.Reviewers())
	}
	if since := receiptText(js.List()[0]); !strings.Contains(since, "      since: no reviewer has passed the task since\n") {
		t.Errorf("the receipt:\n%s", since)
	}

	// The next review is by the same one, of the new commit, in a fresh checkout of it.
	js.says(api.Agent.Pane, "fixed")
	js.checksOut()
	js.again("c2")
	got = js.named("api")
	if got.Reviews.Rounds != 2 || got.Round.Dismissed != 0 || got.Round.Reviewer != critic || !got.Round.Again {
		t.Fatalf("got %+v", got)
	}
	brief := js.ReviewBrief(got)
	for _, want := range []string{
		`[floe] The task "api" of the job "csv-export", which you reviewed: your finding counted`,
		"Its branch csv-api is now at the commit c2.", ": cd /scratch/c2\n", "The checkout of the commit c1, in which you found that, is as you left it: /scratch/c1\n", "and its agent says again that it is done", "git diff c1 HEAD", "> go test ./api", "floe task pass",
	} {
		if !strings.Contains(brief, want) {
			t.Errorf("no %q in:\n%s", want, brief)
		}
	}
	if !js.Scratches()["/scratch/c1"] || !js.Scratches()["/scratch/c2"] {
		t.Errorf("kept: %v", js.Scratches())
	}
	if _, err := js.Review(critic.Pane, Verdict{Pass: true}, js.tick()); err != nil {
		t.Fatal(err)
	}
	got = js.named("api")
	if got.State != TaskDone || got.Reviews.Counted != 1 || got.Reviews.Dismissed != 2 || got.Reviews.Outcome != ReviewPassed || !got.Finder.IsUser() {
		t.Errorf("got %+v", got)
	}
	if fate := got.Reviews.Findings[0].Fate; fate.How != PassedLater || fate.Commit != "c2" || !fate.Same || fate.At.IsZero() {
		t.Errorf("the finding came to %+v", fate)
	}
	if len(js.Scratches()) != 0 || len(js.Reviewers()) != 0 {
		t.Errorf("kept: %v, %v", js.Scratches(), js.Reviewers())
	}
	// It is one agent of the job, however often it reviewed.
	if c := js.cost("csv-export"); c.Agents != 3 {
		t.Errorf("the job counts %+v", c)
	}
	if text := receiptText(js.List()[0]); !strings.Contains(text, "      since: the same reviewer passed the later commit c2, at ") {
		t.Errorf("the receipt:\n%s", text)
	}
}

// again has git make the checkout of a commit for the next review of api, which the
// reviewer that waited for it goes on with.
func (js *jobsAt) again(commit string) {
	js.t.Helper()
	r := js.scratch()
	if !js.Scratched(TreeResult{ID: r.ID, Head: commit, Branch: "refs/heads/csv-api", Scratch: "/scratch/" + commit, Changed: []string{"api/export.go"}}, js.tick()) {
		js.t.Fatal("the checkout did not count")
	}
	if !js.ReviewerKept(js.named("api").ID, js.tick()) {
		js.t.Fatal("no reviewer waited to review it again")
	}
}

// found is reviewing with a finding of critic that counted, at the commit c1.
func found(t *testing.T) (*jobsAt, Task) {
	t.Helper()
	js, api := reviewing(t)
	js.opened("c1", critic)
	js.Checked(CheckEnd{ID: js.finds(critic, "go test ./api").ID, Ran: true, Failure: red, Run: CheckRun{Exited: true, Code: 1}}, js.tick())
	return js, api
}

func TestAnotherReviewerIsOpenedIfTheOneThatFoundSomethingIsGone(t *testing.T) {
	js, api := found(t)
	js.Closed(critic.Pane, js.tick())
	if got := js.named("api"); !got.Finder.IsUser() || len(js.Scratches()) != 0 || len(js.Reviewers()) != 0 {
		t.Fatalf("got %+v", got)
	}
	js.says(api.Agent.Pane, "fixed")
	js.checksOut()
	if js.ReviewerKept(api.ID, js.tick()) {
		t.Fatal("a reviewer that is gone reviews it")
	}
	next := Party{Pane: 41, Name: heard.Outside("api review"), Window: 41}
	js.opened("c2", next)
	got := js.named("api")
	if got.Round.Again || !strings.Contains(js.ReviewBrief(got), "An earlier review of the commit c1 found a problem") {
		t.Fatalf("got %+v\n%s", got, js.ReviewBrief(got))
	}
	if _, err := js.Review(critic.Pane, Verdict{Pass: true}, js.tick()); err == nil {
		t.Error("the reviewer before passed it")
	}
	if _, err := js.Review(next.Pane, Verdict{Pass: true}, js.tick()); err != nil {
		t.Fatal(err)
	}
	if text := receiptText(js.List()[0]); !strings.Contains(text, "      since: another reviewer passed the later commit c2, at ") {
		t.Errorf("the receipt:\n%s", text)
	}
}

func TestAReviewerThatWaitedAndSaysNothingIsReplaced(t *testing.T) {
	js, api := found(t)
	js.says(api.Agent.Pane, "fixed")
	js.checksOut()
	js.again("c2")
	js.ReviewerFailed(api.ID, "its reviewer's turn failed", true, js.tick())
	got := js.named("api")
	if got.State != TaskReviewing || got.Round.Phase != ReviewPreparing || !got.Finder.IsUser() || js.Reviewers()[critic.Pane] {
		t.Fatalf("got %+v", got)
	}
	// And one in whose window no agent runs any more is not waited for.
	js, api = found(t)
	js.ReviewerGone(api.ID)
	if got := js.named("api"); !got.Finder.IsUser() || len(js.Reviewers()) != 0 {
		t.Errorf("got %+v", got)
	}
}

// limited is reviewing for a job that froze test.sh, with api to touch only api.
func limited(t *testing.T) (*jobsAt, Task) {
	t.Helper()
	js := newJobsAt(t)
	spec := export()
	spec.Frozen, spec.Tasks[0].Worktree = []string{"test.sh", "e2e/**"}, "csv-button"
	spec.Tasks[1].Review, spec.Tasks[1].Retry, spec.Tasks[1].Touches = []string{"claude"}, Retry{}, []string{"api/**", "go.mod"}
	api := js.applies(spec, lead, true).Tasks[1]
	js.Begin(api.ID, js.tick())
	js.says(api.Agent.Pane, "GET /export")
	js.checksOut()
	js.opened("c1", critic)
	return js, js.named("api")
}

func TestAReviewerIsToldTheLimitsOfTheTask(t *testing.T) {
	js, api := limited(t)
	brief := js.ReviewBrief(api)
	for _, want := range []string{
		"Frozen for all of the job: test.sh, e2e/**\n", "This task touches only: api/**, go.mod\n",
		"A finding counts only if the task's agent can put it right within these limits.",
		`floe task fail "PROBLEM" --run 'COMMAND' --path PATH`, "goes by your word for the rest",
	} {
		if !strings.Contains(brief, want) {
			t.Errorf("no %q in:\n%s", want, brief)
		}
	}
	if !strings.Contains(js.ReviewReminder(api), "--path PATH") {
		t.Errorf("the reminder:\n%s", js.ReviewReminder(api))
	}
	// One of a task without limits hears nothing of paths.
	js, _ = reviewing(t)
	js.opened("c1", critic)
	if brief := js.ReviewBrief(js.named("api")); strings.Contains(brief, "--path") || strings.Contains(brief, "limits") {
		t.Errorf("it is told:\n%s", brief)
	}
}

func TestAFindingThatGoesAgainstTheLimitsOfTheTaskDoesNotCount(t *testing.T) {
	js, _ := limited(t)
	fail := func(paths ...string) error {
		_, err := js.Review(critic.Pane, Verdict{Problem: "there is no case for three", Command: "grep -q three test.sh", Paths: paths}, js.tick())
		return err
	}
	// It has to say what the agent would have to change, and that is no finding yet.
	for want, paths := range map[string][]string{
		"name with --path each path":              nil,
		"no path from the root of the checkout":   {"../test.sh"},
		`"/tmp/test.sh" is no path from the root`: {"/tmp/test.sh"},
		"--path is empty":                         {" "},
	} {
		if err := fail(paths...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("with %q: %v", paths, err)
		}
	}
	if got := js.named("api"); got.Reviews.Dismissed != 0 || got.Round.Phase != ReviewReading {
		t.Fatalf("got %+v", got)
	}
	// What is frozen, or outside of what the task touches, is not the agent's to change.
	err := fail("./test.sh", "api/export.go", "docs/export.md", "e2e")
	for _, want := range []string{
		"this finding does not count, and floe did not run its command", "> test.sh (frozen)", "> docs/export.md (not in its touches)", "> e2e (frozen)",
		"After 2 more that do not count, the task passes",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("no %q in: %v", want, err)
		}
	}
	if err != nil && strings.Contains(err.Error(), "api/export.go") {
		t.Errorf("it names a path that the task may change: %v", err)
	}
	got := js.named("api")
	if got.State != TaskReviewing || got.Round.Phase != ReviewReading || got.Tries != 0 || got.Reviews.Dismissed != 1 || got.Reviews.Refused != 1 || got.Reviews.Counted != 0 ||
		got.Round.Unheard != "" || len(got.Reviews.Refusals) != 1 || got.Reviews.Refusals[0].Commit != "c1" {
		t.Fatalf("got %+v", got)
	}
	if checks, _ := js.ToCheck(); len(checks) != 0 {
		t.Errorf("floe runs its command: %+v", checks)
	}
	text := receiptText(js.List()[0])
	for _, want := range []string{
		"    findings: 0 counted, 1 did not, in 1 review\n",
		"    refused 1, at commit c1, at 2026-01-01 ", ": it names what the task may not change, by its reviewer's word\n" +
			"      problem: there is no case for three\n      names: test.sh (frozen), docs/export.md (not in its touches), e2e (frozen)\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in the receipt:\n%s", want, text)
		}
	}
	// One that the agent can put right is run as ever, and keeps what it named.
	if err := fail("api", "go.mod"); err != nil {
		t.Fatal(err)
	}
	if got := js.named("api"); got.Round.Phase != ReviewProving || !slices.Equal(got.Round.Finding.Paths, []string{"api", "go.mod"}) {
		t.Fatalf("got %+v", got)
	}
}

func TestATaskPassesOnceItsReviewerOnlyHandsInWhatIsRefused(t *testing.T) {
	js, _ := limited(t)
	var err error
	for range MaxDismissed {
		if got := js.named("api"); got.State != TaskReviewing {
			t.Fatalf("got %+v", got)
		}
		_, err = js.Review(critic.Pane, Verdict{Problem: "no case", Command: "false", Paths: []string{"test.sh"}}, js.tick())
	}
	got := js.named("api")
	if got.State != TaskDone || got.Reviews.Outcome != ReviewWaived || got.Reviews.Refused != MaxDismissed || got.Tries != 0 || !got.Unreviewed() {
		t.Errorf("got %+v", got)
	}
	if err == nil || !strings.Contains(err.Error(), "the task has passed without your word") {
		t.Errorf("the reviewer hears: %v", err)
	}
}

func TestTheReceiptSaysWhatBecameOfAFindingThatWasNotActedOn(t *testing.T) {
	js, api := found(t)
	// Its agent says that it is stuck, and its leader gives the task again.
	if _, err := js.Finish(api.Agent.Pane, "", TaskStuck, heard.Outside("what is\nmissing?"), js.tick()); err != nil {
		t.Fatal(err)
	}
	if text := receiptText(js.List()[0]); !strings.Contains(text, "      since: no reviewer has passed the task since: its agent said that it was stuck\n") {
		t.Errorf("the receipt:\n%s", text)
	}
	if _, err := js.Give(Task{Name: "api", Prompt: "go on", Agent: api.Agent, Dir: api.Dir}, lead, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	again := js.named("api")
	if again.Finder != critic || again.FinderDir != "/scratch/c1" || !js.Reviewers()[critic.Pane] {
		t.Fatalf("the reviewer does not wait for the task that was given again: %+v", again)
	}
	js.Begin(again.ID, js.tick())
	js.says(api.Agent.Pane, "as it was")
	js.checksOut()
	js.again("c1")
	// The reviewer hears what happened, and the words that the task is given in now.
	brief := js.ReviewBrief(js.named("api"))
	for _, want := range []string{
		"which you reviewed: your finding counted. Since then its agent said that it was stuck and the task was given again by the agent that leads its job. Its agent now says that it is done",
		"is still at the commit c1 that you reviewed: nothing was committed since.",
		"The task is given in other words now than you were told. Hold the work to these, and no longer to what you read before:\n> go on\n",
		"see whether it still holds against the task as it is given now",
	} {
		if !strings.Contains(brief, want) {
			t.Errorf("no %q in what the reviewer is told:\n%s", want, brief)
		}
	}
	if strings.Contains(brief, "says again that it is done") || strings.Contains(brief, "build it") {
		t.Errorf("the reviewer is told:\n%s", brief)
	}
	if _, err := js.Review(critic.Pane, Verdict{Pass: true}, js.tick()); err != nil {
		t.Fatal(err)
	}
	j := js.List()[0]
	text := receiptText(j)
	for _, want := range []string{
		"      since: not acted on: its agent said that it was stuck and the task was given again by its leader, and passed at the same commit, by the same reviewer, at ",
		"\nAnswered by an agent in place of you:\n  2026-01-01 ", `, task "api": "api" was stuck, "export" gave the task again` + "\n    stuck since 2026-01-01 ",
		", in its agent's words: what is\n    | missing?\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in the receipt:\n%s", want, text)
		}
	}
	if len(j.Answers) != 1 || j.Answers[0].Decided.How != GaveAgain || j.Answers[0].StuckAt.IsZero() {
		t.Errorf("the log has %+v", j.Answers)
	}
}

func TestAReviewerIsToldWhoGaveItsTaskAgain(t *testing.T) {
	js, api := found(t)
	// The same words, twice.
	for _, giver := range []Party{lead, lead} {
		if _, err := js.Finish(api.Agent.Pane, "", TaskStuck, heard.Outside("why?"), js.tick()); err != nil {
			t.Fatal(err)
		}
		again, err := js.Give(Task{Name: "api", Prompt: api.Prompt, Agent: api.Agent, Dir: api.Dir}, giver, nil, js.tick())
		if err != nil {
			t.Fatal(err)
		}
		js.Begin(again.ID, js.tick())
	}
	js.says(api.Agent.Pane, "as it was")
	js.checksOut()
	js.again("c2")
	brief := js.ReviewBrief(js.named("api"))
	for _, want := range []string{
		"Since then its agent said that it was stuck and the task was given again twice, last by the agent that leads its job. Its agent now says that it is done",
		"\nThe task is given in the same words that you were told.\n", "See whether what you found is put right",
	} {
		if !strings.Contains(brief, want) {
			t.Errorf("no %q in what the reviewer is told:\n%s", want, brief)
		}
	}
	if strings.Contains(brief, "other words") {
		t.Errorf("the reviewer is told:\n%s", brief)
	}
}

func TestAReviewerIsNotToldAnOrderThatFloeDidNotSee(t *testing.T) {
	// The finding takes the task's last try, so the task stops and does not go back to
	// its agent. Its leader gives it again, and only then does its agent say that it is stuck.
	js := newJobsAt(t)
	spec := export()
	spec.Tasks[1].Review, spec.Tasks[1].Retry = []string{"critic"}, Retry{Set: true}
	api := js.applies(spec, lead, true).Tasks[1]
	js.Begin(api.ID, js.tick())
	js.says(api.Agent.Pane, "GET /export")
	js.checksOut()
	js.opened("c1", critic)
	js.Checked(CheckEnd{ID: js.finds(critic, "go test ./api").ID, Ran: true, Failure: red, Run: CheckRun{Exited: true, Code: 1}}, js.tick())
	if got := js.named("api"); got.State != TaskStopped {
		t.Fatalf("got %+v", got)
	}
	again, err := js.Give(Task{Name: "api", Prompt: api.Prompt, Agent: api.Agent, Dir: api.Dir}, lead, nil, js.tick())
	if err != nil {
		t.Fatal(err)
	}
	js.Begin(again.ID, js.tick())
	if _, err := js.Finish(api.Agent.Pane, "", TaskStuck, heard.Outside("why?"), js.tick()); err != nil {
		t.Fatal(err)
	}
	js.says(api.Agent.Pane, "as it was")
	js.checksOut()
	js.again("c1")
	brief := js.ReviewBrief(js.named("api"))
	if want := `which you reviewed: your finding counted. Since then its agent said that it was stuck and the task was given again by the agent that leads its job. Its agent now says that it is done`; !strings.Contains(brief, want) {
		t.Errorf("no %q in what the reviewer is told:\n%s", want, brief)
	}
	for _, untrue := range []string{"went back to its agent", "then said", "was then given"} {
		if strings.Contains(brief, untrue) {
			t.Errorf("the reviewer is told %q:\n%s", untrue, brief)
		}
	}
	if text := receiptText(js.List()[0]); !strings.Contains(text, "      since: no reviewer has passed the task since: its agent said that it was stuck and the task was given again by its leader\n") {
		t.Errorf("the receipt:\n%s", text)
	}
}

func TestTheCheckoutOfAFindingStaysUntilTheNextOneCounts(t *testing.T) {
	js, api := found(t)
	for round, commit := range []string{"c2", "c3"} {
		js.says(api.Agent.Pane, "fixed")
		js.checksOut()
		js.again(commit)
		js.Checked(CheckEnd{ID: js.finds(critic, "go test ./api").ID, Ran: true, Failure: red, Run: CheckRun{Exited: true, Code: 1}}, js.tick())
		// The folder that its program runs in and the checkout that it stands in are kept,
		// and the one between them goes.
		got := js.named("api")
		if got.State != TaskWorking || got.FinderDir != "/scratch/c1" || got.FinderLast != "/scratch/"+commit ||
			len(js.Scratches()) != 2 || !js.Scratches()["/scratch/c1"] || !js.Scratches()["/scratch/"+commit] {
			t.Fatalf("after round %d: %+v, with %v", round+2, got, js.Scratches())
		}
	}
	js.says(api.Agent.Pane, "fixed")
	js.checksOut()
	js.again("c4")
	if brief := js.ReviewBrief(js.named("api")); !strings.Contains(brief, "The checkout of the commit c3, in which you found that, is as you left it: /scratch/c3\n") ||
		!strings.Contains(brief, "git diff c3 HEAD") || strings.Contains(brief, "c2") {
		t.Errorf("the reviewer is told:\n%s", brief)
	}
}

func TestWhatALeaderDoesForATaskThatIsStuckIsKept(t *testing.T) {
	stuck := func() (*jobsAt, Task) {
		js := newJobsAt(t)
		api := js.applies(export(), lead, true).Tasks[1]
		js.Begin(api.ID, js.tick())
		if _, err := js.Finish(api.Agent.Pane, "", TaskStuck, heard.Outside("which format?"), js.tick()); err != nil {
			t.Fatal(err)
		}
		return js, api
	}
	// It adds a task for what is missing, by applying the job's file again.
	js, _ := stuck()
	spec := export()
	spec.Tasks = append(spec.Tasks, TaskSpec{Name: "format", Agent: []string{"claude"}, Prompt: "decide it"})
	js.applies(spec, lead, false)
	if text := receiptText(js.List()[0]); !strings.Contains(text, `, task "api": "api" was stuck, "export" applied the job's file again, which added "format"`+"\n    stuck since ") ||
		!strings.Contains(text, ", in its agent's words: which format?\n") {
		t.Errorf("the receipt:\n%s", text)
	}
	// The same file again changes nothing, and is no decision.
	js.applies(spec, lead, false)
	if j := js.List()[0]; len(j.Answers) != 1 {
		t.Errorf("the log has %+v", j.Answers)
	}
	// It drops the task.
	js, _ = stuck()
	if _, err := js.Drop("api", lead); err == nil {
		t.Fatal("it dropped a task that another waits for")
	}
	if _, err := js.Drop("button", lead); err != nil {
		t.Fatal(err)
	}
	if _, err := js.Drop("api", lead); err != nil {
		t.Fatal(err)
	}
	j := js.List()[0]
	if text := receiptText(j); len(j.Answers) != 1 || !strings.Contains(text, `, task "api": "api" was stuck, "export" dropped the task`+"\n") {
		t.Errorf("the log has %+v:\n%s", j.Answers, text)
	}
	// What the user does is the user's own, and what is done for a task that was not stuck
	// is no answer to anything.
	js, _ = stuck()
	if _, err := js.Drop("button", Party{}); err != nil {
		t.Fatal(err)
	}
	if _, err := js.Drop("api", Party{}); err != nil {
		t.Fatal(err)
	}
	if j := js.List()[0]; len(j.Answers) != 0 {
		t.Errorf("the log has %+v", j.Answers)
	}
}

func TestAFindingOfADroppedTaskWasNotActedOn(t *testing.T) {
	js, _ := found(t)
	if _, err := js.Drop("button", lead); err != nil {
		t.Fatal(err)
	}
	if _, err := js.Drop("api", lead); err != nil {
		t.Fatal(err)
	}
	if text := receiptText(js.List()[0]); !strings.Contains(text, "      since: not acted on: the task was dropped\n") {
		t.Errorf("the receipt:\n%s", text)
	}
	if len(js.Reviewers()) != 0 || len(js.Scratches()) != 0 {
		t.Errorf("kept: %v, %v", js.Reviewers(), js.Scratches())
	}
}

func TestAFindingOfADroppedTaskOfAnEarlierFloeGetsWhatItsLastReviewSays(t *testing.T) {
	var js Jobs
	js.Restore([]Job{{ID: 1, Name: "export", Dropped: []Dropped{{At: taskT0, Name: "api", State: TaskDone,
		Reviews: Reviews{Rounds: 2, Counted: 1, Outcome: ReviewPassed, Commit: "c2", At: taskT0, Findings: []Finding{{Problem: "a bug", Command: "false", Commit: "c1"}}}}}}}, taskT0)
	text := receiptText(js.List()[0])
	if !strings.Contains(text, "since: another reviewer passed the later commit c2, at ") || strings.Contains(text, "not acted on") {
		t.Errorf("the receipt:\n%s", text)
	}
}

func TestAFindingOfAnEarlierFloeGetsWhatItsLastReviewSays(t *testing.T) {
	saved := func(outcome ReviewOutcome, commit string) Job {
		return Job{ID: 1, Name: "export", Tasks: []Task{{
			ID: 1, Name: "api", State: TaskDone, Review: []string{"claude"},
			Reviews: Reviews{Rounds: 2, Counted: 1, Outcome: outcome, Commit: commit, At: taskT0, Findings: []Finding{{Problem: "a bug", Command: "false", Commit: "c1"}}},
		}}}
	}
	for want, job := range map[string]Job{
		"since: another reviewer passed the later commit c2, at ":                                saved(ReviewPassed, "c2"),
		"since: not acted on: the task passed at the same commit, by another reviewer, at ":      saved(ReviewPassed, "c1"),
		"since: not known to be put right: the task was done without a reviewer passing it, at ": saved(ReviewWaived, "c2"),
	} {
		var js Jobs
		js.Restore([]Job{job}, taskT0)
		if text := receiptText(js.List()[0]); !strings.Contains(text, want) {
			t.Errorf("no %q in the receipt:\n%s", want, text)
		}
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
	next := Party{Pane: 41, Name: heard.Outside("api review"), Window: 41}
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
	if got.State != TaskWorking || got.Tries != 3 || got.Failure.Output.ForUser() != "notes.txt" {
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
	js.opened("c1", Party{Pane: 50, Name: heard.Outside("api review")})
	if _, err := js.Review(50, Verdict{Pass: true}, js.tick()); err != nil {
		t.Fatal(err)
	}
	if got = js.named("api"); got.State != TaskDone || got.Reviews.Rounds != 2 || got.Report.ForUser() != "GET /export" {
		t.Errorf("got %+v", got)
	}
}

func TestARestartClosesTheWindowsOfReviewers(t *testing.T) {
	t.Parallel()
	// They are known by their windows, as panes are not kept over a restart.
	first, second := Party{Name: heard.Outside("api review"), Session: "work", Window: 40}, Party{Name: heard.Outside("docs review"), Session: "home", Window: 2}
	reads := ReviewRound{Phase: ReviewReading, Reviewer: first}
	for name, tc := range map[string]struct {
		tasks []Task
		want  []Party
	}{
		"nobody reviews":              {[]Task{{ID: 1, Agent: server, State: TaskWorking}}, nil},
		"one reviews":                 {[]Task{{ID: 1, State: TaskReviewing, Round: reads}}, []Party{first}},
		"one waits to confirm":        {[]Task{{ID: 1, State: TaskWorking, Finder: second}}, []Party{second}},
		"both, the one at work first": {[]Task{{ID: 1, State: TaskReviewing, Round: reads, Finder: second}}, []Party{first, second}},
		"in the order that was saved": {[]Task{{ID: 2, State: TaskWorking, Finder: second}, {ID: 1, State: TaskReviewing, Round: reads}}, []Party{second, first}},
		"one without a session":       {[]Task{{ID: 1, State: TaskWorking, Finder: Party{Name: heard.Outside("x"), Window: 3}}}, nil},
	} {
		js := newJobsAt(t)
		if got := js.Restore([]Job{{ID: 1, Leader: lead, Tasks: tc.tasks}}, js.tick()); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", name, got, tc.want)
		}
		for _, task := range js.Tasks() {
			if !task.Finder.IsUser() || !task.Round.Reviewer.IsUser() {
				t.Errorf("%s: it still has a reviewer: %+v", name, task)
			}
		}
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
	if _, err := js.Finish(api.Agent.Pane, "", TaskStuck, heard.Outside("I cannot"), js.tick()); err != nil {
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
	js.opened("c2", Party{Pane: 41, Name: heard.Outside("api review"), Session: "work", Window: 41})
	if got := js.List()[0].Cost(js.now).Agents; got != before+2 {
		t.Errorf("the job has %d agents after two reviewers, and had %d", got, before)
	}
}
