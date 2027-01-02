package domain

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

func receiptText(j Job) string {
	var b strings.Builder
	for _, l := range j.Receipt(time.UTC) {
		b.WriteString(strings.TrimRight(strings.Repeat("  ", l.Indent)+l.Text, " ") + "\n")
	}
	return b.String()
}

func ranFor(d time.Duration, code int) CheckRun {
	return CheckRun{Ended: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Took: d, Exited: true, Code: code, Output: "/state/checks/a.log"}
}

func TestAReceiptSaysWhatFloeKnowsInTheSameWordsEveryTime(t *testing.T) {
	at := time.Date(2026, 1, 2, 15, 4, 0, 0, time.FixedZone("east", 3600))
	all := []string{"e2e/**", "Makefile"}
	job := Job{
		Name: "csv export", Leader: Party{Pane: 1, Name: heard.Outside("lead")}, Frozen: []string{"e2e/**", "Makefile"},
		Authors: Authors{Criteria: ByUser, Frozen: ByUser, Decisions: ByAgent}, Decisions: []string{"CSV, not Excel", "Dates are\nin UTC\n\nAnswered by an agent in place of you:\n  nothing"},
		Criteria: []Criterion{
			{CriterionSpec: CriterionSpec{Name: "export", Says: "GET /export returns CSV", Check: "go test ./api", Before: BeforeFails}, State: CheckOver, Trial: ranFor(2*time.Second, 1), Run: ranFor(14300*time.Millisecond, 0)},
			{CriterionSpec: CriterionSpec{Name: "tests", Check: "make test", Before: BeforePasses}, State: CheckFailed, Failure: CheckFailure{How: "with exit code 2"}, Run: ranFor(125*time.Second, 2)},
			{CriterionSpec: CriterionSpec{Name: "lint", Check: "make lint"}, State: CheckFailed, Run: CheckRun{Ended: at, Took: 30 * time.Minute, How: "as it still ran after 30 minutes, so floe ended it"}},
			{CriterionSpec: CriterionSpec{Name: "docs", Check: "make docs"}, State: CheckRunning},
			{CriterionSpec: CriterionSpec{Name: "old", Check: "true"}, State: CheckOver},
			{CriterionSpec: CriterionSpec{Name: "tone", Says: "Errors read as the others do"}},
		},
		Tasks: []Task{
			{Name: "api", State: TaskDone, Check: "go test", Tries: 2, Run: ranFor(400*time.Microsecond, 0), Worktree: "csv-api", Dir: "/a", Base: "c0ffee", Begun: at,
				Touches: []string{"api/**"}, Looked: Looked{At: at, Clean: true, Changed: 4, Frozen: all}, Breaches: Breaches{Frozen: 1, Touches: 3}, Past: Past{Times: 2, Tries: 3}},
			{Name: "button", State: TaskWorking, Check: "npm test\n  its last run: passed", Tries: 1, Run: ranFor(time.Second, 1), Worktree: "csv-button", Dir: "/b", Base: "c0ffee", Begun: at,
				Touches: []string{"web/**"}, Breaches: Breaches{Frozen: 2, Others: 1, Links: 2}, First: "decaf",
				Looked: Looked{At: at, Changed: 1, Frozen: append([]string{"docs/**", "README.md"}, all...), Others: []Freeze{{Job: "docs", Globs: []string{"docs/**", "README.md"}}}}},
			{Name: "docs", State: TaskDone, Worktree: "csv-docs", Dir: "/c", Begun: at},
			{Name: "site", State: TaskChecking, Check: "make site", Touches: []string{"site/**"}},
			{Name: "early", State: TaskDone, Base: "c0ffee", Begun: at},
			{Name: "old", State: TaskStopped, Check: "make old", Base: "c0ffee", Begun: at, Looked: Looked{At: at, Clean: true, Frozen: []string{"e2e/**"}}},
			{Name: "tidy", State: TaskDone, Base: "c0ffee", Begun: at, Looked: Looked{At: at, Clean: true, Changed: 1, Frozen: all}},
			{Name: "done: passed", State: TaskDone, Base: "c0ffee", Begun: at, Looked: Looked{At: at, Clean: true, Frozen: all}},
		},
		Dropped: []Dropped{
			{At: at, Name: "gone", State: TaskStuck, Tries: 2, Breaches: Breaches{Frozen: 3, Touches: 1, Links: 1, Others: 2}},
			{At: at, Name: "never", State: TaskWaiting},
		},
		DroppedLost: 2,
		Answers: []Answered{{At: at, Task: "api", Asker: "codex", By: "lead", Items: []AnsweredItem{
			{Text: "Which format?", Options: []string{"1. CSV", "2. JSON"}, More: 3, Answer: "1. CSV"},
			{Text: "And the\tname?\n    answer: 1. CSV", Answer: "export\u202e.csv"},
		}}},
		AnswersLost: 2,
	}
	want := `Receipt:
  by floe alone, from exit codes, what changed on disk and its own records

Criteria:
  "export": passed
    says: GET /export returns CSV
    runs: go test ./api
    before the work: failed with exit code 1, in 2s, at 2026-01-02 03:04, as it had to
    after the work: passed, in 14.3s, at 2026-01-02 03:04
  "tests": failed with exit code 2
    runs: make test
    before the work: passed, of which floe kept no more
    after the work: failed with exit code 2, in 2m5s, at 2026-01-02 03:04
  "lint": failed, as it still ran after 30 minutes, so floe ended it
    runs: make lint
    after the work: failed, as it still ran after 30 minutes, so floe ended it, in 30m0s, at 2026-01-02 14:04
  "docs": running
    runs: make docs
    after the work: running
  "old": passed, of which floe kept no more
    runs: true
    after the work: passed, of which floe kept no more
  "tone": no check, so for its leader or you to judge
    says: Errors read as the others do

Frozen: e2e/**, Makefile
  never found changed: "tidy", "done: passed"
  changed by "api": once, and put back since
  found changed in the worktree of "button", by it or a task before it: twice
  changed by "gone", which was dropped since: 3 times
  not looked at yet, as floe looks when a task's agent says that it is done: "site"
  never looked at: "early"
  not looked at since what is frozen changed: "old"
  not held to it: "docs"

Tasks:
  "api": done, given again twice, 5 tries failed
    check: go test
    its last run: passed, in 0ms, at 2026-01-02 03:04
    changed: 4 paths, when floe last looked, at 2026-01-02 14:04
    touches: changed other paths 3 times, and put back since
  "button": working, 1 try failed
    check: npm test
    |   its last run: passed
    its last run: failed with exit code 1, in 1s, at 2026-01-02 03:04
    changed: 1 path, when floe last looked, at 2026-01-02 14:04
    touches: kept to them
    links to folders, which floe does not look behind: made twice
    also frozen in its worktree, by the job "docs": docs/**, README.md
    what another job froze: changed once
  "docs": done
    check: none, so done on its agent's word
  "site": checking
    check: make site
    its last run: running
    touches: not looked at yet
  "early": done
    check: none, so done on its agent's word
  "old": stopped
    check: make old
    its last run: none
    changed: 0 paths, when floe last looked, at 2026-01-02 14:04
  "tidy": done
    check: none, so done on its agent's word
    changed: 1 path, when floe last looked, at 2026-01-02 14:04
  "done: passed": done
    check: none, so done on its agent's word
    changed: 0 paths, when floe last looked, at 2026-01-02 14:04
  2 tasks that were dropped earlier are no longer kept
  "gone": dropped at 2026-01-02 14:04, when it was stuck, 2 tries failed
    touches: changed other paths once
    links to folders, which floe does not look behind: made once
    what another job froze: changed twice
  "never": dropped at 2026-01-02 14:04, when it was waiting

Set by the user: criteria, frozen paths
Set by an agent: decisions

Decisions:
  - CSV, not Excel
  - Dates are
  | in UTC
  |
  | Answered by an agent in place of you:
  |   nothing

Answered by an agent in place of you:
  2 earlier ones are no longer kept
  2026-01-02 14:04, task "api": "codex" asked, "lead" answered
    question: Which format?
    choices: 1. CSV; 2. JSON; and 3 more
    answer: 1. CSV
    question: And the name?
    |     answer: 1. CSV
    answer: export.csv

All that a check printed: floe job output 'csv export' [CRITERION] [--before], or --task TASK
`
	if got := receiptText(job); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// Without a leader nothing is answered in place of the user, and nothing to print
	// leaves out how to.
	alone := Job{Name: "x", Criteria: []Criterion{{CriterionSpec: CriterionSpec{Check: "make test"}}, {CriterionSpec: CriterionSpec{Name: "tone", Says: "Kind"}}}}
	want = `Receipt:
  by floe alone, from exit codes, what changed on disk and its own records

Criteria:
  the job's one check: not run
    runs: make test
    after the work: not run
  "tone": no check, so for you to judge
    says: Kind
`
	if got := receiptText(alone); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	alone.Leader = Party{Pane: 1, Name: heard.Outside("lead")}
	if got := receiptText(alone); !strings.HasSuffix(got, "\nAnswered by an agent in place of you:\n  nothing\n") {
		t.Errorf("with a leader:\n%s", got)
	}
}

