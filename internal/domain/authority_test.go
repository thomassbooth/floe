package domain

import (
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/heard"
)

// gated is export with all that only the user may change, each task in a worktree of
// its own.
func gated() JobSpec {
	spec := scopedExport()
	spec.Check = ""
	spec.Criteria = []CriterionSpec{{Name: "tests", Says: "Nothing else breaks", Check: "make test"}}
	spec.Decisions = []string{"The export is CSV, not Excel", "Dates are in UTC"}
	return spec
}

func TestAnAgentChangesTheTasksOfAJobButNotWhatItIsHeldTo(t *testing.T) {
	js := newJobsAt(t)
	// The user begins it, and an agent leads it.
	spec := gated()
	spec.Leader = []string{"claude"}
	j := js.applies(spec, Party{}, false)
	leader := j.Leader
	if j.Authors != (Authors{ByUser, ByUser, ByUser}) || !j.Guarded() {
		t.Fatalf("it is whose: %+v", j.Authors)
	}
	for what, change := range map[string]func(*JobSpec){
		"criteria":     func(s *JobSpec) { s.Criteria[0].Check = "true" },
		"check":        func(s *JobSpec) { s.Criteria, s.Check = nil, "true" },
		"frozen paths": func(s *JobSpec) { s.Frozen = []string{"docs"} },
		"decisions":    func(s *JobSpec) { s.Decisions = s.Decisions[:1] },
	} {
		weaker := gated()
		change(&weaker)
		js.wontApply("would change the "+what+` of the job "csv-export", which no agent can`, weaker, leader, false)
		if plan, err := js.Plan(weaker, Party{}, false); err != nil || !plan.Changes() {
			t.Errorf("the user cannot change the %s: %+v, %v", what, plan, err)
		}
	}
	all := gated()
	all.Criteria[0].Says, all.Frozen, all.Decisions = "Less", []string{"docs"}, []string{"Anything goes"}
	js.wontApply("would change the criteria and frozen paths and decisions of the job", all, leader, false)

	// It adds a task, with what the job is held to as it is or left out.
	more := gated()
	more.Tasks = append(more.Tasks, TaskSpec{Name: "docs", Agent: []string{"pi"}, Prompt: "write them", Worktree: "csv-docs"})
	if plan, err := js.Plan(more, leader, false); err != nil || !slices.Equal(plan.Added, []string{"docs"}) || plan.Sets != (Authors{}) {
		t.Fatalf("got %+v, %v", plan, err)
	}
	more.Criteria, more.Frozen, more.Decisions = nil, nil, nil
	j = js.applies(more, leader, false)
	if len(j.Tasks) != 3 || len(j.Criteria) != 1 || len(j.Frozen) != 1 || len(j.Decisions) != 2 || j.Authors != (Authors{ByUser, ByUser, ByUser}) {
		t.Fatalf("got %+v", j)
	}

	// Nor does another agent that takes the job over.
	js.Closed(leader.Pane, js.tick())
	weaker := gated()
	weaker.Decisions = nil
	weaker.Criteria[0].Check = "true"
	js.wontApply("would change the criteria of the job", weaker, css, true)
	if j := js.applies(more, css, true); j.Leader != css {
		t.Fatalf("got %+v", j)
	}
}

func TestAJobThatAnAgentBeginsHasWhatItWroteFromThenOn(t *testing.T) {
	js := newJobsAt(t)
	j := js.applies(gated(), lead, true)
	if j.Authors != (Authors{ByAgent, ByAgent, ByAgent}) || j.Guarded() {
		t.Fatalf("it is whose: %+v", j.Authors)
	}
	weaker := gated()
	weaker.Decisions = append(weaker.Decisions, "And tabs between the fields")
	js.wontApply("would change the decisions of the job", weaker, lead, false)

	// The user applies the file as it is, and so makes it their own.
	plan, err := js.Plan(gated(), Party{}, false)
	if err != nil || !plan.Changes() || !slices.Equal(plan.Adopted, []string{"criteria", "frozen paths", "decisions"}) || plan.Reworded || plan.Refrozen || plan.Decided {
		t.Fatalf("got %+v, %v", plan, err)
	}
	if j := js.applies(gated(), Party{}, false); j.Authors != (Authors{ByUser, ByUser, ByUser}) {
		t.Fatalf("it is whose: %+v", j.Authors)
	}
	if plan, err := js.Plan(gated(), Party{}, false); err != nil || plan.Changes() {
		t.Fatalf("the same again: %+v, %v", plan, err)
	}
	// What the user changes is the user's, and the rest stays whose it was.
	js = newJobsAt(t)
	js.applies(gated(), lead, true)
	stricter := gated()
	stricter.Frozen, stricter.Criteria, stricter.Decisions = []string{"e2e/**", "Makefile"}, nil, nil
	plan, err = js.Plan(stricter, Party{}, false)
	if err != nil || !plan.Refrozen || len(plan.Adopted) != 0 {
		t.Fatalf("got %+v, %v", plan, err)
	}
	if j := js.applies(stricter, Party{}, false); j.Authors != (Authors{ByAgent, ByUser, ByAgent}) || !j.Guarded() || len(j.Frozen) != 2 {
		t.Fatalf("got %+v", j)
	}
}

