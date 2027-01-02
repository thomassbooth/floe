package domain

import (
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/heard"
)

func TestAGlobIsForThePathsItNames(t *testing.T) {
	for _, tc := range []struct {
		glob  string
		paths string
		not   string
	}{
		{"Makefile", "Makefile", "makefile docs/Makefile Makefile.old"},
		{"*.md", "README.md", "docs/guide.md README.mdx"},
		{"docs", "docs docs/guide.md docs/img/a.png", "docs.md src/docs"},
		{"docs/", "docs/guide.md", "README.md"},
		{"docs/*", "docs/guide.md docs/img/a.png", "docs.md"},
		{"docs/*.md", "docs/guide.md", "docs/img/guide.md docs/a.png"},
		{"**", "a a/b/c", ""},
		{"e2e/**", "e2e/a_test.go e2e/data/x/y", "internal/e2e/a_test.go"},
		{"**/*_test.go", "a_test.go e2e/a_test.go a/b/c_test.go", "a/b/c.go"},
		{"**/testdata", "testdata/a a/testdata/b/c", "a/testdata.go"},
		{"src/**/gen/*.go", "src/gen/a.go src/a/b/gen/a.go", "src/a/gen.go gen/a.go"},
		{"internal/?.go", "internal/a.go", "internal/ab.go internal/a/b.go"},
		{"v[0-9]/api.go", "v1/api.go", "vx/api.go"},
		{"a b/c", "a b/c", ""},
	} {
		for p := range strings.FieldsSeq(strings.ReplaceAll(tc.paths, "a b/c", "a\x00b/c")) {
			if p = strings.ReplaceAll(p, "\x00", " "); !GlobMatches(tc.glob, p) {
				t.Errorf("%q is not for %q", tc.glob, p)
			}
		}
		for p := range strings.FieldsSeq(tc.not) {
			if GlobMatches(tc.glob, p) {
				t.Errorf("%q is for %q", tc.glob, p)
			}
		}
		if text := globMistake("frozen", tc.glob); text != "" {
			t.Errorf("%q is refused: %s", tc.glob, text)
		}
	}
}

func TestAGlobThatMeansNothingIsAMistake(t *testing.T) {
	for glob, want := range map[string]string{
		"":                       "an empty path",
		"/etc":                   "starts with a slash",
		"!docs":                  "no exceptions",
		"a/../b":                 "without //, . and ..",
		"./a":                    "without //, . and ..",
		"a//b":                   "without //, . and ..",
		"src**":                  "put it between slashes",
		"a/[b":                   "a [ is not closed",
		`a\b`:                    "write paths with slashes",
		"a\x07":                  "control characters",
		"**/**/**/**":            "more than 3 times",
		strings.Repeat("a", 201): "too long",
	} {
		if text := globMistake("frozen", glob); !strings.Contains(text, want) {
			t.Errorf("%q: got %q, want %q", glob, text, want)
		}
	}
}

func TestABreachNamesEachPathThatMayNotChangeAndWhy(t *testing.T) {
	changed := []string{"Makefile", "api/export.go", "api/export_test.go", "docs/api.md", "e2e/export_test.go"}
	for _, tc := range []struct {
		scope Scope
		want  string
	}{
		{Scope{}, ""},
		{Scope{Frozen: []string{"vendor/**"}}, ""},
		{Scope{Frozen: []string{"e2e/**", "Makefile"}}, "Makefile (frozen)\ne2e/export_test.go (frozen)"},
		{Scope{Touches: []string{"api", "docs/*.md", "Makefile", "e2e"}}, ""},
		{Scope{Touches: []string{"api/**"}}, "Makefile (not in its touches)\ndocs/api.md (not in its touches)\ne2e/export_test.go (not in its touches)"},
		// What is frozen may not change, whatever a task touches.
		{Scope{Frozen: []string{"**/*_test.go"}, Touches: []string{"api/**", "e2e/**", "Makefile"}}, "api/export_test.go (frozen)\ndocs/api.md (not in its touches)\ne2e/export_test.go (frozen)"},
	} {
		if got := tc.scope.Breach(changed, nil, nil); got != tc.want {
			t.Errorf("%+v: got %q, want %q", tc.scope, got, tc.want)
		}
	}
	var many []string
	for range 100 {
		many = append(many, "e2e/x")
	}
	if got := (Scope{Frozen: []string{"e2e"}}).Breach(many, nil, nil); strings.Count(got, "\n") != 40 || !strings.HasSuffix(got, "\nand 60 more") {
		t.Errorf("of many it says:\n%s", got)
	}
}

