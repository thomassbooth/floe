package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

func TestWhatWaitingForAJobPrints(t *testing.T) {
	done := domain.Task{Name: "api", State: domain.TaskDone, Report: heard.Outside("GET /export")}
	stuck := domain.Task{Name: "button", State: domain.TaskStuck, Report: heard.Outside("which toolbar?")}
	stopped := domain.Task{Name: "docs", State: domain.TaskStopped, Report: heard.Outside("it was interrupted")}
	for _, tc := range []struct {
		tasks []domain.Task
		code  int
		out   string
	}{
		{[]domain.Task{done}, 0, "api: done\nGET /export\n\n"},
		{[]domain.Task{done, stuck, {Name: "review"}}, exitBlocked, "api: done\nGET /export\n\n"},
		// Whoever waited is not told again, so nothing may be missing.
		{[]domain.Task{stopped, stuck}, exitFailed, "button: stuck\nwhich toolbar?\n\n"},
	} {
		var out bytes.Buffer
		err := jobOutcome(&out, domain.Job{Tasks: tc.tasks})
		code := 0
		if err != nil {
			code = ExitCode(err)
		}
		if code != tc.code || out.String() != tc.out {
			t.Errorf("exits with %d (%v) and prints %q, want %d and %q", code, err, out.String(), tc.code, tc.out)
		}
	}
}

func TestAPausedJobIsPrintedWithWhy(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)
	done := domain.Task{ID: 1, Name: "api", State: domain.TaskDone, Report: heard.Outside("GET /export"), Since: now}
	stuck := domain.Task{ID: 2, Name: "button", State: domain.TaskStuck, Report: heard.Outside("which toolbar?"), Since: now}
	job := domain.Job{Name: "csv export", State: domain.JobPaused, Why: "paused by its leader", Since: now.Add(-time.Minute), Tasks: []domain.Task{done, stuck}}
	var out bytes.Buffer
	if err := printJob(&out, job, tasksOf([]domain.Job{job}), now); err != nil {
		t.Fatal(err)
	}
	if want := "csv export: paused by its leader, 1 of 2 tasks done\nLeader: -\nPaused for 1m: floe hands out, checks and reviews nothing until floe job resume 'csv export'\n"; !strings.HasPrefix(out.String(), want) {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}
	if got := toJobJSON(job, nil, now); got.Status != "paused" || got.Paused != "paused by its leader" || !got.PausedSince.Equal(job.Since) {
		t.Errorf("as JSON it is %+v", got)
	}

	out.Reset()
	err := jobOutcome(&out, job)
	if ExitCode(err) != exitFailed || out.String() != "api: done\nGET /export\n\n" {
		t.Errorf("waiting for it exits with %d and prints %q", ExitCode(err), out.String())
	}
	for _, want := range []string{`the job "csv export" is paused by its leader, and floe hands out`, "floe job resume 'csv export'", `the task "button" is stuck: which toolbar?`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("it lacks %q: %v", want, err)
		}
	}

	job.Tasks = job.Tasks[:1]
	if got := jobStatus(job, now); got != "done, paused by its leader" || jobOutcome(&out, job) != nil {
		t.Errorf("once it is over it is %q", got)
	}
	job.State, job.Why = domain.JobRunning, ""
	if got := toJobJSON(job, nil, now); got.Status != "done" || got.Paused != "" || got.PausedSince != nil {
		t.Errorf("once it goes on it is %+v", got)
	}
}