func TestAnAgentAddsNothingThatAJobIsHeldTo(t *testing.T) {
	js := newJobsAt(t)
	bare := JobSpec{Name: "csv-export", Goal: "People can download any report", Leader: []string{"claude"}}
	leader := js.applies(bare, Party{}, false).Leader
	planned := gated()
	js.wontApply("would change the criteria and frozen paths and decisions of the job", planned, leader, false)
	planned.Criteria, planned.Frozen, planned.Decisions = nil, nil, nil
	if j := js.applies(planned, leader, false); len(j.Tasks) != 2 || j.Authors != (Authors{}) || j.Guarded() {
		t.Fatalf("got %+v", j)
	}
}

func TestOnlyTheUserDropsAJobThatTheUserSetSomethingOf(t *testing.T) {
	js := newJobsAt(t)
	js.applies(gated(), lead, true)
	// The user freezes more: the rest is still the agent's.
	stricter := gated()
	stricter.Frozen = []string{"e2e/**", "Makefile"}
	stricter.Criteria, stricter.Decisions = nil, nil
	js.applies(stricter, Party{}, false)
	if _, err := js.DropJob("csv-export", lead); err == nil || !strings.Contains(err.Error(), "only the user can drop it") {
		t.Fatalf("its leader dropped it: %v", err)
	}
	if _, err := js.Drop("button", lead); err != nil {
		t.Fatalf("its leader cannot drop a task of it: %v", err)
	}
	if _, err := js.DropJob("csv-export", Party{}); err != nil {
		t.Fatal(err)
	}
	// One that is all an agent's is that agent's to drop.
	js.applies(gated(), lead, true)
	if _, err := js.DropJob("csv-export", lead); err != nil {
		t.Fatal(err)
	}
}