// onAPI is what git calls the branch of the task api in export.
const onAPI = "refs/heads/csv-api"

// scopedExport is the job of export with paths frozen and a task that touches only some,
// each task in a worktree of its own.
func scopedExport() JobSpec {
	spec := export()
	spec.Frozen = []string{"e2e/**"}
	spec.Tasks[0].Worktree = "csv-button"
	spec.Tasks[1].Touches, spec.Tasks[1].Retry = []string{"api/**"}, Retry{}
	return spec
}

func TestASpecWithAScopeNeedsAWorktreeForEachTask(t *testing.T) {
	texts := func(spec JobSpec) string {
		var out []string
		for _, m := range spec.Validate() {
			out = append(out, m.Field+": "+m.Text)
		}
		return strings.Join(out, "\n")
	}
	if got := texts(scopedExport()); got != "" {
		t.Errorf("a spec with a scope is refused: %s", got)
	}
	spec := scopedExport()
	spec.Tasks[0].Worktree = ""
	if got := texts(spec); !strings.HasPrefix(got, `worktree: the task "button" has no worktree, and with frozen in the file`) {
		t.Errorf("without a worktree: %q", got)
	}
	spec.Frozen = nil
	if got := texts(spec); got != "" {
		t.Errorf("a task that is held to nothing needs none: %q", got)
	}
	spec.Tasks[1].Worktree = ""
	if got := texts(spec); !strings.HasPrefix(got, `touches: the task "api" has touches but no worktree`) {
		t.Errorf("touches without a worktree: %q", got)
	}
	spec = scopedExport()
	spec.Tasks[0].Worktree = "csv-api"
	if got := texts(spec); !strings.HasPrefix(got, `worktree: the task "api" shares the worktree "csv-api" with "button"`) {
		t.Errorf("a shared worktree: %q", got)
	}
	spec = scopedExport()
	spec.Frozen, spec.Tasks[1].Touches = []string{"/e2e"}, []string{"api/**", "a//b"}
	if got := texts(spec); !strings.Contains(got, "frozen: frozen has \"/e2e\", which starts with a slash") ||
		!strings.Contains(got, `touches: the task "api"'s touches has "a//b"`) {
		t.Errorf("globs that mean nothing: %q", got)
	}
}

// scoped is the job of scopedExport, led by lead, whose task api began from the commit
// "c0ffee" and is said to be done.
func scoped(t *testing.T, change func(*JobSpec)) (*jobsAt, Task) {
	t.Helper()
	js := newJobsAt(t)
	spec := scopedExport()
	if change != nil {
		change(&spec)
	}
	api := js.applies(spec, lead, true).Tasks[1]
	if !api.Unbased() {
		t.Fatalf("it needs no commit to begin from: %+v", api)
	}
	if r := js.BaseRequest(api); r.Kind != TreeHead || r.Dir != "/src" || !js.Ground(api.ID, TreeResult{ID: r.ID, Head: "c0ffee", Branch: onAPI}, js.tick()) {
		t.Fatalf("it cannot begin: %+v", r)
	}
	js.Begin(api.ID, js.tick())
	return js, js.says(api.Agent.Pane, "GET /export")
}

// changed says what the one task that floe has to look at changed.
func (js *jobsAt) changed(paths ...string) {
	js.t.Helper()
	requests := js.ToScope()
	if len(requests) != 1 || requests[0].Kind != TreeChanges || requests[0].Commit != "c0ffee" || requests[0].Dir != "/src" {
		js.t.Fatalf("to scope: %+v", requests)
	}
	if !js.Scoped(TreeResult{ID: requests[0].ID, Paths: paths, Branch: onAPI}, js.tick()) {
		js.t.Fatal("what it changed did not count")
	}
}