func TestAJobIsPrintedWithItsGoal(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)
	api := domain.Task{ID: 1, Name: "api", State: domain.TaskDone, Since: now, Agent: domain.Party{Pane: 2, Name: heard.Outside("server"), Session: "work", Window: 2}}
	button := domain.Task{ID: 3, Name: "button", After: []domain.TaskID{1}, Since: now, Agent: domain.Party{Name: heard.Outside("css")}}
	job := domain.Job{Name: "csv-export", Goal: "People can download\nany report", Tasks: []domain.Task{api, button}}
	var out bytes.Buffer
	if err := printJob(&out, job, tasksOf([]domain.Job{job}), now); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"csv-export: waiting, 1 of 2 tasks done\nLeader: -\n\nGoal:\nPeople can download\nany report\n\nReceipt:\n  by floe alone,",
		"\nTasks:\n  \"api\": done\n    check: none, so done on its agent's word\n  \"button\": waiting\n    check: none\n\nTASK",
		"button  css     -       waiting  0s   api    you",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
	out.Reset()
	if err := printJobs(&out, []domain.Job{job}, now); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "1 of 2  waiting  People can download any report\n") {
		t.Errorf("list:\n%s", out.String())
	}
}

func TestWhatWaitsToBeTriedAgainIsPrintedWithWhen(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)
	api := domain.Task{ID: 1, Name: "api", State: domain.TaskWorking, Since: now, TurnFailure: heard.Outside("overloaded"), RetryAt: now.Add(2 * time.Minute), Agent: domain.Party{Name: heard.Outside("api")}}
	job := domain.Job{Name: "csv-export", Tasks: []domain.Task{api}}
	var out bytes.Buffer
	if err := printJob(&out, job, tasksOf([]domain.Job{job}), now); err != nil {
		t.Fatal(err)
	}
	if err := printJobs(&out, []domain.Job{job}, now.Add(90*time.Second)); err != nil {
		t.Fatal(err)
	}
	out.WriteString(taskText(jobTask{api, job, domain.ScopeIn(api, []domain.Job{job})}, "", now.Add(time.Hour)))
	for _, want := range []string{"csv-export: retrying in 2m, 0 of 1", "api   api    -       retrying in 2m  0s", "0 of 1  retrying in 30s", "api: retrying soon, as its turn failed: overloaded\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
}

func TestWhatSomeoneWroteOnSeveralLinesHasFloesMarkOnEachFurtherLine(t *testing.T) {
	job := domain.Job{Name: "csv-export", Decisions: []string{"Dates are\nin UTC"}, Criteria: []domain.Criterion{
		{CriterionSpec: domain.CriterionSpec{Name: "export", Says: "It returns CSV,\nwith a header", Check: "make test"}},
	}}
	var out bytes.Buffer
	if err := printJob(&out, job, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\n    says: It returns CSV,\n    | with a header\n", "\nDecisions:\n  - Dates are\n  | in UTC\n", "Leader: -\n\nReceipt:\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), " \n") {
		t.Errorf("a line ends in a space:\n%q", out.String())
	}
}

