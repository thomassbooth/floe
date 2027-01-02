package store

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

func TestJobsRoundTrip(t *testing.T) {
	f := NewJobs(filepath.Join(t.TempDir(), "sessions.json"))
	if got, err := f.Load(); err != nil || got != nil {
		t.Fatalf("a missing file is no jobs: %v, %v", got, err)
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	want := []domain.Job{
		{ID: 1, Tasks: []domain.Task{
			{ID: 1, Job: 1, Name: "api", Prompt: "build\nit", State: domain.TaskDone, Since: at, Given: at, Begun: at, Report: heard.Outside("ok"), Heard: true,
				Agent: domain.Party{Pane: 2, Name: heard.Outside("server"), Session: "work", Window: 2}},
		}},
		{ID: 3, Name: "csv-export", Goal: "Export any report", Told: true, Dir: "/src", Frozen: []string{"e2e/**", "Makefile"},
			Decisions: []string{"CSV, not Excel", "Dates are\nin UTC"}, Authors: domain.Authors{Criteria: domain.ByUser, Frozen: domain.ByUser, Decisions: domain.ByAgent},
			Bases: []domain.TreeBase{{Worktree: "csv-api", Dir: "/src-worktrees/csv-api", Base: "decaf"}},
			Answers: []domain.Answered{{At: at, Task: "button", Asker: "css", By: "export", Items: []domain.AnsweredItem{
				{Text: "Which\nformat?", Options: []string{"1. CSV", "2. JSON"}, More: 2, Answer: "1. CSV"}, {Text: "The name?", Answer: "export.csv"},
			}}, {At: at, Task: "button", Asker: "css", By: "export", Stuck: "which\nformat?", StuckAt: at,
				Decided: domain.Decided{How: domain.AppliedFile, Added: []string{"format"}, Changed: []string{"docs"}}},
				{At: at, Task: "old", Asker: "css", By: "export", Stuck: "why?", StuckAt: at, Decided: domain.Decided{How: domain.DroppedIt}}}, AnswersLost: 4,
			Dropped: []domain.Dropped{{At: at, Name: "old", State: domain.TaskStuck, Tries: 2, Sandbox: true, Breaches: domain.Breaches{Frozen: 1}}, {At: at, Name: "older", State: domain.TaskWaiting, NeverBegan: true,
				Reviews: domain.Reviews{Rounds: 1, Outcome: domain.ReviewMissed, At: at, Why: "its reviewer's window was closed", Dismissed: 1}}},
			DroppedLost: 1,
			Begun:       at, Planned: 2, Regiven: 1, Crew: []domain.Party{{Pane: 5, Name: heard.Outside("api"), Session: "work", Window: 5}, {Name: heard.Outside("css")}},
			Criteria: []domain.Criterion{
				{CriterionSpec: domain.CriterionSpec{Name: "export", Says: "GET /export returns CSV", Check: "go test ./api", Before: domain.BeforeFails}, State: domain.CheckOver,
					Trial: domain.CheckRun{Ended: at, Took: 1500 * time.Millisecond, Exited: true, Code: 1, How: "with exit code 1", Output: "/state/checks/a.log", Printed: 3 << 20, Cut: true},
					Run:   domain.CheckRun{Ended: at, Took: time.Second, Exited: true}},
				{CriterionSpec: domain.CriterionSpec{Name: "tests", Check: "make test", Before: domain.BeforePasses}, State: domain.CheckFailed, Failure: domain.CheckFailure{How: "with exit code 2", Output: heard.Outside("no\nluck")}},
				{CriterionSpec: domain.CriterionSpec{Name: "tone", Says: "Errors read as the others do"}},
			}, Leader: domain.Party{Pane: 1, Name: heard.Outside("export"), Session: "work", Window: 1}, Tasks: []domain.Task{
				{ID: 2, Job: 3, Name: "button", Prompt: "add it", State: domain.TaskWaiting, After: []domain.TaskID{1, 3}, Since: at,
					Filed: "add one", Command: []string{"codex", "--full"}, Worktree: "csv", Dir: "/src-worktrees/csv", Check: "go test", Retry: domain.Retry{Set: true},
					Tries: 2, Failure: domain.CheckFailure{How: "as it changed what it may not", Output: heard.Outside("e2e/a (frozen)"), Scope: true},
					Touches: []string{"api/**"}, Base: "c0ffee", First: "decaf", Tip: "f00d",
					Run: domain.CheckRun{Ended: at, Took: time.Minute, How: "as floe ended it", Output: "/state/checks/b.log", Printed: 9},
					Looked: domain.Looked{At: at, Changed: 3, Clean: true, Frozen: []string{"e2e/**", "docs/**"},
						Others: []domain.Freeze{{Job: "docs", Globs: []string{"docs/**"}}}},
					Breaches: domain.Breaches{Frozen: 1, Others: 3, Touches: 2, Links: 4}, Past: domain.Past{Times: 2, Tries: 5, NeverBegan: true},
					Review: []string{"claude", "--model", "x"}, ReviewArgs: []string{"/bin/claude", "--model", "x"},
					Committed: true, Left: []string{"coverage.out", "a b.lock"}, LeftMore: 3, ReviewBegan: at,
					Round:  domain.ReviewRound{Reviewer: domain.Party{Pane: 9, Name: heard.Outside("button review"), Session: "work", Window: 9}},
					Finder: domain.Party{Pane: 9, Name: heard.Outside("button review"), Session: "work", Window: 9},
					Reviews: domain.Reviews{Rounds: 3, Outcome: domain.ReviewFound, At: at, Commit: "c0ffee", Counted: 2, Dismissed: 3, Findings: []domain.Finding{
						{Problem: "it had no header", Command: "false", Commit: "decaf",
							Fate: domain.Fate{How: domain.PassedAsItWas, Commit: "decaf", At: at, Same: true, Regiven: 2, ByUser: true, Stuck: true}},
						{Problem: "it loses the last row", Command: "go test\n./api", Commit: "c0ffee", Output: "FAIL\nTestCSV", Paths: []string{"api/export.go", "go.mod"},
							Run: domain.CheckRun{Ended: at, Took: time.Second, Exited: true, Code: 1, Output: "/state/checks/c.log", Printed: 12}, Fate: domain.Fate{Stuck: true}},
					}, Refused: 2, Refusals: []domain.Refusal{{Problem: "no case", Paths: []string{"e2e/a (frozen)"}, Commit: "c0ffee", At: at}}},
					// Its window has closed, and its number may be another's by now.
					Agent: domain.Party{Name: heard.Outside("css"), Session: "work", Window: 3}},
			}},
		{ID: 4, Name: "unplanned", State: domain.JobPaused, Why: "paused by its leader", Since: at},
		{ID: 5, Name: "resumed", Since: at, Tasks: []domain.Task{
			{ID: 6, Job: 5, Name: "unheard", State: domain.TaskStopped, Since: at, Agent: domain.Party{Name: heard.Outside("css")}},
			{ID: 7, Job: 5, Name: "cut", State: domain.TaskWorking, Since: at, Agent: domain.Party{Name: heard.Outside("css")}, Command: []string{"codex"}, CommandArgs: []string{"/bin/codex"}, Revivals: 2},
		}},
	}
	if err := f.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := f.Load()
	if err != nil {
		t.Fatal(err)
	}
	want[0].Tasks[0].Agent.Pane, want[1].Leader.Pane = 0, 0
	want[1].Tasks[0].Agent = domain.Party{Name: heard.Outside("css")}
	want[1].Crew[0].Pane = 0
	want[1].Tasks[0].Round.Reviewer.Pane, want[1].Tasks[0].Finder.Pane = 0, 0
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// TestJobsOfFloe027StillLoad has a file as v0.27.0 wrote it, which knew nothing of what
// became of a finding, of paths that one names or of what was decided for a stuck task.
func TestJobsOfFloe027StillLoad(t *testing.T) {
	f := NewJobs(filepath.Join(t.TempDir(), "sessions.json"))
	const file = `{"version":3,"jobs":[{"id":1,"name":"export","leader":{"name":"export","session":"work","window":1},"told":true,
"answers":[{"at":"2026-01-01T00:00:00Z","task":"api","asker":"api","by":"export","items":[{"text":"Which?","options":["1. CSV"],"answer":"1. CSV"}]}],
"tasks":[{"id":1,"name":"api","prompt":"build it","state":"done","agent":{"name":"api"},"since":"2026-01-01T00:00:00Z","worktree":"csv-api",
"review":["claude"],"review_args":["/bin/claude"],"reviewer":{"name":"api review","session":"work","window":3},
"reviews":{"rounds":2,"outcome":"passed","at":"2026-01-01T00:00:00Z","commit":"c2","counted":1,
"findings":[{"problem":"it loses the last row","command":"go test","commit":"c1","run":{"ended":"2026-01-01T00:00:00Z","took_ms":20,"exited":true,"code":1}}]}}]}]}`
	if err := os.WriteFile(f.path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := f.Load()
	if err != nil || len(got) != 1 || len(got[0].Tasks) != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
	api := got[0].Tasks[0]
	if rv := api.Reviews; rv.Outcome != domain.ReviewPassed || rv.Refused != 0 || len(rv.Findings) != 1 || rv.Findings[0].Fate != (domain.Fate{}) || rv.Findings[0].Paths != nil {
		t.Errorf("its reviews are %+v", rv)
	}
	if !api.Finder.IsUser() || got[0].Answers[0].Decided.How != domain.NoDecision || got[0].Answers[0].Items[0].Answer != "1. CSV" {
		t.Errorf("got %+v", got[0])
	}
	// What became of the finding is told from how the last review ended.
	var js domain.Jobs
	js.Restore(got, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if fate := js.List()[0].Tasks[0].Reviews.Findings[0].Fate; fate.How != domain.PassedLater || fate.Commit != "c2" {
		t.Errorf("the finding came to %+v", fate)
	}
}

// TestJobsFromBeforeOneCouldBePausedRun has a file as v0.28.0 wrote it.
func TestJobsFromBeforeOneCouldBePausedRun(t *testing.T) {
	f := NewJobs(filepath.Join(t.TempDir(), "sessions.json"))
	const file = `{"version":3,"jobs":[
{"id":1,"name":"export","goal":"CSV","leader":{"name":"export","session":"work","window":1},"criteria":[{"check":"make test"}],"told":false,"dir":"/src","set_by":{"criteria":"user"},
"begun":"2026-01-01T00:00:00Z","planned":1,"crew":[{"name":"api","session":"work","window":2}],
"tasks":[{"id":1,"name":"api","prompt":"build it","state":"working","agent":{"name":"api","session":"work","window":2},"since":"2026-01-01T00:00:00Z","given":"2026-01-01T00:00:00Z","begun":"2026-01-01T00:00:00Z","command":["codex"],"dir":"/src"}]},
{"id":2,"told":false,"tasks":[{"id":2,"name":"docs","prompt":"say how","state":"done","agent":{"name":"docs"},"since":"2026-01-01T00:00:00Z","report":"ok"}]}]}`
	if err := os.WriteFile(f.path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := f.Load()
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, j := range got {
		if j.State != domain.JobRunning || j.Paused() || j.Why != "" || !j.Since.IsZero() {
			t.Errorf("the job %q is %v, %q", j.Title(), j.State, j.Why)
		}
	}
}

func TestJobsSavedWhenOneCouldOnlyWaitForOneOther(t *testing.T) {
	dir := t.TempDir()
	saved := `{"version":1,"jobs":[{"id":2,"name":"button","task":"x","state":"waiting","agent":{"name":"css"},"after":1,"since":"2026-01-01T00:00:00Z"}]}`
	if err := os.WriteFile(filepath.Join(dir, "jobs.json"), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := NewJobs(filepath.Join(dir, "sessions.json")).Load()
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0].Tasks[0].After, []domain.TaskID{1}) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestJobsFromBeforeFloeRanChecks(t *testing.T) {
	dir := t.TempDir()
	saved := `{"version":2,"jobs":[{"id":1,"name":"csv","goal":"x","check":"make test","tasks":[
		{"id":1,"name":"api","prompt":"x","state":"done","check":"go test","retry":0,"agent":{"name":"api"},"since":"2026-01-01T00:00:00Z"}]}]}`
	if err := os.WriteFile(filepath.Join(dir, "jobs.json"), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := NewJobs(filepath.Join(dir, "sessions.json")).Load()
	if err != nil {
		t.Fatal(err)
	}
	var jobs domain.Jobs
	jobs.Restore(loaded, time.Now())
	if checks, _ := jobs.ToCheck(); len(checks) != 0 || !jobs.List()[0].Told || jobs.List()[0].Status() != "done" {
		t.Errorf("what was done long ago is checked: %+v", checks)
	}
}

func TestTheOneCheckOfAnOlderFloeIsACriterionWithoutAName(t *testing.T) {
	dir := t.TempDir()
	saved := `{"version":2,"jobs":[{"id":1,"name":"csv","goal":"x","check":"make test","check_state":"failed",
		"check_failure":{"how":"with exit code 2","output":"no"},"tasks":[
		{"id":1,"name":"api","prompt":"x","state":"done","agent":{"name":"api"},"since":"2026-01-01T00:00:00Z"}]}]}`
	if err := os.WriteFile(filepath.Join(dir, "jobs.json"), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	f := NewJobs(filepath.Join(dir, "sessions.json"))
	loaded, err := f.Load()
	want := []domain.Criterion{{
		CriterionSpec: domain.CriterionSpec{Check: "make test"}, State: domain.CheckFailed,
		Failure: domain.CheckFailure{How: "with exit code 2", Output: heard.Outside("no")},
	}}
	if err != nil || len(loaded) != 1 || !reflect.DeepEqual(loaded[0].Criteria, want) || !loaded[0].FailedCheck() {
		t.Fatalf("got %+v, %v", loaded, err)
	}
	// Nobody kept who set it then, so floe does not say who did, and no agent may be rid of it.
	if loaded[0].Authors != (domain.Authors{}) || !loaded[0].Guarded() {
		t.Fatalf("it is whose: %+v", loaded[0].Authors)
	}
	if err := f.Save(loaded); err != nil {
		t.Fatal(err)
	}
	if again, err := f.Load(); err != nil || !reflect.DeepEqual(again[0].Criteria, want) {
		t.Errorf("got %+v, %v", again, err)
	}
}

func TestJobsThatMakeNoSenseAreKeptAside(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "jobs.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"jobs":[{"state":"odd"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f := NewJobs(filepath.Join(dir, "sessions.json"))
	if got, err := f.Load(); err == nil || got != nil || !strings.Contains(err.Error(), path+".backup-1") {
		t.Fatalf("got %v, %v", got, err)
	}
	if err := f.Save(nil); err != nil {
		t.Fatal(err)
	}
}

// The file is as floe 0.25 wrote it.
func TestJobsOfAnOlderFloeAreKeptWithTheirReports(t *testing.T) {
	dir := t.TempDir()
	saved := `{"version": 1, "jobs": [
		{"id": 1, "name": "old", "task": "first of all", "state": "done", "giver": {"name": "export", "session": "work", "window": 1}, "agent": {"name": "server", "session": "work", "window": 2},
			"since": "2026-01-01T00:01:00Z", "given": "2026-01-01T00:00:00Z", "begun": "2026-01-01T00:00:00Z", "report": "did it"},
		{"id": 2, "name": "api", "task": "build it", "state": "done", "giver": {"name": "export", "session": "work", "window": 1}, "agent": {"name": "server", "session": "work", "window": 2},
			"since": "2026-01-01T00:05:00Z", "given": "2026-01-01T00:02:00Z", "begun": "2026-01-01T00:02:00Z", "report": "GET /export\nstreams CSV"},
		{"id": 4, "name": "mine", "task": "for me", "state": "stopped", "agent": {"name": "docs"},
			"since": "2026-01-01T00:05:00Z", "given": "2026-01-01T00:02:00Z", "report": "it was interrupted"},
		{"id": 5, "name": "button", "task": "add it", "state": "working", "giver": {"name": "export", "session": "work", "window": 1}, "agent": {"name": "css", "session": "work", "window": 3},
			"after": [2], "since": "2026-01-01T00:05:00Z", "given": "2026-01-01T00:03:00Z", "begun": "2026-01-01T00:05:00Z"}
	]}`
	if err := os.WriteFile(filepath.Join(dir, "jobs.json"), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	f := NewJobs(filepath.Join(dir, "sessions.json"))
	got, err := f.Load()
	if err != nil {
		t.Fatal(err)
	}
	at := func(minute int) time.Time { return time.Date(2026, 1, 1, 0, minute, 0, 0, time.UTC) }
	export := domain.Party{Name: heard.Outside("export"), Session: "work", Window: 1}
	server := domain.Party{Name: heard.Outside("server"), Session: "work", Window: 2}
	want := []domain.Job{
		{ID: 1, Leader: export, Tasks: []domain.Task{
			{ID: 1, Job: 1, Name: "old", Prompt: "first of all", State: domain.TaskDone, Agent: server, Since: at(1), Given: at(0), Begun: at(0), Report: heard.Outside("did it"), Heard: true},
		}},
		{ID: 2, Leader: export, Tasks: []domain.Task{
			{ID: 2, Job: 2, Name: "api", Prompt: "build it", State: domain.TaskDone, Agent: server, Since: at(5), Given: at(2), Begun: at(2), Report: heard.Outside("GET /export\nstreams CSV"), Heard: true},
			{ID: 5, Job: 2, Name: "button", Prompt: "add it", State: domain.TaskWorking, After: []domain.TaskID{2}, Agent: domain.Party{Name: heard.Outside("css"), Session: "work", Window: 3}, Since: at(5), Given: at(3), Begun: at(5)},
		}},
		{ID: 3, Tasks: []domain.Task{
			{ID: 4, Job: 3, Name: "mine", Prompt: "for me", State: domain.TaskStopped, Agent: domain.Party{Name: heard.Outside("docs")}, Since: at(5), Given: at(2), Report: heard.Outside("it was interrupted"), Heard: true},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}

	// What this floe writes in its place says the same. Its windows are open.
	for i := range got {
		if !got[i].Leader.IsUser() {
			got[i].Leader.Pane = 1
		}
		for k := range got[i].Tasks {
			if got[i].Tasks[k].Agent.Window != 0 {
				got[i].Tasks[k].Agent.Pane = 2
			}
		}
	}
	if err := f.Save(got); err != nil {
		t.Fatal(err)
	}
	if again, err := f.Load(); err != nil || !reflect.DeepEqual(again, want) {
		t.Fatalf("saved again it is %+v, %v", again, err)
	}
}

func TestJobsFromBeforeToldWasSavedCountAsTold(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	raw := `{"version":2,"jobs":[{"id":1,"name":"export","leader":{"name":"lead"},"check":"make","check_state":"STATE","tasks":[{"id":1,"name":"api","state":"done","agent":{"name":"w"}}]}]}`
	for state, told := range map[string]bool{"failed": true, "running": false} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), "jobs.json"), []byte(strings.Replace(raw, "STATE", state, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		saved, err := NewJobs(path).Load()
		if err != nil {
			t.Fatal(err)
		}
		var jobs domain.Jobs
		jobs.Restore(saved, time.Now())
		if got := jobs.List()[0].Told; got != told {
			t.Errorf("with its check %s, told is %v", state, got)
		}
	}
}

func TestWhatChecksPrintedGoesOnceNoJobNamesIt(t *testing.T) {
	dir := t.TempDir()
	f := NewJobs(filepath.Join(dir, "sessions.json"))
	now := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	f.now = func() time.Time { return now }
	outputs := OutputsDir(filepath.Join(dir, "sessions.json"))
	if err := os.MkdirAll(filepath.Join(outputs, "folder.log"), 0o700); err != nil {
		t.Fatal(err)
	}
	put := func(name string, age time.Duration) string {
		t.Helper()
		path := filepath.Join(outputs, name)
		if err := os.WriteFile(path, []byte("out"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
		return path
	}
	old := 2 * outputGrace
	job := domain.Job{ID: 1, Name: "csv", Criteria: []domain.Criterion{{
		CriterionSpec: domain.CriterionSpec{Name: "export", Check: "make"},
		Trial:         domain.CheckRun{Ended: now, Output: put("trial.log", old)}, Run: domain.CheckRun{Ended: now, Output: put("run.log", old)},
	}}, Tasks: []domain.Task{{ID: 1, Name: "api", Run: domain.CheckRun{Ended: now, Output: put("task.log", old)}}}}
	job.Tasks[0].Reviews.Findings = []domain.Finding{{Problem: "it is wrong", Command: "false", Run: domain.CheckRun{Ended: now, Output: put("finding.log", old)}}}
	// One of a run that the job may yet hear of, one that is not floe's, and one elsewhere.
	put("earlier.log", old)
	put("fresh.log", time.Minute)
	put("notes.txt", old)
	elsewhere := filepath.Join(dir, "elsewhere.log")
	if err := os.WriteFile(elsewhere, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	job.Tasks = append(job.Tasks, domain.Task{ID: 2, Name: "ui", Run: domain.CheckRun{Ended: now, Output: elsewhere}})

	left := func() string {
		t.Helper()
		entries, err := os.ReadDir(outputs)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return strings.Join(names, " ")
	}
	if err := f.Save([]domain.Job{job}); err != nil {
		t.Fatal(err)
	}
	if got := left(); got != "finding.log folder.log fresh.log notes.txt run.log task.log trial.log" {
		t.Errorf("with the job, there are %s", got)
	}
	if err := f.Save(nil); err != nil {
		t.Fatal(err)
	}
	if got := left(); got != "folder.log fresh.log notes.txt" {
		t.Errorf("once the job is dropped, there are %s", got)
	}
	if _, err := os.Stat(elsewhere); err != nil {
		t.Errorf("a file outside the folder: %v", err)
	}
	// Without the folder there is nothing to do.
	if err := os.RemoveAll(outputs); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(nil); err != nil {
		t.Fatal(err)
	}
}

// The names of the jobs that were ever in a sandbox are kept with the jobs, and so is
// which tasks are in one and which were given from inside.
func TestWhatWasInASandboxIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	f := NewJobs(path)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	want := []domain.Job{{ID: 1, Name: "boxed", Goal: "x", Sandbox: true, Begun: at, Tasks: []domain.Task{
		{ID: 1, Job: 1, Name: "api", Prompt: "x", Since: at, Given: at, Sandbox: true, Inside: true, Run: domain.CheckRun{Ended: at, Exited: true, Sandbox: true}},
		{ID: 2, Job: 1, Name: "css", Prompt: "x", Since: at, Given: at, Sandbox: true},
	}}}
	f.KeepSandboxed([]string{"gone", "boxed"})
	if err := f.Save(want); err != nil {
		t.Fatal(err)
	}
	again := NewJobs(path)
	got, err := again.Load()
	if err != nil || len(got) != 1 || !got[0].Sandbox {
		t.Fatalf("got %+v, %v", got, err)
	}
	for i, task := range got[0].Tasks {
		if w := want[0].Tasks[i]; task.Sandbox != w.Sandbox || task.Inside != w.Inside || task.Run.Sandbox != w.Run.Sandbox {
			t.Errorf("the task %s came back as %+v", w.Name, task)
		}
	}
	if names := again.Sandboxed(); !slices.Equal(names, []string{"gone", "boxed"}) {
		t.Errorf("the names came back as %q", names)
	}
	// A file from before there were such jobs has none.
	old := NewJobs(filepath.Join(t.TempDir(), "sessions.json"))
	if err := old.Save([]domain.Job{{ID: 1, Name: "plain", Goal: "x", Begun: at}}); err != nil {
		t.Fatal(err)
	}
	if got, err := old.Load(); err != nil || len(got) != 1 || got[0].Sandbox || len(old.Sandboxed()) != 0 {
		t.Errorf("got %+v, %v, %q", got, err, old.Sandboxed())
	}
}