func TestATaskIsCheckedOnlyOnceItChangedNothingThatItMayNot(t *testing.T) {
	js, api := scoped(t, nil)
	if api.State != TaskChecking || !api.Scoping {
		t.Fatalf("got %+v", api)
	}
	if checks, _ := js.ToCheck(); len(checks) != 0 {
		t.Fatalf("its check runs before floe knows what it changed: %+v", checks)
	}
	js.changed("api/export.go", "e2e/export_test.go", "go.mod")
	got := js.named("api")
	if got.State != TaskWorking || !got.Untold || got.Tries != 1 || !got.Failure.Scope ||
		got.Failure.Output.ForUser() != "e2e/export_test.go (frozen)\ngo.mod (not in its touches)" {
		t.Fatalf("after a breach: %+v", got)
	}
	says := js.Setback(got)
	for _, want := range []string{
		`Your task "api" is not done yet: its check failed, as it changed what it may not.`, "since the commit c0ffee that it began from, committed or not:\n",
		"> e2e/export_test.go (frozen)\n> go.mod (not in its touches)\n", "Frozen for all of the job: e2e/**\n", "This task touches only: api/**\n",
		"Put these back as they were", "You have 3 tries left.", `floe task done --task '#2' "REPORT"`,
	} {
		if !strings.Contains(says, want) {
			t.Errorf("no %q in:\n%s", want, says)
		}
	}
	if len(js.ToScope()) != 0 {
		t.Error("floe still looks at what it changed")
	}

	js.says(api.Agent.Pane, "put back")
	js.changed("api/export.go")
	if got := js.named("api"); got.State != TaskChecking || got.Scoping || !got.Failure.Scope {
		t.Fatalf("in scope: %+v", got)
	}
	js.checked(red)
	if got := js.named("api"); got.Tries != 2 || got.Failure.Scope || !strings.Contains(js.Setback(got), "The check is:\ngo test\n") {
		t.Fatalf("after its check failed: %+v", got)
	}
	// Once its check has passed floe looks again, as the check or the agent can have
	// changed more since.
	js.says(api.Agent.Pane, "fixed")
	js.changed("api/export.go")
	js.checked(CheckFailure{})
	if got := js.named("api"); got.State != TaskChecking || !got.Scoping || !got.Checked {
		t.Fatalf("once its check passed: %+v", got)
	}
	if checks, _ := js.ToCheck(); len(checks) != 0 {
		t.Fatalf("its check runs again: %+v", checks)
	}
	js.changed("api/export.go", "e2e/golden.txt")
	if got := js.named("api"); got.State != TaskWorking || got.Tries != 3 || got.Failure.Output.ForUser() != "e2e/golden.txt (frozen)" {
		t.Fatalf("after a breach by its check: %+v", got)
	}
	js.says(api.Agent.Pane, "fixed again")
	js.changed("api/export.go")
	js.checked(CheckFailure{})
	js.changed("api/export.go")
	if got := js.named("api"); got.State != TaskDone || got.Report.ForUser() != "fixed again" || got.Failure.Failed() {
		t.Fatalf("got %+v", got)
	}
}

func TestATaskWithoutACheckIsDoneOnceItChangedNothingThatItMayNot(t *testing.T) {
	js, api := scoped(t, func(spec *JobSpec) { spec.Tasks[1].Check, spec.Tasks[1].Retry = "", Retry{Set: true, Times: 1} })
	js.changed("e2e/a")
	if got := js.named("api"); got.State != TaskWorking || !strings.Contains(js.Setback(got), "This is the last try") {
		t.Fatalf("after a breach: %+v", got)
	}
	js.says(api.Agent.Pane, "again")
	js.changed("e2e/a")
	if got := js.named("api"); got.State != TaskStopped || got.Report.ForUser() != "it was tried 2 times, and the last time its check failed, as it changed what it may not" {
		t.Fatalf("out of tries: %+v", got)
	}
	// One that stopped can still be done.
	js.says(api.Agent.Pane, "undone")
	js.changed()
	if got := js.named("api"); got.State != TaskDone || got.Report.ForUser() != "undone" {
		t.Fatalf("got %+v", got)
	}
}

func TestWhatGitCannotTellCountsAsAFailedCheck(t *testing.T) {
	js, _ := scoped(t, nil)
	id := js.ToScope()[0].ID
	if js.Scoped(TreeResult{ID: id + 100}, js.tick()) || !js.Scoped(TreeResult{ID: id, Err: "git diff: bad object c0ffee"}, js.tick()) {
		t.Fatal("it took the wrong one")
	}
	got := js.named("api")
	if got.State != TaskWorking || got.Failure.How != "as floe could not tell what the task changed" {
		t.Fatalf("got %+v", got)
	}
	if says := js.Setback(got); !strings.Contains(says, "git said:\n> git diff: bad object c0ffee\n") {
		t.Errorf("it is told:\n%s", says)
	}
	if js.Scoped(TreeResult{ID: id}, js.tick()) {
		t.Error("an old answer counted")
	}
}