func TestATaskGivenByHandInAJobWithFrozenPathsIsHeldToThemOrRefused(t *testing.T) {
	js, api := scoped(t, nil)
	js.changed()
	js.passes()
	js.changed()
	if got := js.named("api"); got.State != TaskDone {
		t.Fatalf("got %+v", got)
	}
	// An agent without a worktree of its own in the job would be held to nothing.
	js.refused(`the task "fix" cannot go to the agent in css: its job has frozen paths, and floe can tell what a task changed only in a git worktree of its own, and knows of none that this agent works in. Add the task to the job's file with worktree: BRANCH`,
		Task{Name: "fix", Prompt: "mend it", Agent: css, Dir: "/elsewhere"}, lead, "")
	if len(js.named("api").Report.ForUser()) == 0 || len(js.List()) != 1 || len(js.List()[0].Tasks) != 2 {
		t.Fatalf("it left something behind: %+v", js.List())
	}
	// The agent of a task goes on in that task's worktree, and is held to all that it was.
	fix, err := js.Give(Task{Name: "fix", Prompt: "mend it", Agent: api.Agent, Dir: "/elsewhere"}, lead, nil, js.tick())
	if err != nil {
		t.Fatal(err)
	}
	if fix.Worktree != "csv-api" || fix.Dir != "/src" || fix.Base != "c0ffee" || !slices.Equal(fix.Touches, []string{"api/**"}) || fix.Unbased() {
		t.Fatalf("got %+v", fix)
	}
	js.Begin(fix.ID, js.tick())
	if got := js.says(api.Agent.Pane, "mended"); !got.Scoping {
		t.Fatalf("floe does not look at what it changed: %+v", got)
	}
	// The user's own task is the user's to give as they like.
	if _, err := js.Give(Task{Name: "mine", Prompt: "x", Agent: css}, Party{}, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
}

func TestATaskGivenAgainKeepsItsTouchesWhoeverGetsIt(t *testing.T) {
	js, api := scoped(t, func(spec *JobSpec) { spec.Tasks[1].Retry = Retry{Set: true} })
	js.changed("docs/a")
	if got := js.named("api"); got.State != TaskStopped {
		t.Fatalf("got %+v", got)
	}
	// An agent without a worktree could change anything.
	js.refused(`the task "api" cannot go to the agent in css: its job has frozen paths`, Task{Name: "api", Prompt: "again", Agent: css}, lead, "")
	// The agent of button has one, where button may change all that is not frozen.
	button := js.named("button")
	js.Ground(button.ID, TreeResult{Head: "decaf", Branch: "refs/heads/csv-button"}, js.tick())
	again, err := js.Give(Task{Name: "api", Prompt: "again", Agent: button.Agent}, lead, nil, js.tick())
	// It begins anew there, so that what button did is not held to its touches.
	if err != nil || !slices.Equal(again.Touches, []string{"api/**"}) || again.Worktree != "csv-button" || !again.Unbased() || again.First != "decaf" {
		t.Fatalf("got %+v, %v", again, err)
	}

	js, api = scoped(t, func(spec *JobSpec) { spec.Frozen, spec.Tasks[1].Retry = nil, Retry{Set: true} })
	js.changed("docs/a")
	js.refused(`the task "api" cannot go to the agent in css: it may change only what its touches name`, Task{Name: "api", Prompt: "again", Agent: css}, lead, "")
	again, err = js.Give(Task{Name: "api", Prompt: "again", Agent: api.Agent}, lead, nil, js.tick())
	if err != nil || !slices.Equal(again.Touches, []string{"api/**"}) || again.Base != "c0ffee" {
		t.Fatalf("got %+v, %v", again, err)
	}
}

// A leader may take a task out of the file and add it under another name: tasks are its
// to plan. What was changed in the worktree before is then the new task's as well.
func TestATaskUnderAnotherNameIsChargedWithWhatWasChangedInItsWorktree(t *testing.T) {
	begun := func(t *testing.T, base string) (*jobsAt, Party, Task) {
		js := newJobsAt(t)
		spec := gated()
		spec.Leader = []string{"claude"}
		if base == "" {
			// Held to nothing yet, it begins in a worktree with changes that are not committed.
			spec.Frozen, spec.Tasks[1].Touches = nil, nil
		}
		leader := js.applies(spec, Party{}, false).Leader
		api := js.named("api")
		js.Ground(api.ID, TreeResult{Head: base, Branch: onAPI, Paths: map[bool][]string{true: {"notes"}}[base == ""]}, js.tick())
		js.Begin(api.ID, js.tick())
		return js, leader, api
	}
	js, leader, api := begun(t, "c0ffee")
	renamed := gated()
	renamed.Tasks[1].Touches, renamed.Tasks[1].Check = nil, ""
	js.wontApply(`the task "api" is working, so its check and touches cannot change`, renamed, leader, false)
	renamed.Tasks[1].Name, renamed.Tasks[0].After = "api2", []string{"api2"}
	renamed.Tasks[1].Worktree = ""
	js.wontApply(`the task "api2" has no worktree`, renamed, leader, false)

	// In the worktree of the task that it takes the place of, what is frozen is told
	// against the commit that the work there began from.
	renamed.Tasks[1].Worktree = "csv-api"
	j := js.applies(renamed, leader, false)
	if len(j.Criteria) != 1 || j.Criteria[0].Check != "make test" || !slices.Equal(j.Frozen, []string{"e2e/**"}) {
		t.Fatalf("got %+v", j)
	}
	if got := js.named("api"); got.State != TaskWorking || !slices.Equal(got.Touches, []string{"api/**"}) {
		t.Fatalf("the old one: %+v", got)
	}
	again := js.named("api2")
	if again.First != "c0ffee" || !again.Unbased() {
		t.Fatalf("it begins from %q and %q", again.First, again.Base)
	}
	js.Stop(api.ID, "it gave up", js.tick())
	js.Ground(again.ID, TreeResult{Head: "beef", Branch: onAPI}, js.tick())
	js.Begin(again.ID, js.tick())
	js.says(again.Agent.Pane, "nothing to do")
	r := js.ToScope()[0]
	if r.Commit != "beef" || r.First != "c0ffee" {
		t.Fatalf("floe asks %+v", r)
	}
	// It changed nothing, but the test that api weakened is still as api left it.
	js.Scoped(TreeResult{ID: r.ID, Branch: onAPI, FirstPaths: []string{"api/handler.go", "e2e/export_test.go"}}, js.tick())
	if got := js.named("api2"); got.State != TaskWorking || got.Failure.Output.ForUser() != "e2e/export_test.go (frozen: it has to be as in the commit c0ffee, which the work in this worktree began from)" {
		t.Fatalf("got %+v", got)
	}
	if text := js.Setback(js.named("api2")); !strings.Contains(text, "Put what is frozen back as it was in the commit c0ffee, whoever changed it, and the rest as it was in the commit that your task began from, and remove those that are new") {
		t.Fatalf("it is told:\n%s", text)
	}
	// Once it has put that back, it is done: nobody tells it to undo that again.
	js.says(again.Agent.Pane, "put it back")
	js.Scoped(TreeResult{ID: js.ToScope()[0].ID, Branch: onAPI, Paths: []string{"e2e/export_test.go"}, FirstPaths: []string{"api/handler.go"}}, js.tick())
	if got := js.named("api2"); got.State != TaskDone {
		t.Fatalf("got %+v", got)
	}

	// So it is once the old one was dropped.
	js, leader, _ = begun(t, "c0ffee")
	if _, err := js.Drop("api", leader); err == nil {
		t.Fatal("button waits for it")
	}
	if _, err := js.Drop("button", leader); err != nil {
		t.Fatal(err)
	}
	if _, err := js.Drop("api", leader); err != nil {
		t.Fatal(err)
	}
	if got := js.applies(renamed, leader, false); js.named("api2").First != "c0ffee" || len(got.Bases) != 1 {
		t.Fatalf("it begins from %q: %+v", js.named("api2").First, got.Bases)
	}

	// Where floe does not know what the old one began from, the new one needs a branch of its own.
	js, leader, _ = begun(t, "")
	later := gated()
	later.Leader, later.Tasks[1].Touches = []string{"claude"}, nil
	js.applies(later, Party{}, false)
	js.wontApply(`the task "api2" is to work in the worktree csv-api, where the task "api" works or did, and floe does not know which commit that began from`, renamed, leader, false)
	renamed.Tasks[1].Worktree = "csv-api2"
	if js.applies(renamed, leader, false); !js.named("api2").Unbased() {
		t.Fatalf("got %+v", js.named("api2"))
	}
}

func TestATaskThatHasNotBegunIsDroppedBeforeAnotherTakesItsWorktree(t *testing.T) {
	js := newJobsAt(t)
	spec := scopedExport()
	spec.Tasks[0].After = nil
	js.applies(spec, lead, true)
	renamed := scopedExport()
	renamed.Tasks[0].After, renamed.Tasks[1].Name = nil, "api-v2"
	js.wontApply(`the task "api-v2" is to work in the worktree csv-api, which the task "api" has, and that has not begun: if this one takes its place, drop that first with floe task drop api`, renamed, lead, false)
	if _, err := js.Drop("api", lead); err != nil {
		t.Fatal(err)
	}
	if js.applies(renamed, lead, false); !js.named("api-v2").Unbased() || js.named("api-v2").First != "" {
		t.Fatalf("got %+v", js.named("api-v2"))
	}
}

// What a task touches is told only against where it began itself: it is neither charged
// with the work of the task before it, nor told to undo that.
func TestASecondTaskInAWorktreeIsNotHeldToItsTouchesForTheFirstOnesWork(t *testing.T) {
	js, _ := scoped(t, nil)
	js.changed("api/handler.go")
	js.passes()
	js.changed("api/handler.go")
	if got := js.named("api"); got.State != TaskDone {
		t.Fatalf("got %+v", got)
	}
	more := scopedExport()
	more.Tasks = append(more.Tasks[:0:0], TaskSpec{Name: "docs", Agent: []string{"pi"}, Prompt: "write them", Worktree: "csv-api", Touches: []string{"docs/**"}})
	js.applies(more, lead, false)
	docs := js.named("docs")
	if docs.First != "c0ffee" || !docs.Unbased() {
		t.Fatalf("got %+v", docs)
	}
	js.Ground(docs.ID, TreeResult{Head: "beef", Branch: onAPI}, js.tick())
	js.Begin(docs.ID, js.tick())
	said := func(paths, before []string) Task {
		t.Helper()
		js.says(docs.Agent.Pane, "written")
		r := js.ToScope()[0]
		if r.Commit != "beef" || r.First != "c0ffee" {
			t.Fatalf("floe asks %+v", r)
		}
		js.Scoped(TreeResult{ID: r.ID, Branch: onAPI, Paths: paths, FirstPaths: before}, js.tick())
		return js.named("docs")
	}
	// Outside its touches it is still held to what it changes itself.
	if got := said([]string{"Makefile", "docs/a.md"}, []string{"Makefile", "api/handler.go", "docs/a.md"}); got.Failure.Output.ForUser() != "Makefile (not in its touches)" {
		t.Fatalf("got %+v", got)
	}
	if got := said([]string{"docs/a.md"}, []string{"api/handler.go", "docs/a.md"}); got.State != TaskDone {
		t.Fatalf("it is charged with what api did: %+v", got)
	}
}

func TestWhatIsFrozenFollowsTheWorktreeAndNotTheJob(t *testing.T) {
	js, api := scoped(t, nil)
	js.changed()
	js.passes()
	js.changed()
	button := js.next(js.named("button").Agent.Pane, "button")
	js.Ground(button.ID, TreeResult{Head: "decaf", Branch: "refs/heads/csv-button"}, js.tick())
	js.Begin(button.ID, js.tick())
	held := func(name string, giver Party) {
		t.Helper()
		got, err := js.Give(Task{Name: name, Prompt: "more", Agent: api.Agent, Dir: "/elsewhere"}, giver, nil, js.tick())
		job, _ := js.Job(got.Job)
		if err != nil || job.Name != "" || got.Worktree != "csv-api" || got.Base != "c0ffee" || !slices.Equal(js.Scope(got).Frozen, []string{"e2e/**"}) || !slices.Equal(got.Touches, []string{"api/**"}) {
			t.Fatalf("%s: %+v in the job %q, %v", name, got, job.Name, err)
		}
		// The agent and whoever gave it are told whose that is, as it is not its own job's.
		if text := js.Scope(got).FrozenText(); text != `e2e/** (by the job "csv-export", which has a task in this worktree or had)` || !strings.Contains(js.Brief(got), text) {
			t.Fatalf("%s: frozen is %q", name, text)
		}
		js.Begin(got.ID, js.tick())
		if said := js.says(api.Agent.Pane, "more is done"); !said.Scoping {
			t.Fatalf("%s: floe does not look at what it changed: %+v", name, said)
		}
		// Its worktree has to be one of the repository of the job that froze it.
		if r := js.ToScope()[0]; r.Repo != "/src" || r.Commit != "c0ffee" {
			t.Fatalf("%s: floe asks %+v", name, r)
		}
		js.changed()
	}
	// From an agent that leads nothing, and from the user, while the job is open.
	held("aside", css)
	held("mine", Party{})
	// And from its leader, once the job is settled and the task begins a new one.
	js.says(button.Agent.Pane, "ok")
	if !js.Scoped(TreeResult{ID: js.ToScope()[0].ID, Branch: "refs/heads/csv-button"}, js.tick()) {
		t.Fatal("what button changed did not count")
	}
	js.passes()
	js.Tell(js.List()[0])
	for _, t := range js.Tasks() {
		js.Hear(t.ID, t.Since)
	}
	if j := js.List()[0]; j.Open() {
		t.Fatalf("the job is open: %+v", j)
	}
	held("later", lead)
}

func TestWhatIsFrozenStillHoldsWhereADroppedTaskWorked(t *testing.T) {
	js, api := scoped(t, func(spec *JobSpec) { spec.Tasks[0].After, spec.Tasks[1].Retry = nil, Retry{Set: true} })
	js.changed("e2e/export_test.go")
	if got := js.named("api"); got.State != TaskStopped {
		t.Fatalf("got %+v", got)
	}
	api.Dir = "/src/worktrees/csv-api"
	js.at(api.ID).Dir = api.Dir
	if _, err := js.Drop("api", lead); err != nil {
		t.Fatal(err)
	}
	// floe keeps the folder of the worktree, and finds an agent that works there by that.
	for name, giver := range map[string]Party{"aside": css, "mine": {}, "again": lead} {
		got, err := js.Give(Task{Name: name, Prompt: "more", Agent: Party{Pane: 20, Name: heard.Outside("other")}, Dir: api.Dir}, giver, nil, js.tick())
		if err != nil || got.Worktree != "csv-api" || got.First != "c0ffee" || !got.Unbased() || !slices.Equal(js.Scope(got).Frozen, []string{"e2e/**"}) {
			t.Fatalf("%s: %+v, %v", name, got, err)
		}
	}
	// It keeps no agent of a task that was dropped, so an agent elsewhere is not found.
	js.refused(`knows of none that this agent works in`, Task{Name: "fix", Prompt: "more", Agent: api.Agent, Dir: "/elsewhere"}, lead, "")
}

func TestAJobOfNoKnownAuthorIsGuardedAsTheUsersIs(t *testing.T) {
	js := newJobsAt(t)
	js.applies(gated(), lead, true)
	// As a job is that was saved before floe kept who set what.
	js.jobs[0].Authors = Authors{}
	if _, err := js.DropJob("csv-export", lead); err == nil || !strings.Contains(err.Error(), "only the user can drop it") {
		t.Fatalf("its leader dropped it: %v", err)
	}
	plan, err := js.Plan(gated(), Party{}, false)
	if err != nil || !slices.Equal(plan.Adopted, []string{"criteria", "frozen paths", "decisions"}) {
		t.Fatalf("got %+v, %v", plan, err)
	}
	// One without any of the three is whose leads it.
	js = newJobsAt(t)
	js.applies(export(), lead, true)
	js.jobs[0].Authors, js.jobs[0].Criteria = Authors{}, nil
	if _, err := js.DropJob("csv-export", lead); err != nil {
		t.Fatal(err)
	}
}

func TestEachAgentIsToldWhatIsSettled(t *testing.T) {
	js := newJobsAt(t)
	spec := gated()
	spec.Leader = []string{"claude"}
	spec.Decisions[1] = "Dates are in UTC,\nalso in file names"
	j := js.applies(spec, Party{}, false)
	const settled = "\nThese are settled already. Go by them, and do not reopen them:\n- The export is CSV, not Excel\n- Dates are in UTC,\n  also in file names\n"
	if charge := j.Charge(Party{}); !strings.Contains(charge, settled+"The agent of each task is told them too.\n") {
		t.Errorf("the leader is told\n%s", charge)
	}
	api := js.named("api")
	js.Ground(api.ID, TreeResult{Head: "c0ffee", Branch: onAPI}, js.tick())
	if brief := js.Brief(js.next(api.Agent.Pane, "api")); !strings.Contains(brief, "whose goal is:\nPeople can download any report\n"+settled) {
		t.Errorf("the agent is told\n%s", brief)
	}
	plain := newJobsAt(t)
	if brief := plain.Brief(plain.give("api", server, "")); strings.Contains(brief, "settled") {
		t.Errorf("an agent is told of decisions that there are none of\n%s", brief)
	}
}

func TestDecisionsHaveBounds(t *testing.T) {
	texts := func(spec JobSpec) string {
		var out []string
		for _, m := range spec.Validate() {
			out = append(out, m.Field+": "+m.Text)
		}
		return strings.Join(out, "\n")
	}
	if got := texts(gated()); got != "" {
		t.Errorf("decisions are refused: %s", got)
	}
	spec := gated()
	spec.Decisions = []string{"One", " ", "A bell\a", strings.Repeat("x", maxAnswer+1)}
	want := "decisions[1]: decision 2 of the job is missing or empty: write it down\n" +
		"decisions[2]: decision 3 of the job has control characters, which do not show: take them out\n" +
		"decisions[3]: decision 4 of the job is too long: use 65536 characters at most, and put the rest in a file it can point to"
	if got := texts(spec); got != want {
		t.Errorf("got\n%s", got)
	}
	spec.Decisions = slices.Repeat([]string{"One"}, maxDecisions+1)
	if got := texts(spec); got != "decisions: the job has 41 decisions: use 40 at most, and put the rest in a file that one of them points to" {
		t.Errorf("got\n%s", got)
	}
}

func TestAuthorsHaveNames(t *testing.T) {
	for _, a := range []Author{NoAuthor, ByUser, ByAgent} {
		if got, ok := ParseAuthor(a.String()); !ok || got != a {
			t.Errorf("%d is read as %d", a, got)
		}
	}
	if _, ok := ParseAuthor("nobody"); ok {
		t.Error("it takes a name that is none")
	}
}