func TestTheRunOfACheckIsPickedByWhatItIsOf(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)
	run := func(name string) domain.CheckRun { return domain.CheckRun{Ended: at, Exited: true, Output: name} }
	api := domain.Task{ID: 1, Name: "api", Check: "go test", Run: run("task")}
	job := domain.Job{Name: "csv", Tasks: []domain.Task{api, {ID: 2, Name: "docs"}}, Criteria: []domain.Criterion{
		{CriterionSpec: domain.CriterionSpec{Name: "export", Check: "make export", Before: domain.BeforeFails}, Trial: run("trial"), Run: run("after")},
		{CriterionSpec: domain.CriterionSpec{Name: "tests", Check: "make test"}, Run: run("tests")},
		{CriterionSpec: domain.CriterionSpec{Name: "tone", Says: "Kind"}},
	}}
	whole := domain.Result{Jobs: []domain.Job{job}}
	for _, tc := range []struct {
		criterion, task string
		before          bool
		what, output    string
	}{
		{criterion: "export", what: `the check "export" of the job "csv"`, output: "after"},
		{criterion: "export", before: true, what: `the check "export" of the job "csv", before the work`, output: "trial"},
		{task: "api", what: `the check of the task "api"`, output: "task"},
	} {
		what, got, err := pickRun(whole, tc.criterion, tc.task, tc.before, 0)
		if err != nil || what != tc.what || got.Output != tc.output {
			t.Errorf("%+v: got %q, %+v, %v", tc, what, got, err)
		}
	}
	for want, tc := range map[string]struct {
		criterion, task string
		before          bool
	}{
		`the job "csv" has no check of its own`: {},
		`the job "csv" has no criterion "nope"`: {criterion: "nope"},
		`the criterion "tone" has no check`:     {criterion: "tone"},
		`was not run before the work`:           {criterion: "tests", before: true},
		`the job "csv" has no task "ui"`:        {task: "ui"},
		`the task "docs" has no check`:          {task: "docs"},
	} {
		if _, _, err := pickRun(whole, tc.criterion, tc.task, tc.before, 0); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: got %v, want %q", tc, err, want)
		}
	}
	// A job with one check, and a name that is a task's.
	job.Criteria = []domain.Criterion{{CriterionSpec: domain.CriterionSpec{Check: "make test"}, Run: run("own")}}
	if what, got, err := pickRun(domain.Result{Jobs: []domain.Job{job}}, "", "", false, 0); err != nil || what != `the check of the job "csv"` || got.Output != "own" {
		t.Errorf("the job's own check: %q, %+v, %v", what, got, err)
	}
	one := domain.Result{Task: &api, Jobs: []domain.Job{job}}
	if what, got, err := pickRun(one, "", "", false, 0); err != nil || what != `the check of the task "api"` || got.Output != "task" {
		t.Errorf("a task by its name: %q, %+v, %v", what, got, err)
	}
	if _, _, err := pickRun(one, "export", "", false, 0); err == nil || !strings.Contains(err.Error(), `"api" is a task`) {
		t.Errorf("a criterion of a task: %v", err)
	}
}

func TestWhatCannotBePrintedOfARunSaysWhy(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)
	gone := filepath.Join(t.TempDir(), "gone.log")
	for want, run := range map[string]domain.CheckRun{
		"floe has no run of the check yet":                      {},
		"the check passed, in 1s, but floe could not keep what": {Ended: at, Took: time.Second, Exited: true},
		"but what it printed is no longer in " + gone:           {Ended: at, Exited: true, Code: 1, Output: gone},
	} {
		if err := printRun("the check", run); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}