func TestATaskDoesNotBeginInAWorktreeThatHasChangesAlready(t *testing.T) {
	js := newJobsAt(t)
	api := js.applies(scopedExport(), lead, true).Tasks[1]
	r := js.BaseRequest(api)
	if js.Ground(api.ID, TreeResult{ID: r.ID, Head: "c0ffee", Branch: onAPI, Paths: []string{"a", "b", "c", "d", "e", "f", "g"}}, js.tick()) {
		t.Fatal("it can begin")
	}
	got := js.named("api")
	if got.State != TaskStopped || got.Base != "" || !strings.Contains(got.Report.ForUser(), "its worktree has changes that are not committed") ||
		!strings.HasSuffix(got.Report.ForUser(), "They are a, b, c, d, e and 2 more") {
		t.Fatalf("got %+v", got)
	}
	if news := js.News(lead.Pane); len(news) != 1 || news[0].ID != api.ID {
		t.Errorf("its leader hears of %+v", news)
	}

	js = newJobsAt(t)
	api = js.applies(scopedExport(), lead, true).Tasks[1]
	if js.Ground(api.ID, TreeResult{Err: "git rev-parse: not a git repository"}, js.tick()) {
		t.Fatal("it can begin where git cannot tell")
	}
	if got := js.named("api"); got.State != TaskStopped || !strings.HasSuffix(got.Report.ForUser(), "what the task changed: git rev-parse: not a git repository") {
		t.Fatalf("got %+v", got)
	}
}

func TestATaskThatIsHeldToNothingBeginsWhateverItsWorktreeIsLike(t *testing.T) {
	js := newJobsAt(t)
	api := js.applies(export(), lead, true).Tasks[1]
	if !js.Ground(api.ID, TreeResult{Err: "git is not installed"}, js.tick()) || js.named("api").Base != "" {
		t.Fatal("it cannot begin without git")
	}
	// Nor is it charged later with what lay there before it began.
	if !js.Ground(api.ID, TreeResult{Head: "c0ffee", Branch: onAPI, Paths: []string{"notes"}}, js.tick()) || js.named("api").Base != "" {
		t.Fatal("it cannot begin with changes, or is to be held to them")
	}
	js.Begin(api.ID, js.tick())
	spec := export()
	spec.Frozen, spec.Tasks[0].Worktree = []string{"e2e"}, "csv-button"
	if j := js.applies(spec, Party{}, false); !slices.Equal(j.Unheld(), []string{"api"}) {
		t.Fatalf("not held are %q", j.Unheld())
	}
	if got := js.says(api.Agent.Pane, "done"); got.Scoping {
		t.Fatalf("floe looks at what it changed: %+v", got)
	}
}

func TestWhatIsFrozenLaterHoldsForATaskThatBeganInACleanWorktree(t *testing.T) {
	js := newJobsAt(t)
	api := js.applies(export(), lead, true).Tasks[1]
	if !js.Ground(api.ID, TreeResult{Head: "c0ffee", Branch: onAPI}, js.tick()) || js.named("api").Base != "c0ffee" {
		t.Fatal("it has no commit that it began from")
	}
	js.Begin(api.ID, js.tick())
	if got := js.says(api.Agent.Pane, "done"); got.Scoping {
		t.Fatalf("floe looks at what it changed: %+v", got)
	}
	spec := export()
	spec.Frozen, spec.Tasks[0].Worktree = []string{"e2e"}, "csv-button"
	if plan, err := js.Plan(spec, Party{}, false); err != nil || !plan.Refrozen || !plan.Changes() {
		t.Fatalf("plan %+v: %v", plan, err)
	}
	js.checked(red)
	if j := js.applies(spec, Party{}, false); len(j.Unheld()) != 0 {
		t.Fatalf("not held are %q", j.Unheld())
	}
	if got := js.says(api.Agent.Pane, "done"); !got.Scoping {
		t.Fatalf("floe does not look at what it changed: %+v", got)
	}
}