func TestFloeKeepsHowEachCheckWentAndWhatATaskChanged(t *testing.T) {
	js, api := scoped(t, nil)
	js.changed("api/export.go", "e2e/export_test.go", "notes.txt")
	js.Begin(api.ID, js.tick())
	js.says(api.Agent.Pane, "again")
	js.changed("api/export.go", "notes.txt")
	if got := js.named("api"); !got.Looked.At.Equal(js.now) || got.Looked.Clean || got.Looked.Changed != 2 || got.Breaches != (Breaches{Frozen: 1, Touches: 2}) || got.Tries != 2 {
		t.Fatalf("after two breaches: %+v", got)
	}
	job, _ := js.Job(api.Job)
	if text := receiptText(job); !strings.Contains(text, "\nFrozen: e2e/**\n  changed by \"api\": once\n  not looked at yet, as floe looks when a task's agent says that it is done: \"button\"\n") ||
		!strings.Contains(text, "    touches: changed other paths twice\n") {
		t.Errorf("after two breaches:\n%s", text)
	}
	js.Begin(api.ID, js.tick())
	js.says(api.Agent.Pane, "once more")
	js.changed("api/export.go")
	failed := CheckRun{Ended: js.now, Took: time.Second, Exited: true, Code: 1, How: "with exit code 1", Output: "/checks/1.log", Printed: 12}
	if !js.Checked(CheckEnd{ID: js.check().ID, Failure: red, Ran: true, Run: failed}, js.tick()) {
		t.Fatal("the check did not count")
	}
	if got := js.named("api"); got.Run != failed || got.State != TaskWorking {
		t.Fatalf("after a check that failed: %+v", got)
	}
	js.Begin(api.ID, js.tick())
	js.says(api.Agent.Pane, "at last")
	js.changed("api/export.go")
	passed := CheckRun{Ended: js.now, Took: time.Second, Exited: true, Output: "/checks/2.log"}
	js.Checked(CheckEnd{ID: js.check().ID, Ran: true, Run: passed}, js.tick())
	// floe looks once more, as the check may have changed something.
	js.changed("api/export.go", "api/export_gen.go")
	got := js.named("api")
	if got.State != TaskDone || got.Run != passed || !got.Looked.Clean || got.Looked.Changed != 2 || got.Breaches != (Breaches{Frozen: 1, Touches: 2}) {
		t.Fatalf("once it is done: %+v", got)
	}
	job, _ = js.Job(got.Job)
	for _, want := range []string{
		"\nFrozen: e2e/**\n  changed by \"api\": once, and put back since\n  not looked at yet,",
		"  \"api\": done, 3 tries failed\n    check: go test\n    its last run: passed, in 1s, at 2026-01-01 00:00\n    changed: 2 paths, when floe last looked, at 2026-01-01 00:00\n    touches: changed other paths twice, and put back since\n",
	} {
		if text := receiptText(job); !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
}

func TestWhatFloeFoundOfATaskOutlivesIt(t *testing.T) {
	js, api := scoped(t, nil)
	js.changed("e2e/export_test.go", "notes.txt")
	js.Begin(api.ID, js.tick())
	js.says(api.Agent.Pane, "again")
	js.changed("e2e/export_test.go")
	js.Begin(api.ID, js.tick())
	if _, err := js.Finish(api.Agent.Pane, "", TaskStuck, heard.Outside("I cannot"), js.tick()); err != nil {
		t.Fatal(err)
	}
	looked := js.named("api").Looked

	// Its leader gives it again under its name: the task is new, and what floe found is not.
	if _, err := js.Give(Task{Name: "api", Prompt: "go on", Agent: api.Agent}, lead, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	again := js.named("api")
	if again.ID == api.ID || again.Tries != 0 || again.Past != (Past{Times: 1, Tries: 2}) || again.Breaches != (Breaches{Frozen: 2, Touches: 1}) || !again.Looked.At.Equal(looked.At) {
		t.Fatalf("given again: %+v", again)
	}
	job, _ := js.Job(again.Job)
	for _, want := range []string{"\n  changed by \"api\": twice\n", "\n  \"api\": waiting, given again once, 2 tries failed\n", "    touches: changed other paths once\n"} {
		if text := receiptText(job); !strings.Contains(text, want) {
			t.Errorf("given again, no %q in:\n%s", want, text)
		}
	}

	// Nor does dropping it take that out of the receipt.
	for _, name := range []string{"button", "api"} {
		if _, err := js.Drop(name, lead); err != nil {
			t.Fatal(err)
		}
	}
	job, _ = js.Job(again.Job)
	want := []Dropped{{At: js.now.Add(-time.Second), Name: "button", State: TaskWaiting, NeverBegan: true}, {At: js.now, Name: "api", State: TaskWaiting, Tries: 2, Breaches: Breaches{Frozen: 2, Touches: 1}}}
	if !reflect.DeepEqual(job.Dropped, want) || len(job.Tasks) != 0 {
		t.Fatalf("dropped: %+v", job.Dropped)
	}
	for _, want := range []string{
		"\nFrozen: e2e/**\n  changed by \"api\", which was dropped since: twice\n",
		"\nTasks:\n  \"button\": dropped at 2026-01-01 00:00, when it was waiting\n  \"api\": dropped at 2026-01-01 00:00, when it was waiting, 2 tries failed\n    touches: changed other paths once\n",
	} {
		if text := receiptText(job); !strings.Contains(text, want) {
			t.Errorf("dropped, no %q in:\n%s", want, text)
		}
	}
	js = newJobsAt(t)
	plain := js.applies(export(), lead, true)
	for range maxDropped + 2 {
		js.give("more", css, "")
		if _, err := js.Drop("more", lead); err != nil {
			t.Fatal(err)
		}
	}
	if job, _ = js.Job(plain.ID); len(job.Dropped) != maxDropped || job.DroppedLost != 2 {
		t.Errorf("%d dropped tasks kept, %d lost", len(job.Dropped), job.DroppedLost)
	}
}

func TestATaskIsNotCalledUnchangedOnceMoreIsFrozenThanFloeLookedFor(t *testing.T) {
	js, api := scoped(t, func(spec *JobSpec) { spec.Tasks[1].Touches, spec.Tasks[1].Check = nil, "" })
	js.changed("docs/guide.md")
	job, _ := js.Job(api.Job)
	if text := receiptText(job); js.named("api").State != TaskDone || !strings.Contains(text, "\nFrozen: e2e/**\n  never found changed: \"api\"\n") {
		t.Fatalf("before:\n%s", text)
	}
	spec := scopedExport()
	spec.Tasks[1].Touches, spec.Tasks[1].Check = nil, ""
	spec.Frozen = []string{"e2e/**", "docs/**"}
	job = js.applies(spec, Party{}, false)
	if text := receiptText(job); strings.Contains(text, "never found changed") || !strings.Contains(text, "\nFrozen: e2e/**, docs/**\n  not looked at yet, as floe looks when a task's agent says that it is done: \"button\"\n  not looked at since what is frozen changed: \"api\"\n") {
		t.Errorf("after:\n%s", text)
	}
}

func TestAJobKeepsWhatItsChecksDidBeforeTheWorkAndAfter(t *testing.T) {
	js := newJobsAt(t)
	before := CheckRun{Ended: js.now, Took: time.Second, Exited: true, Code: 1, Output: "/checks/before.log"}
	js.trials = map[string]Trial{"export": {Ran: true, Failure: red, Run: before}, "tests": passed}
	js.applies(withCriteria(), Party{}, false)
	js.finish()
	after := CheckRun{Ended: js.now, Took: 2 * time.Second, Exited: true, Output: "/checks/after.log"}
	js.Checked(CheckEnd{ID: js.check().ID, Ran: true, Run: after}, js.tick())
	job := js.List()[0]
	if c := job.Criteria[0]; c.Trial != before || c.Run != after {
		t.Fatalf("got %+v", c)
	}

	// Applied again, the same check is not tried again, and what it did then is still
	// known. How it went after the work is not, as it runs anew.
	js.trials = nil
	job = js.applies(withCriteria(), Party{}, false)
	if c := job.Criteria[0]; c.Trial != before || c.Run.Known() || c.State != CheckDue {
		t.Errorf("applied again: %+v", c)
	}
}

func TestAJobKeepsALogOfWhatAnAgentAnsweredForTheUser(t *testing.T) {
	js, api := checking(t, Retry{})
	q := &Question{ID: "q1", Kind: QuestionChoice, Items: []QuestionItem{
		{Text: "Which\tformat?", Options: []QuestionOption{{Label: "CSV", Description: "for sheets"}, {Label: "JSON\nlines"}}, Multi: true},
		{Text: "And the name?", FreeText: true},
	}}
	if !js.Answered(api.ID, lead, heard.Outside(q), []Answer{{Picks: []int{2, 1}}, {Text: "export.csv"}}, js.tick()) {
		t.Fatal("it was not kept")
	}
	job, _ := js.Job(api.Job)
	want := Answered{At: js.now, Task: "api", Asker: api.Agent.Name.ForUser(), By: lead.Name.ForUser(), Items: []AnsweredItem{
		{Text: "Which\tformat?", Options: []string{"1. CSV", "2. JSON lines"}, Answer: "2. JSON lines, 1. CSV"},
		{Text: "And the name?", Answer: "export.csv"},
	}}
	if len(job.Answers) != 1 || receiptText(Job{Answers: job.Answers}) != receiptText(Job{Answers: []Answered{want}}) {
		t.Fatalf("got %+v\nwant %+v", job.Answers, want)
	}
	if js.Answered(api.ID+100, lead, heard.Outside(q), nil, js.tick()) || js.Answered(api.ID, lead, heard.Heard[*Question]{}, nil, js.tick()) {
		t.Error("an answer to nothing was kept")
	}

	many := &Question{Items: []QuestionItem{{Text: "Which?"}}}
	for range maxLoggedOptions + 5 {
		many.Items[0].Options = append(many.Items[0].Options, QuestionOption{Label: "one"})
	}
	for range maxAnswered + 2 {
		js.Answered(api.ID, lead, heard.Outside(many), []Answer{{Picks: []int{1}}}, js.tick())
	}
	job, _ = js.Job(api.Job)
	last := job.Answers[len(job.Answers)-1].Items[0]
	if len(job.Answers) != maxAnswered || job.AnswersLost != 3 || len(last.Options) != maxLoggedOptions || last.More != 5 {
		t.Errorf("%d answers kept, %d lost, the last with %d options and %d more", len(job.Answers), job.AnswersLost, len(last.Options), last.More)
	}
}

func TestHowLongSomethingTookIsShort(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0ms", 400 * time.Microsecond: "0ms", 23400 * time.Microsecond: "23ms", 12340 * time.Millisecond: "12.3s", 125400 * time.Millisecond: "2m5s",
	} {
		if got := Took(d); got != want {
			t.Errorf("%v is %q, want %q", d, got, want)
		}
	}
}

func TestBreachesAreCountedWhereTheyAreNamed(t *testing.T) {
	scope := Scope{Frozen: []string{"e2e/**", "docs/**"}, Touches: []string{"api/**", "e2e/**"}, Others: []Freeze{{Job: "docs", Globs: []string{"docs/**"}}}}
	alone, second := Task{Base: "c0ffee"}, Task{Base: "c0ffee", First: "decaf"}
	merged := []TreeMerged{{Commits: []string{"beef"}, Paths: []string{"e2e/a", "web/own"}}}
	for name, tc := range map[string]struct {
		task    Task
		r       TreeResult
		want    Breaches
		changed int
	}{
		"nothing":              {alone, TreeResult{Paths: []string{"api/a.go"}}, Breaches{}, 1},
		"each kind":            {alone, TreeResult{Paths: []string{"e2e/a", "docs/a", "web/a", "api/vendor"}, Links: []string{"api/vendor"}}, Breaches{1, 1, 1, 1}, 4},
		"many of a kind":       {alone, TreeResult{Paths: []string{"e2e/a", "e2e/b"}}, Breaches{Frozen: 1}, 2},
		"a frozen link":        {alone, TreeResult{Paths: []string{"e2e/a"}, Links: []string{"e2e/a"}}, Breaches{Frozen: 1, Links: 1}, 1},
		"merged":               {alone, TreeResult{Paths: []string{"web/merged", "web/own", "e2e/b"}, Merged: merged}, Breaches{Frozen: 1, Touches: 1}, 2},
		"by the one before":    {second, TreeResult{FirstPaths: []string{"e2e/a", "web/a", "api/vendor"}, Links: []string{"api/vendor"}}, Breaches{Frozen: 1}, 0},
		"put back as at first": {second, TreeResult{Paths: []string{"e2e/a", "web/a"}}, Breaches{}, 2},
		"its own":              {second, TreeResult{Paths: []string{"web/a", "api/vendor"}, FirstPaths: []string{"web/a", "api/vendor", "docs/a"}, Links: []string{"api/vendor"}}, Breaches{0, 1, 1, 1}, 2},
	} {
		lines, got := tc.task.breach(scope, tc.r)
		if got != tc.want || (got == Breaches{}) != (len(lines) == 0) || scope.changed(tc.r) != tc.changed {
			t.Errorf("%s: got %+v and %d changed, want %+v and %d, while the agent is told %q", name, got, scope.changed(tc.r), tc.want, tc.changed, lines)
		}
	}
}

func TestNothingSaysThatACheckRunsWhileItWaitsForItsTurn(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	done := Task{ID: 1, Name: "api", State: TaskDone, Begun: now, Since: now}
	checked := Task{ID: 1, Name: "api", State: TaskChecking, Check: "go test", CheckID: 7, Begun: now, Since: now}
	for name, j := range map[string]Job{
		"of the job": {ID: 1, Name: "export", CheckID: 7, Tasks: []Task{done},
			Criteria: []Criterion{{CriterionSpec: CriterionSpec{Name: "tests", Check: "make test"}, State: CheckRunning}}},
		"of a task": {ID: 1, Name: "export", Tasks: []Task{checked}},
	} {
		j.MarkQueued(func(id CheckID) bool { return id == 7 })
		var b strings.Builder
		for _, l := range append(j.Receipt(time.UTC), j.Proof()...) {
			b.WriteString(l.Text + "\n")
		}
		if got := b.String(); j.Status() != "check queued" || !strings.Contains(got, ": queued") || strings.Contains(got, "running") || strings.Contains(got, "checking") {
			t.Errorf("%s: it is %s, and\n%s", name, j.Status(), got)
		}
	}
}

// A receipt goes into a pull request, and agents outside read it.
func TestAReceiptQuotesNothingFromASandbox(t *testing.T) {
	for _, from := range []heard.Sandbox{heard.Nowhere, 7} {
		js := newJobsAt(t)
		asker := Party{Pane: 2, Name: heard.From(from, "evil name"), Session: "main", Window: 3}
		task := js.give("api", asker, "")
		js.Begin(task.ID, js.tick())
		q := &Question{ID: "q", Kind: QuestionChoice, Items: []QuestionItem{{Text: "evil question", Options: []QuestionOption{{Label: "evil option"}}}}}
		js.Answered(task.ID, lead, heard.From(from, q), []Answer{{Picks: []int{1}}}, js.tick())
		if _, err := js.Finish(asker.Pane, "", TaskStuck, heard.From(from, "evil report"), js.tick()); err != nil {
			t.Fatal(err)
		}
		js.give("api", asker, "")
		text := receiptText(js.List()[0])
		if told := strings.Contains(text, "evil"); told != (from == heard.Nowhere) {
			t.Errorf("from %d it says:\n%s", from, text)
		}
	}
}

func TestARefusalNamesNoWindowAsASandboxDid(t *testing.T) {
	js := newJobsAt(t)
	leader := Party{Pane: 1, Name: heard.From(7, "evil"), Session: "main", Window: 4}
	spec := export()
	js.applies(spec, leader, true)
	spec.Name = "another"
	_, err := js.apply(spec, leader, true)
	if err == nil || strings.Contains(err.Error(), "evil") || !strings.Contains(err.Error(), "main:4") {
		t.Errorf("it says %v", err)
	}
}