func TestAJobsJSONHasWhatFloeKeptOfItsChecksAndAnswers(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)
	job := domain.Job{Name: "csv", AnswersLost: 1,
		Criteria: []domain.Criterion{{
			CriterionSpec: domain.CriterionSpec{Name: "export", Check: "make export", Before: domain.BeforeFails},
			Trial:         domain.CheckRun{Ended: at, Took: 1500 * time.Millisecond, Exited: true, Code: 3, Output: "/checks/a.log", Printed: 12},
			Run:           domain.CheckRun{Ended: at, Took: time.Second, How: "as floe ended it", Cut: true},
		}},
		Tasks:   []domain.Task{{ID: 1, Name: "api", Check: "go test", Run: domain.CheckRun{Ended: at, Exited: true}, Looked: domain.Looked{At: at}, Breaches: domain.Breaches{Frozen: 1, Touches: 2, Others: 3, Links: 4}, Past: domain.Past{Times: 1, Tries: 2}}, {ID: 2, Name: "docs"}},
		Dropped: []domain.Dropped{{At: at, Name: "old", State: domain.TaskStuck, Tries: 2, Breaches: domain.Breaches{Frozen: 1}}}, DroppedLost: 1,
		Answers: []domain.Answered{{At: at, Task: "api", Asker: "codex", By: "lead", Items: []domain.AnsweredItem{{Text: "Which?", Options: []string{"1. CSV"}, More: 2, Answer: "1. CSV"}}}},
	}
	raw, err := json.Marshal(toJobJSON(job, tasksOf([]domain.Job{job}), time.Time{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"before_run":{"ended":"2026-01-01T00:05:00Z","took_ms":1500,"passed":false,"exit_code":3,"output":"/checks/a.log","printed":12}`,
		`"check_run":{"ended":"2026-01-01T00:05:00Z","took_ms":1000,"passed":false,"how":"as floe ended it","printed":0,"cut":true}`,
		`"check_run":{"ended":"2026-01-01T00:05:00Z","took_ms":0,"passed":true,"exit_code":0,"printed":0},"changed":0,"looked":"2026-01-01T00:05:00Z","given_again":1,"earlier_tries":2,"frozen_breaches":1,"touches_breaches":2,"others_breaches":3,"link_breaches":4`,
		`"dropped":[{"at":"2026-01-01T00:05:00Z","name":"old","status":"stuck","tries":2,"frozen_breaches":1}],"dropped_lost":1`,
		`"answers":[{"at":"2026-01-01T00:05:00Z","task":"api","asker":"codex","by":"lead","items":[{"question":"Which?","options":["1. CSV"],"more_options":2,"answer":"1. CSV"}]}],"answers_lost":1`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("no %s in:\n%s", want, raw)
		}
	}
	if strings.Count(string(raw), "check_run") != 2 || strings.Count(string(raw), `"changed"`) != 1 {
		t.Errorf("a task without a check has a run, or one that floe never looked at a count:\n%s", raw)
	}
}

func TestApplyPrintsWhatAJobIsHeldToAndNotItsReceipt(t *testing.T) {
	job := domain.Job{Name: "csv-export", Goal: "People can download any report", Frozen: []string{"e2e/**"}, Decisions: []string{"Dates are in UTC"},
		Authors:  domain.Authors{Criteria: domain.ByUser, Frozen: domain.ByUser, Decisions: domain.ByAgent},
		Criteria: []domain.Criterion{{CriterionSpec: domain.CriterionSpec{Name: "export", Says: "It returns CSV", Check: "make test", Before: domain.BeforeFails}}},
		Tasks:    []domain.Task{{ID: 1, Name: "api", Check: "go test", State: domain.TaskWaiting}},
	}
	var out bytes.Buffer
	if err := printHeld(&out, job, tasksOf([]domain.Job{job}), time.Now()); err != nil {
		t.Fatal(err)
	}
	want := "csv-export: waiting, 0 of 1 tasks done\nLeader: -\nFrozen: e2e/**\nSet by the user: criteria, frozen paths\nSet by an agent: decisions\n\n" +
		"Goal:\nPeople can download any report\n\nDecisions:\n  - Dates are in UTC\n\n" +
		"Criteria:\n  export: not run\n    It returns CSV\n    check: make test (it failed before the work, as it had to)\n\nTASK "
	if got := out.String(); !strings.HasPrefix(got, want) || strings.Contains(got, "Receipt") || strings.Contains(got, "its last run") {
		t.Errorf("got:\n%s", got)
	}
}

func TestTheCommandOfAFindingIsPickedByItsNumber(t *testing.T) {
	run := func(name string) domain.CheckRun {
		return domain.CheckRun{Ended: time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC), Exited: true, Code: 1, Output: name}
	}
	// floe has the last two of its three findings.
	api := domain.Task{ID: 1, Name: "api", Check: "go test", Run: run("task"), Review: []string{"claude"}, Reviews: domain.Reviews{
		Rounds: 4, Counted: 3, Outcome: domain.ReviewPassed, Commit: "c4",
		Findings: []domain.Finding{{Problem: "second", Command: "false", Commit: "c2", Run: run("second")}, {Problem: "third", Command: "exit 3", Commit: "c3", Run: run("third")}},
	}}
	whole := domain.Result{Jobs: []domain.Job{{Name: "csv", Tasks: []domain.Task{api, {ID: 2, Name: "docs"}}}}}
	for n, output := range map[int]string{2: "second", 3: "third"} {
		what, got, err := pickRun(whole, "", "api", false, n)
		if err != nil || got.Output != output || !strings.HasSuffix(what, ` of the task "api"`) {
			t.Errorf("finding %d: got %q, %+v, %v", n, what, got, err)
		}
	}
	for want, tc := range map[string]struct {
		task string
		n    int
	}{
		`floe no longer has finding 1 of the task "api": it keeps the last 2`:   {"api", 1},
		`the task "api" has 3 findings that counted, so none with the number 4`: {"api", 4},
		`the task "docs" has 0 findings that counted`:                           {"docs", 1},
	} {
		if _, _, err := pickRun(whole, "", tc.task, false, tc.n); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: got %v, want %q", tc, err, want)
		}
	}
	// It is also found by the name of a task that is shown alone.
	if _, got, err := pickRun(domain.Result{Task: &api}, "", "api", false, 3); err != nil || got.Output != "third" {
		t.Errorf("of the task alone: %+v, %v", got, err)
	}

	got := toReviewJSON(api)
	if got.Status != "passed" || got.Reviews != 4 || got.Counted != 3 || len(got.Findings) != 2 || got.Findings[1].Run.ExitCode == nil || *got.Findings[1].Run.ExitCode != 1 {
		t.Errorf("as JSON: %+v", got)
	}
	api.State, api.Round = domain.TaskReviewing, domain.ReviewRound{Commit: "c5", Reviewer: domain.Party{Pane: 4, Session: "work", Window: 4}}
	if got := toReviewJSON(api); got.Status != "running" || got.Commit != "c5" || got.Reviewer != "work:4" {
		t.Errorf("while it is reviewed: %+v", got)
	}
	if toReviewJSON(domain.Task{Name: "docs"}) != nil {
		t.Error("a task without a reviewer has a review")
	}
}

func TestAJobSaysWhyATaskStopped(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)
	const why = "floe brought it back 3 times after a restart, and it got no further"
	job := domain.Job{Name: "export", Tasks: []domain.Task{{ID: 1, Name: "api", State: domain.TaskStopped, Report: heard.Outside(why), Since: now}}}
	var out bytes.Buffer
	if err := printJob(&out, job, tasksOf([]domain.Job{job}), now); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\nWhy \"api\" stopped:\n"+why+"\n") {
		t.Errorf("got:\n%s", out.String())
	}
}

// The user reads all that an agent in a sandbox says, without what their terminal would act on.
func TestTheUserReadsWhatASandboxedAgentSays(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)
	says := func(what string) heard.Text { return heard.From(7, "\x1b]52;c;x\x07"+what) }
	task := domain.Task{
		ID: 1, Name: "api", State: domain.TaskStuck, Since: now, Report: says("report"), Agent: domain.Party{Name: says("server")},
		Failure: domain.CheckFailure{How: "with exit code 1", Output: says("output")},
	}
	retried := domain.Task{ID: 2, Name: "ui", State: domain.TaskWorking, Since: now, TurnFailure: says("overloaded"), RetryAt: now, Agent: domain.Party{Name: says("css")}}
	job := domain.Job{Name: "export", Leader: domain.Party{Pane: 1, Name: says("leader")}, Tasks: []domain.Task{task, retried}}
	all := tasksOf([]domain.Job{job})
	var out bytes.Buffer
	err := errors.Join(
		printJobs(&out, []domain.Job{job}, now), printJob(&out, job, all, now), printTasks(&out, all, all, now),
		printAgents(&out, []domain.WindowInfo{{SessionName: "main", Window: 2, Label: says("label"), Agent: domain.Agent{Kind: "pi", State: domain.AgentBlocked, Message: says("message"), Since: now}}}, now),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, t := range all {
		out.WriteString(taskText(t, "", now))
	}
	for _, want := range []string{"report", "server", "output", "overloaded", "css", "leader", "label", "message"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.ContainsAny(out.String(), "\x1b\x07") || strings.Contains(out.String(), "inside a sandbox") {
		t.Errorf("it prints %q", out.String())
	}
}