func TestWhatIsFrozenStaysIfAFileLeavesItOut(t *testing.T) {
	js := newJobsAt(t)
	js.applies(scopedExport(), lead, true)
	spec := scopedExport()
	spec.Frozen = nil
	spec.Tasks = append(spec.Tasks, TaskSpec{Name: "docs", Agent: []string{"claude"}, Prompt: "write them"})
	js.wontApply(`the task "docs" has no worktree, and the job has frozen paths`, spec, lead, false)
	spec.Tasks[2].Worktree = "csv-docs"
	if j := js.applies(spec, lead, false); !slices.Equal(j.Frozen, []string{"e2e/**"}) {
		t.Errorf("frozen is %q", j.Frozen)
	}
	// A task that has begun keeps what it touches.
	api := js.named("api")
	js.Ground(api.ID, TreeResult{Head: "c0ffee", Branch: onAPI}, js.tick())
	js.Begin(api.ID, js.tick())
	spec.Tasks[1].Touches = nil
	js.wontApply(`the task "api" is working, so its touches cannot change any more`, spec, lead, false)
}

func TestATaskIsToldWhatItMayChangeWithItsTask(t *testing.T) {
	js := newJobsAt(t)
	j := js.applies(scopedExport(), lead, true)
	if says := js.Brief(j.Tasks[1]); !strings.Contains(says, "floe looks at what changed in your worktree since now, committed or not. These are frozen, so leave them as they are: e2e/**. Change only: api/**.\n") {
		t.Errorf("api is told:\n%s", says)
	}
	if says := js.Brief(j.Tasks[0]); !strings.Contains(says, "leave them as they are: e2e/**.\n") || strings.Contains(says, "Change only") {
		t.Errorf("button is told:\n%s", says)
	}
	js = newJobsAt(t)
	if says := js.Brief(js.applies(export(), lead, true).Tasks[1]); strings.Contains(says, "worktree") {
		t.Errorf("one that is held to nothing is told:\n%s", says)
	}
}

func TestATaskThatWasCheckedWhenFloeStoppedIsLookedAtAgain(t *testing.T) {
	js, _ := scoped(t, nil)
	js.changed("api/a.go")
	saved := js.List()
	js.Restore(saved, js.tick())
	got := js.named("api")
	if got.State != TaskChecking || !got.Scoping || got.Base != "c0ffee" {
		t.Fatalf("got %+v", got)
	}
	js.changed("api/a.go")
	js.checked(CheckFailure{})
	// Also one whose check had passed by then: both run again.
	js.Restore(js.List(), js.tick())
	if got := js.named("api"); got.State != TaskChecking || !got.Scoping || got.Checked {
		t.Fatalf("got %+v", got)
	}
	js.changed("api/a.go")
	js.checked(CheckFailure{})
	js.changed("api/a.go")
	if got := js.named("api"); got.State != TaskDone {
		t.Fatalf("got %+v", got)
	}
}

func TestATaskGivenAgainGoesOnFromTheCommitItBeganFrom(t *testing.T) {
	js, api := scoped(t, func(spec *JobSpec) { spec.Tasks[1].Retry = Retry{Set: true} })
	js.changed("e2e/a")
	if got := js.named("api"); got.State != TaskStopped {
		t.Fatalf("got %+v", got)
	}
	again, err := js.Give(Task{Name: "api", Prompt: "undo that", Agent: api.Agent}, lead, nil, js.tick())
	if err != nil {
		t.Fatal(err)
	}
	if again.Base != "c0ffee" || again.Unbased() || !slices.Equal(again.Touches, []string{"api/**"}) {
		t.Fatalf("got %+v", again)
	}
}

func TestOnlyTheTasksOwnBranchCountsAsItsWork(t *testing.T) {
	js, api := scoped(t, nil)
	for full, on := range map[string]string{"HEAD": "a commit that is the tip of no branch", "refs/heads/main": "the branch main", "refs/remotes/origin/csv-api": "a commit that is the tip of no branch"} {
		// Nothing differs where it is, but its branch may have what it may not.
		if !js.Scoped(TreeResult{ID: js.ToScope()[0].ID, Branch: full}, js.tick()) {
			t.Fatal("what it is on did not count")
		}
		got := js.named("api")
		if got.State != TaskWorking || !got.Failure.Scope || got.Failure.Output.ForUser() != "the branch csv-api is not checked out there, but "+on {
			t.Fatalf("on %s: %+v", full, got)
		}
		if says := js.Setback(got); !strings.Contains(says, "its check failed, as its worktree is not on its branch. floe goes by what its branch has") ||
			!strings.Contains(says, "> the branch csv-api is not checked out there, but "+on+"\nCheck csv-api out again in your worktree") {
			t.Errorf("it is told:\n%s", says)
		}
		js.says(api.Agent.Pane, "again")
	}
	js.changed("api/a.go")
	if got := js.named("api"); got.Scoping || got.State != TaskChecking {
		t.Fatalf("on its branch: %+v", got)
	}

	// Nor does a task begin from a commit that is not the tip of its branch.
	js = newJobsAt(t)
	api = js.applies(scopedExport(), lead, true).Tasks[1]
	if js.Ground(api.ID, TreeResult{Head: "c0ffee", Branch: "HEAD"}, js.tick()) {
		t.Fatal("it can begin")
	}
	if got := js.named("api"); got.State != TaskStopped || got.Base != "" || !strings.Contains(got.Report.ForUser(), "its worktree has not its branch csv-api checked out, which is what floe goes by, but a commit that is the tip of no branch") {
		t.Fatalf("got %+v", got)
	}
	js = newJobsAt(t)
	api = js.applies(export(), lead, true).Tasks[1]
	if !js.Ground(api.ID, TreeResult{Head: "c0ffee", Branch: "refs/heads/main"}, js.tick()) || js.named("api").Base != "" {
		t.Fatal("one that is held to nothing cannot begin, or has a commit that it began from")
	}
}

func TestALinkToAFolderMayNeverBeNewAsNobodyLooksBehindIt(t *testing.T) {
	changed, links := []string{"api/a.go", "api/out", "e2e"}, []string{"api/out", "e2e"}
	for want, scope := range map[string]Scope{
		"e2e (a link to a folder, which floe does not look behind)":                                                                {Frozen: []string{"**/*_test.go"}, Touches: []string{"api/**"}},
		"api/out (a link to a folder, which floe does not look behind)\ne2e (a link to a folder, which floe does not look behind)": {Frozen: []string{"**/*_test.go"}},
	} {
		if got := scope.Breach(changed, links[len(links)-strings.Count(want, "\n")-1:], nil); got != want {
			t.Errorf("%+v: got %q", scope, got)
		}
	}
	js, _ := scoped(t, nil)
	r := js.ToScope()[0]
	js.Scoped(TreeResult{ID: r.ID, Branch: onAPI, Paths: []string{"api/out"}, Links: []string{"api/out"}}, js.tick())
	if got := js.named("api"); got.State != TaskWorking || got.Failure.Output.ForUser() != "api/out (a link to a folder, which floe does not look behind)" {
		t.Fatalf("got %+v", got)
	}
}

const onButton = "refs/heads/csv-button"

// merging returns jobs in which api, which is held to nothing, is done with its branch
// at the commit tip, or with floe unable to tell if that is "", and button, which comes
// after it and touches only web, says that it is done too.
func merging(t *testing.T, tip string, frozen ...string) *jobsAt {
	t.Helper()
	js := newJobsAt(t)
	spec := export()
	spec.Frozen = frozen
	spec.Tasks[0].Worktree, spec.Tasks[0].Touches = "csv-button", []string{"web/**"}
	job := js.applies(spec, lead, true)
	button, api := job.Tasks[0], job.Tasks[1]
	if !js.Ground(api.ID, TreeResult{Head: "a0", Branch: onAPI}, js.tick()) {
		t.Fatal("api cannot begin")
	}
	js.Begin(api.ID, js.tick())
	// floe looks at its worktree though nothing limits it, for where its branch is.
	if got := js.says(api.Agent.Pane, "the endpoint"); got.State != TaskChecking || !got.Scoping {
		t.Fatalf("api is not looked at: %+v", got)
	}
	answer := func(head string) {
		t.Helper()
		requests := js.ToScope()
		if len(requests) != 1 || len(requests[0].Merged) != 0 {
			t.Fatalf("floe asks %+v", requests)
		}
		r := TreeResult{ID: requests[0].ID, Head: head, Branch: onAPI, Paths: []string{"api/x.go", "e2e/x_test.go"}, Links: []string{"api/x.go"}}
		switch {
		case head == "":
			r = TreeResult{ID: requests[0].ID, Err: "git is gone"}
		// Then it is held to something itself, and has changed nothing.
		case len(frozen) > 0:
			r.Paths, r.Links = nil, nil
		}
		js.Scoped(r, js.tick())
	}
	answer("a1")
	if got := js.named("api"); got.State != TaskChecking || got.Scoping || got.Tip != "" {
		t.Fatalf("before its check: %+v", got)
	}
	js.checked(CheckFailure{})
	answer(tip)
	if got := js.named("api"); got.State != TaskDone || got.Tip != tip {
		t.Fatalf("api is %+v", got)
	}
	if !js.Ground(button.ID, TreeResult{Head: "b0", Branch: onButton}, js.tick()) {
		t.Fatal("button cannot begin")
	}
	js.Begin(button.ID, js.tick())
	js.says(button.Agent.Pane, "the button")
	return js
}

func TestWhatATaskMergesFromOneBeforeItIsNotChargedToIt(t *testing.T) {
	changed := []string{"api/x.go", "docs/api.md", "web/b.js"}
	for name, tc := range map[string]struct {
		tip    string
		frozen []string
		merged []TreeMerged
		want   string
	}{
		"as api's branch was when it was done": {"a2", nil, []TreeMerged{{Commits: []string{"a2"}, Paths: []string{"web/b.js"}}}, ""},
		"with a file of api's changed after the merge": {"a2", nil, []TreeMerged{{Commits: []string{"a2"}, Paths: []string{"api/x.go", "web/b.js"}}},
			"api/x.go (not in its touches)"},
		"with git unable to tell of that commit": {"a2", nil, nil,
			"api/x.go (not in its touches)\ndocs/api.md (not in its touches)"},
		"with what is frozen changed, which holds whoever did": {"a2", []string{"docs/**"}, []TreeMerged{{Commits: []string{"a2"}, Paths: []string{"web/b.js"}}},
			"docs/api.md (frozen)"},
		"when floe could not tell where api's branch was": {"", nil, nil,
			"api/x.go (not in its touches)\ndocs/api.md (not in its touches)"},
	} {
		js := merging(t, tc.tip, tc.frozen...)
		requests := js.ToScope()
		want := []string{"a2"}
		if tc.tip == "" {
			want = nil
		}
		if len(requests) != 1 || requests[0].Commit != "b0" || !slices.Equal(requests[0].Merged, want) {
			t.Fatalf("%s: floe asks %+v", name, requests)
		}
		js.Scoped(TreeResult{ID: requests[0].ID, Head: "b1", Branch: onButton, Paths: changed, Merged: tc.merged}, js.tick())
		got := js.named("button")
		if tc.want == "" && (got.State != TaskDone || got.Tip != "b1") || tc.want != "" && (got.State == TaskDone || got.Failure.Output.ForUser() != tc.want) {
			t.Errorf("%s: button is %s, %q, want %q", name, got.State, got.Failure.Output, tc.want)
		}
	}
}

func TestOnlyTheTasksBeforeOneCountAsMerged(t *testing.T) {
	js := newJobsAt(t)
	spec := export()
	spec.Tasks[0].Worktree, spec.Tasks[0].Touches = "csv-button", []string{"web/**"}
	spec.Tasks = append(spec.Tasks,
		TaskSpec{Name: "schema", Agent: []string{"agent"}, Prompt: "p", Worktree: "csv-schema"},
		TaskSpec{Name: "docs", Agent: []string{"agent"}, Prompt: "p", Worktree: "csv-docs"})
	spec.Tasks[1].After = []string{"schema"}
	job := js.applies(spec, lead, true)
	tips := map[string]string{"api": "a2", "schema": "s2", "docs": "d2"}
	for _, o := range js.ordered() {
		if tip, ok := tips[o.task.Name]; ok {
			o.task.State, o.task.Tip = TaskDone, tip
		}
	}
	// Those before it and before them, and not one that it does not come after.
	if got := js.named("button").merged(js); !slices.Equal(got, []string{"a2", "s2"}) {
		t.Fatalf("got %q of %+v", got, job.Tasks)
	}
	// A task that is given again is not done, and has no such commit any more.
	api := js.named("api")
	js.at(api.ID).to(TaskWorking, heard.Outside(""), js.tick())
	if got := js.named("button").merged(js); !slices.Equal(got, []string{"s2"}) {
		t.Fatalf("with api at work again: %q", got)
	}
}

func TestTheAgentIsToldWhichCommitsItMayMergeAndNotToPutThoseBack(t *testing.T) {
	js := merging(t, "a2aaaaaaaaaaaaaaaa")
	button := js.named("button")
	if says := js.Brief(button); !strings.Contains(says, "Change only: web/**. Not counted is what you have exactly as a task before yours left it, or as git itself merges those: api at a2aaaaaaaaaa. So merge those commits, by their names, and not the branches") {
		t.Errorf("it is told:\n%s", says)
	}
	// api's branch had more by then than floe had noted.
	js.Scoped(TreeResult{ID: js.ToScope()[0].ID, Head: "b1", Branch: onButton, Paths: []string{"api/later.go"}, Merged: []TreeMerged{{Commits: []string{"a2"}, Paths: []string{"api/later.go"}}}}, js.tick())
	says := js.Setback(js.named("button"))
	for _, want := range []string{"> api/later.go (not in its touches)", "api at a2aaaaaaaaaa. If a path above came with the branch of one of them", "do not put the path back, but merge that commit in place of the branch", "Put the rest back as they were in that commit"} {
		if !strings.Contains(says, want) {
			t.Errorf("no %q in:\n%s", want, says)
		}
	}
	// One that comes after nothing is told as before.
	js, _ = scoped(t, nil)
	js.changed("docs/x.md")
	if says := js.Setback(js.named("api")); strings.Contains(says, "Not counted") || !strings.Contains(says, "Put these back as they were in that commit") || strings.Contains(js.Brief(js.named("api")), "Not counted") {
		t.Errorf("it is told:\n%s", says)
	}
}

func TestATaskHeldToNothingThatLeftItsBranchIsDoneWithoutACommitToMerge(t *testing.T) {
	js := newJobsAt(t)
	spec := export()
	spec.Tasks[0].Worktree, spec.Tasks[0].Touches = "csv-button", []string{"web/**"}
	spec.Tasks[1].Check = ""
	api := js.applies(spec, lead, true).Tasks[1]
	js.Ground(api.ID, TreeResult{Head: "a0", Branch: onAPI}, js.tick())
	js.Begin(api.ID, js.tick())
	js.says(api.Agent.Pane, "the endpoint")
	js.Scoped(TreeResult{ID: js.ToScope()[0].ID, Head: "a1", Branch: "HEAD"}, js.tick())
	if got := js.named("api"); got.State != TaskDone || got.Tip != "" || got.Failure.Failed() {
		t.Fatalf("got %+v", got)
	}
}

func TestBreachSinceSparesWhatWasMergedButNotWhatIsFrozen(t *testing.T) {
	scope := Scope{Frozen: []string{"e2e/**"}, Touches: []string{"web/**"}}
	changed := []string{"api/x.go", "docs/own.md", "e2e/x_test.go", "link"}
	before := append([]string{"old/first.go"}, changed...)
	merged := func(p string) bool { return p == "api/x.go" || p == "e2e/x_test.go" || p == "link" }
	want := "docs/own.md (not in its touches)\ne2e/x_test.go (frozen: it has to be as in the commit c0ffee, which the work in this worktree began from)"
	if got := scope.BreachSince(changed, []string{"link"}, before, "c0ffee", merged); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if got := scope.BreachSince(changed, []string{"link"}, before, "c0ffee", nil); !strings.Contains(got, "api/x.go (not in its touches)") || !strings.Contains(got, "link (a link to a folder") {
		t.Errorf("with nothing merged: %q", got)
	}
}

func TestATaskIsChargedWithWhatItsOwnJobFroze(t *testing.T) {
	t.Parallel()
	for name, before := range map[string]string{"the same": "e2e/**", "a part of it": "e2e/export_test.go"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			js := newJobsAt(t)
			first := scopedExport()
			first.Frozen = []string{before}
			js.applies(first, Party{}, false)
			second := scopedExport()
			second.Name, second.Tasks = "again", second.Tasks[1:]
			js.applies(second, Party{}, false)
			api := js.named("api") // the newest of that name
			js.Ground(api.ID, TreeResult{Head: "c0ffee", Branch: onAPI}, js.tick())
			js.Begin(api.ID, js.tick())
			js.says(api.Agent.Pane, "done")
			js.changed("e2e/export_test.go")
			js.says(api.Agent.Pane, "put back")
			js.changed()
			job, _ := js.Job(api.Job)
			text := receiptText(job)
			if job.Name != "again" || strings.Contains(text, "never found changed") || !strings.Contains(text, `changed by "api": once, and put back since`) || strings.Contains(text, "what another job froze: changed") {
				t.Errorf("api changed what its job froze and put it back, and the receipt says:\n%s", text)
			}
		})
	}
}
