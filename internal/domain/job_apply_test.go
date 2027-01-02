package domain

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

func export() JobSpec {
	return JobSpec{Name: "csv-export", Goal: "People can download any report", Check: "make test", Tasks: []TaskSpec{
		// The first waits for one that is written after it.
		{Name: "button", Agent: []string{"claude"}, Prompt: "add it", After: []string{"api"}},
		{Name: "api", Agent: []string{"codex", "--full"}, Prompt: "build it", Check: "go test", Retry: Retry{Set: true}, Worktree: "csv-api"},
	}}
}

// apply gives each agent that is opened the next pane from 10 on.
func (js *jobsAt) apply(spec JobSpec, from Party, lead bool) (Job, error) {
	js.t.Helper()
	plan, err := js.Plan(spec, from, lead)
	if err != nil {
		return Job{}, err
	}
	pane := PaneID(10)
	for _, t := range js.Tasks() {
		pane = max(pane, t.Agent.Pane+1)
	}
	for _, j := range js.jobs {
		pane = max(pane, j.Leader.Pane+1)
	}
	seat := func(name string) Seat {
		pane++
		return Seat{Agent: Party{Pane: pane - 1, Name: heard.Outside(name), Session: "work", Window: WindowID(pane - 1)}, Dir: "/src"}
	}
	seats := Seats{Dir: "/src", Tasks: map[string]Seat{}, Reviewers: map[string][]string{}}
	for _, ts := range spec.Tasks {
		if len(ts.Review) > 0 {
			seats.Reviewers[ts.Name] = append([]string{"/bin/" + ts.Review[0]}, ts.Review[1:]...)
		}
	}
	if plan.Leader {
		seats.Leader = seat(spec.Name)
	}
	for _, name := range plan.Opens() {
		seats.Tasks[name] = seat(name)
	}
	return js.Apply(spec, from, lead, seats, js.trials, js.tick())
}

func (js *jobsAt) applies(spec JobSpec, from Party, lead bool) Job {
	js.t.Helper()
	j, err := js.apply(spec, from, lead)
	if err != nil {
		js.t.Fatal(err)
	}
	return j
}

func (js *jobsAt) wontApply(want string, spec JobSpec, from Party, lead bool) {
	js.t.Helper()
	before := js.List()
	if _, err := js.apply(spec, from, lead); err == nil || !strings.Contains(err.Error(), want) {
		js.t.Errorf("got %v, want %q", err, want)
	}
	if after := js.List(); !reflect.DeepEqual(before, after) {
		js.t.Errorf("it changed something:\n%+v\n%+v", before, after)
	}
}

func TestAJobFromASpec(t *testing.T) {
	js := newJobsAt(t)
	j := js.applies(export(), Party{}, false)
	button, api := j.Tasks[0], j.Tasks[1]
	if j.Name != "csv-export" || len(j.Criteria) != 1 || j.Criteria[0].Check != "make test" || j.Dir != "/src" || !j.Leader.IsUser() || !slices.Equal(button.After, []TaskID{api.ID}) {
		t.Errorf("got %+v", j)
	}
	if api.Check != "go test" || api.Retry.Max() != 0 || button.Retry.Max() != DefaultRetries || api.Worktree != "csv-api" || !slices.Equal(api.Command, []string{"codex", "--full"}) {
		t.Errorf("got %+v", api)
	}
	js.next(button.Agent.Pane, "")
	brief := js.Brief(js.next(api.Agent.Pane, "api"))
	if !strings.HasPrefix(brief, `[floe] Your task "api", from the job "csv-export":`) || strings.Contains(brief, "the user") {
		t.Errorf("the brief:\n%s", brief)
	}
}

func TestWhoLeadsAJobFromASpec(t *testing.T) {
	named := export()
	named.Leader = []string{"claude"}
	for name, tc := range map[string]struct {
		spec JobSpec
		from Party
		lead bool
		want string
	}{
		"nobody, for the user":            {export(), Party{}, false, ""},
		"nobody, for an agent":            {export(), lead, false, ""},
		"whoever says so":                 {export(), lead, true, "export"},
		"the one in the file":             {named, Party{}, false, "csv-export"},
		"the one in the file for another": {named, lead, false, "csv-export"},
		"whoever says so before the file": {named, lead, true, "export"},
	} {
		if j := newJobsAt(t).applies(tc.spec, tc.from, tc.lead); j.Leader.Name.ForUser() != tc.want {
			t.Errorf("%s: %+v leads", name, j.Leader)
		}
	}
	newJobsAt(t).wontApply("only an agent can lead", export(), Party{}, true)
}

func TestApplyingASpecAgain(t *testing.T) {
	js := newJobsAt(t)
	js.applies(export(), lead, true)
	before := js.List()
	if plan, err := js.Plan(export(), lead, false); err != nil || plan.Changes() {
		t.Errorf("the same again: %+v, %v", plan, err)
	}
	js.applies(export(), lead, false)
	if after := js.List(); !reflect.DeepEqual(before, after) {
		t.Errorf("the same again changed\n%+v to\n%+v", before, after)
	}

	js.Begin(js.next(11, "api").ID, js.tick())
	started := export()
	started.Tasks[1].Prompt, started.Tasks[0].Prompt = "build another", "and another"
	js.wontApply(`the task "api" is working, so its prompt cannot change`, started, lead, false)
	js.wontApply("only its leader or the user", export(), css, false)
	js.wontApply("only its leader or the user", export(), css, true)

	// It leaves api out, changes button and adds docs. The check stays.
	next := export()
	next.Check = ""
	next.Tasks = []TaskSpec{
		{Name: "button", Agent: []string{"claude"}, Prompt: "add it at the top", After: []string{"docs"}},
		{Name: "docs", Agent: []string{"pi"}, Prompt: "write them"},
	}
	plan, err := js.Plan(next, lead, false)
	if want := (JobPlan{Job: 1, Dir: "/src", Added: []string{"docs"}, Changed: []string{"button"}, Left: []string{"api"}}); err != nil || !plan.Equal(want) {
		t.Errorf("got %+v, %v, want %+v", plan, err, want)
	}
	j := js.applies(next, lead, false)
	if len(j.Tasks) != 3 || len(j.Criteria) != 1 || j.Criteria[0].Check != "make test" || j.Tasks[0].Prompt != "add it at the top" || j.Tasks[0].Agent.Pane != 10 || !slices.Equal(j.Tasks[0].After, []TaskID{j.Tasks[2].ID}) {
		t.Errorf("got %+v", j)
	}

	// Another agent takes a window of its own.
	next.Tasks[0].Agent = []string{"codex"}
	if plan, _ := js.Plan(next, lead, false); !slices.Equal(plan.Moved, []string{"button"}) || !slices.Equal(plan.Opens(), []string{"button"}) {
		t.Errorf("got %+v", plan)
	}
	if j := js.applies(next, lead, false); j.Tasks[0].Agent.Pane == 10 || j.Tasks[0].Command[0] != "codex" {
		t.Errorf("got %+v", j.Tasks[0])
	}
}

func TestAnAgentWithATaskAppliesNothing(t *testing.T) {
	js := newJobsAt(t)
	js.Begin(js.give("api", server, "").ID, js.tick())
	js.wontApply("while it works on a task", export(), server, true)
}

func TestALeaderPlansItsJob(t *testing.T) {
	js := newJobsAt(t)
	unplanned := JobSpec{Name: "csv-export", Goal: "People can download any report", Leader: []string{"claude"}}
	leader := js.applies(unplanned, Party{}, false).Leader
	planned := export()
	js.wontApply(`would change the check of the job "csv-export"`, planned, leader, false)
	planned.Check = ""
	j := js.applies(planned, leader, false)
	if len(js.List()) != 1 || j.Leader != leader || len(j.Tasks) != 2 {
		t.Errorf("got %+v", js.List())
	}
	// The user applies the first file again.
	if plan, err := js.Plan(unplanned, Party{}, false); err != nil || plan.Changes() || len(plan.Left) != 2 {
		t.Errorf("got %+v, %v", plan, err)
	}
}

// finished is a job from export that is done, and whose leader has been told.
func finished(t *testing.T) (*jobsAt, Job) {
	t.Helper()
	js := newJobsAt(t)
	j := js.applies(export(), lead, true)
	for _, task := range []Task{j.Tasks[1], j.Tasks[0]} {
		js.Begin(task.ID, js.tick())
		js.end(task.Agent.Pane, TaskDone, task.Name+" is there")
	}
	for _, n := range js.News(lead.Pane) {
		js.Hear(n.ID, n.Since)
	}
	j, _ = js.Job(j.ID)
	js.Tell(j)
	j, _ = js.Job(j.ID)
	return js, j
}

func TestAJobThatIsDoneIsAddedTo(t *testing.T) {
	js, _ := finished(t)
	before := js.List()
	js.applies(export(), lead, true)
	js.applies(export(), Party{}, false)
	// Only its check runs again.
	after := js.List()
	if !after[0].Checking() || !reflect.DeepEqual(before[0].Tasks, after[0].Tasks) {
		t.Errorf("the same again changed\n%+v to\n%+v", before, after)
	}
	js.passes()
	changed := export()
	changed.Tasks[1].Prompt = "build another"
	js.wontApply(`the task "api" is done, so its prompt cannot change`, changed, lead, false)
	js.wontApply("under another name", changed, lead, false)
	js.wontApply("only its leader or the user", export(), css, true)

	more := export()
	more.Tasks = append(more.Tasks, TaskSpec{Name: "docs", Agent: []string{"pi"}, Prompt: "write them", After: []string{"api"}})
	j := js.applies(more, lead, false)
	if len(js.List()) != 1 || j.Done() != 2 || len(j.Tasks) != 3 {
		t.Fatalf("got %+v", js.List())
	}
	for _, task := range j.Tasks[:2] {
		js.next(task.Agent.Pane, "")
	}
	docs := js.next(j.Tasks[2].Agent.Pane, "docs")
	if brief := js.Brief(docs); !strings.Contains(brief, "> api is there") {
		t.Errorf("without the report of what it comes after:\n%s", brief)
	}
	js.Begin(docs.ID, js.tick())
	if len(js.Finished(lead.Pane)) != 0 {
		t.Error("it is not done yet")
	}
	js.end(docs.Agent.Pane, TaskDone, "ok")
	if got := js.Finished(lead.Pane); len(got) != 1 {
		t.Errorf("its leader should hear again: %+v", got)
	}
}

func TestADroppedJobRunsAgainFromTheStart(t *testing.T) {
	js, _ := finished(t)
	if _, err := js.DropJob("csv-export", Party{}); err != nil {
		t.Fatal(err)
	}
	if j := js.applies(export(), css, true); j.Done() != 0 || j.Leader != css {
		t.Errorf("got %+v", j)
	}
}

func TestAJobWhoseLeaderIsGone(t *testing.T) {
	js := newJobsAt(t)
	j := js.applies(export(), lead, true)
	js.Closed(lead.Pane, js.tick())
	js.Begin(j.Tasks[1].ID, js.tick())
	js.Stop(j.Tasks[1].ID, "it was interrupted", js.tick())
	if j, _ = js.Job(j.ID); j.Settled() {
		t.Error("the user has yet to decide on what stopped")
	}
	js.wontApply("only its leader or the user", export(), css, false)
	js.applies(export(), Party{}, false)
	if j = js.applies(export(), css, true); j.Leader != css {
		t.Errorf("%+v leads", j.Leader)
	}
	if news := js.News(css.Pane); len(news) != 1 || news[0].Name != "api" {
		t.Errorf("it should hear what nobody did: %+v", news)
	}
}

func TestADoneJobIsForgottenAsAWhole(t *testing.T) {
	js, j := finished(t)
	for i := range maxTasks {
		js.Begin(js.give(fmt.Sprint("t", i), server, "").ID, js.tick())
		js.end(server.Pane, TaskDone, "ok")
	}
	if _, there := js.Job(j.ID); there || len(js.Tasks()) > maxTasks {
		t.Errorf("%d tasks are kept", len(js.Tasks()))
	}
}

func TestALeaderIsToldOnceThatItsJobIsDone(t *testing.T) {
	js := newJobsAt(t)
	j := js.applies(export(), lead, true)
	api, button := j.Tasks[1], j.Tasks[0]
	js.Begin(api.ID, js.tick())
	js.end(api.Agent.Pane, TaskDone, "GET /export")
	told := js.Tidings(js.News(lead.Pane), nil, js.Finished(lead.Pane), time.Time{})
	if strings.Contains(told, "you gave") || strings.Contains(told, "goal") ||
		!strings.Contains(told, `The task "api" in work:11, of the job "csv-export", is done.`) || !strings.Contains(told, "1 of the 2 tasks") {
		t.Errorf("after the first:\n%s", told)
	}
	js.Hear(api.ID, js.List()[0].Tasks[1].Since)
	js.Begin(button.ID, js.tick())
	js.end(button.Agent.Pane, TaskDone, "ok")
	// It heard of the task by waiting for it, and has yet to hear of the job.
	js.Hear(button.ID, js.List()[0].Tasks[0].Since)
	if !js.Open() {
		t.Error("there is something to tell yet")
	}
	told = js.Tidings(js.News(lead.Pane), nil, js.Finished(lead.Pane), time.Time{})
	if !strings.HasPrefix(told, `[floe] All tasks of the job "csv-export" are done, 2 of 2, and its check passed. Its goal is:`+"\nPeople can download any report\n") {
		t.Errorf("after the last:\n%s", told)
	}
	if !strings.Contains(told, "report to the user. "+showsProof+" Only what the goal lacks") {
		t.Errorf("it is not told to show the proof:\n%s", told)
	}
	js.Tell(js.List()[0])
	if len(js.Finished(lead.Pane)) != 0 || js.Open() {
		t.Error("it would be told again")
	}
}

// showsProof is what the leader of csv-export is told of its proof.
const showsProof = "In that report, and in the pull request if you open one, show what floe job proof csv-export --markdown prints, as floe prints it, with your own judgment beside it and not in it."

func TestALeaderIsToldTheProofOfAJobByANameThatAShellTakes(t *testing.T) {
	j := Job{Name: "csv export", Goal: "x"}
	for _, told := range []string{j.Charge(Party{}), j.Outcome()} {
		if !strings.Contains(told, "floe job proof 'csv export' --markdown") {
			t.Errorf("got:\n%s", told)
		}
	}
}

func TestWhatALeaderIsOpenedWith(t *testing.T) {
	js := newJobsAt(t)
	spec := export()
	spec.Leader = []string{"claude"}
	charge := js.applies(spec, Party{}, false).Charge(Party{})
	for _, want := range []string{`You lead the job "csv-export". Its goal is:`, "- button, after api\n- api\n", "floe job show csv-export", "report to the user, here. " + showsProof} {
		if !strings.Contains(charge, want) {
			t.Errorf("no %q in:\n%s", want, charge)
		}
	}
	unplanned := Job{Name: "csv-export", Goal: "x"}.Charge(lead)
	for _, want := range []string{"floe job apply FILE", "file is .floe/jobs/csv-export.yaml at the root", "the agent in work:1 began and not the user", showsProof} {
		if !strings.Contains(unplanned, want) {
			t.Errorf("no %q in:\n%s", want, unplanned)
		}
	}
}

func TestAnOpenJobKeepsWhatIsDone(t *testing.T) {
	js := newJobsAt(t)
	spec := JobSpec{Name: "big", Goal: "x"}
	for i := range maxTasks + 5 {
		spec.Tasks = append(spec.Tasks, TaskSpec{Name: fmt.Sprint("t", i), Agent: []string{"pi"}, Prompt: "x"})
	}
	j := js.applies(spec, Party{}, false)
	for _, task := range j.Tasks[:20] {
		js.Begin(task.ID, js.tick())
		js.end(task.Agent.Pane, TaskDone, "ok")
	}
	js.give("other", server, "")
	if plan, err := js.Plan(spec, Party{}, false); err != nil || plan.Changes() {
		t.Errorf("tasks would begin anew: %+v, %v", plan.Added, err)
	}
}

func TestATaskWaitsForWhatTakesThePlaceOfADroppedOne(t *testing.T) {
	js := newJobsAt(t)
	spec := export()
	spec.Tasks = append(spec.Tasks, TaskSpec{Name: "docs", Agent: []string{"pi"}, Prompt: "write them"})
	spec.Tasks[0].After = []string{"api", "docs"}
	j := js.applies(spec, lead, true)
	api, docs := j.Tasks[1], j.Tasks[2]
	for _, task := range []Task{api, docs} {
		js.Begin(task.ID, js.tick())
	}
	js.end(api.Agent.Pane, TaskDone, "ok")
	if _, err := js.Drop("api", lead); err != nil {
		t.Fatal(err)
	}
	j = js.applies(spec, lead, false)
	js.end(docs.Agent.Pane, TaskDone, "ok")
	js.next(j.Tasks[0].Agent.Pane, "")
	if plan, err := js.Plan(spec, lead, false); err != nil || plan.Changes() {
		t.Errorf("the same again: %+v, %v", plan, err)
	}
}

func TestATaskGivenAgainIsStillTheOneInTheFile(t *testing.T) {
	js := newJobsAt(t)
	j := js.applies(export(), lead, true)
	api, button := j.Tasks[1], j.Tasks[0]
	js.Begin(api.ID, js.tick())
	js.end(api.Agent.Pane, TaskDone, "ok")
	js.Begin(button.ID, js.tick())
	js.Stop(button.ID, "it was interrupted", js.tick())
	again := js.give("button", button.Agent, "")
	if again.Prompt != "do button" || !slices.Equal(again.After, button.After) {
		t.Errorf("got %+v", again)
	}
	js.Begin(again.ID, js.tick())
	if plan, err := js.Plan(export(), lead, false); err != nil || plan.Changes() {
		t.Errorf("got %+v, %v", plan, err)
	}
}

func TestATaskThatNeverBeganCanChange(t *testing.T) {
	js := newJobsAt(t)
	j := js.applies(export(), lead, true)
	js.Closed(j.Tasks[0].Agent.Pane, js.tick())
	if plan, err := js.Plan(export(), lead, false); err != nil || plan.Changes() {
		t.Errorf("the same again: %+v, %v", plan, err)
	}
	changed := export()
	changed.Tasks[0].Prompt = "add it on top"
	button := js.applies(changed, lead, false).Tasks[0]
	if button.State != TaskWaiting || button.Agent.Pane == 0 || button.Report.ForUser() != "" {
		t.Errorf("got %+v", button)
	}
}

// stuckOverAFinding is the job of export with api stuck, as its reviewer's finding counted.
func stuckOverAFinding(t *testing.T) (*jobsAt, Task) {
	t.Helper()
	js, api := found(t)
	js.end(api.Agent.Pane, TaskStuck, "It is right as it is")
	return js, js.named("api")
}

// heldByAFinding has that task given again to an agent in a folder, and returns the file
// that the job is from as well. Where that is not its worktree, the user led the job then.
func heldByAFinding(t *testing.T, to func(Task) (Party, string)) (*jobsAt, JobSpec) {
	t.Helper()
	js, api := stuckOverAFinding(t)
	agent, dir := to(api)
	giver := lead
	if dir != api.Dir {
		giver = Party{}
	}
	js.jobs[0].Leader = giver
	if _, err := js.Give(Task{Name: "api", Prompt: "build it", Agent: agent, Dir: dir}, giver, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	js.jobs[0].Leader = lead
	spec := export()
	spec.Tasks[1].Review, spec.Tasks[1].Retry = []string{"claude", "--model", "x"}, Retry{}
	return js, spec
}

func TestNoAgentChangesTheCheckOrReviewOfATaskThatAFindingHolds(t *testing.T) {
	for who, to := range map[string]func(Task) (Party, string){
		"the same agent":          func(api Task) (Party, string) { return api.Agent, api.Dir },
		"another agent":           func(api Task) (Party, string) { return server, api.Dir },
		"another agent elsewhere": func(Task) (Party, string) { return server, "" },
	} {
		for name, tc := range map[string]struct {
			change func(*TaskSpec)
			want   string
		}{
			"check":  {func(ts *TaskSpec) { ts.Check = "true" }, `the task "api", and no reviewer has passed it since, so no agent can change its check: `},
			"review": {func(ts *TaskSpec) { ts.Review = nil }, "so no agent can change its review: "},
			"another reviewer, and the prompt": {func(ts *TaskSpec) { ts.Review, ts.Prompt = []string{"yes"}, "build less" },
				"so no agent can change its review: "},
			"both": {func(ts *TaskSpec) { ts.Check, ts.Review = "", nil }, "so no agent can change its check and review: put back what floe task show api prints"},
		} {
			t.Run(who+", "+name, func(t *testing.T) {
				js, spec := heldByAFinding(t, to)
				if plan, err := js.Plan(spec, lead, false); err != nil || plan.Changes() {
					t.Fatalf("the file as it was: %+v, %v", plan, err)
				}
				tc.change(&spec.Tasks[1])
				js.wontApply(tc.want, spec, lead, false)
				// It is not one that never began either, once floe was started again.
				js.Stop(js.named("api").ID, "floe was restarted", js.tick())
				js.wontApply(tc.want, spec, lead, false)

				js.applies(spec, Party{}, false)
				if got := js.named("api"); got.Check != spec.Tasks[1].Check || !slices.Equal(got.Review, spec.Tasks[1].Review) {
					t.Errorf("the user's change was not taken: %+v", got)
				}
			})
		}
	}
}

func TestALeaderChangesAllElseOfATaskThatAFindingHolds(t *testing.T) {
	js, spec := heldByAFinding(t, func(api Task) (Party, string) { return api.Agent, api.Dir })
	spec.Tasks[1].Prompt, spec.Tasks[1].Retry, spec.Tasks[1].Agent = "build it with a header", Retry{Set: true, Times: 1}, []string{"pi"}
	js.applies(spec, lead, false)
	if got := js.named("api"); got.Prompt != "build it with a header" || got.Retry.Max() != 1 || got.Command[0] != "pi" || got.Check != "go test" || len(got.Review) == 0 {
		t.Errorf("got %+v", got)
	}
}

func TestALeaderChangesTheCheckOfATaskOnceAReviewerHasPassedIt(t *testing.T) {
	js, api := found(t)
	js.says(api.Agent.Pane, "fixed")
	js.checksOut()
	js.ReviewerKept(api.ID, js.tick())
	js.opened("c2", critic)
	if _, err := js.Review(critic.Pane, Verdict{Pass: true}, js.tick()); err != nil {
		t.Fatal(err)
	}
	// What is given under its name after that is new, and nothing holds it.
	js.give("api", api.Agent, "")
	spec := export()
	spec.Tasks[1].Check = "true"
	js.applies(spec, lead, false)
	if got := js.named("api"); got.State != TaskWaiting || got.Check != "true" || len(got.Review) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestDroppedWorkCountsAsBegun(t *testing.T) {
	const begun = `the check "tests" is new or has changed, and the job's work has begun`
	for name, tc := range map[string]struct {
		do    func(js *jobsAt, api Task)
		begun bool
	}{
		"dropped at work": {func(js *jobsAt, api Task) { js.Begin(api.ID, js.tick()) }, true},
		"dropped once done": {func(js *jobsAt, api Task) {
			js.Begin(api.ID, js.tick())
			js.end(api.Agent.Pane, TaskDone, "ok")
		}, true},
		"dropped once it had stopped": {func(js *jobsAt, api Task) {
			js.Begin(api.ID, js.tick())
			js.Stop(api.ID, "it was interrupted", js.tick())
		}, true},
		"given again, and dropped before that began": {func(js *jobsAt, api Task) {
			js.Begin(api.ID, js.tick())
			js.end(api.Agent.Pane, TaskStuck, "why?")
			js.give("api", api.Agent, "")
			js.Stop(js.named("api").ID, "floe was restarted", js.tick())
			js.give("api", api.Agent, "")
		}, true},
		"dropped before it began": {func(*jobsAt, Task) {}, false},
		"given again, and none of them began": {func(js *jobsAt, api Task) {
			js.Stop(api.ID, "its agent's window was closed", js.tick())
			js.give("api", api.Agent, "")
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			js := newJobsAt(t)
			js.trials = map[string]Trial{"export": failed, "tests": passed}
			spec := withCriteria()
			spec.Tasks = spec.Tasks[1:]
			js.applies(spec, lead, true)
			tc.do(js, js.named("api"))
			spec.Criteria[1].Check = "make check"
			applied := func(when string) {
				t.Helper()
				if tc.begun {
					js.wontApply(begun, spec, Party{}, false)
				} else if plan, err := js.Plan(spec, Party{}, false); err != nil || !slices.Equal(plan.Prove, []string{"tests"}) {
					t.Errorf("%s: got %+v, %v", when, plan, err)
				}
			}
			applied("while the task is there")
			if _, err := js.Drop("api", lead); err != nil {
				t.Fatal(err)
			}
			applied("once it is dropped")
			js.Restore(js.List(), js.tick())
			applied("after a restart")
		})
	}
}

func TestDroppedWorkCountsAsBegunIfFloeNoLongerKnows(t *testing.T) {
	for name, change := range map[string]func(*Job){
		"only the count of it is kept":     func(j *Job) { j.DroppedLost = 1 },
		"from before floe kept what began": func(j *Job) { j.Dropped = []Dropped{{Name: "old", State: TaskStopped}} },
		"given again before floe kept it":  func(j *Job) { j.Tasks[1].Past.Times = 1 },
	} {
		js := newJobsAt(t)
		js.trials = map[string]Trial{"export": failed, "tests": passed}
		js.applies(withCriteria(), Party{}, false)
		saved := js.List()
		change(&saved[0])
		js.Restore(saved, js.tick())
		spec := withCriteria()
		spec.Criteria[1].Check = "make check"
		if _, err := js.Plan(spec, Party{}, false); err == nil || !strings.Contains(err.Error(), "the job's work has begun") {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestNoAgentGivesATaskThatAFindingHoldsToAnAgentElsewhere(t *testing.T) {
	for name, dir := range map[string]string{
		"in a folder that floe does not know":            "",
		"in another folder":                              "/home",
		"in a folder whose name only begins as that one": "/src-worktrees",
	} {
		t.Run(name, func(t *testing.T) {
			js, _ := stuckOverAFinding(t)
			before := js.List()
			js.refused(`the task "api", and no reviewer has passed it since, so no agent can have it done outside its worktree csv-api, in /src, and floe does not know that the agent in server works there: give it to an agent there`,
				Task{Name: "api", Prompt: "x", Agent: server, Dir: dir}, lead, "")
			if after := js.List(); !reflect.DeepEqual(before, after) {
				t.Errorf("it changed something:\n%+v\n%+v", before, after)
			}

			// The user may, in a job that is theirs.
			js.jobs[0].Leader = Party{}
			if got, err := js.Give(Task{Name: "api", Prompt: "x", Agent: server, Dir: dir}, Party{}, nil, js.tick()); err != nil || got.Agent != server || got.Past.Times != 1 {
				t.Errorf("the user was refused: %+v, %v", got, err)
			}
		})
	}
}

func TestATaskThatAFindingHoldsIsReviewedWhoeverInItsWorktreeGetsIt(t *testing.T) {
	for name, to := range map[string]func(js *jobsAt, api Task) Task{
		"its own agent":             func(_ *jobsAt, api Task) Task { return Task{Agent: api.Agent} },
		"another in that folder":    func(_ *jobsAt, api Task) Task { return Task{Agent: server, Dir: api.Dir} },
		"another in a folder below": func(_ *jobsAt, api Task) Task { return Task{Agent: server, Dir: api.Dir + "/api"} },
		"another that has a task there": func(js *jobsAt, api Task) Task {
			js.jobs[0].Tasks = append(js.jobs[0].Tasks, Task{ID: 90, Name: "more", Job: api.Job, Agent: server, State: TaskDone, Worktree: api.Worktree, Dir: api.Dir})
			return Task{Agent: server}
		},
	} {
		t.Run(name, func(t *testing.T) {
			js, api := stuckOverAFinding(t)
			give := to(js, api)
			give.Name, give.Prompt = "api", "build it"
			again, err := js.Give(give, lead, nil, js.tick())
			if err != nil {
				t.Fatal(err)
			}
			if again.Worktree != "csv-api" || again.Dir != api.Dir || again.Base != api.Base || again.Finder != critic {
				t.Fatalf("got %+v", again)
			}
			js.Begin(again.ID, js.tick())
			js.says(again.Agent.Pane, "as it was")
			js.checksOut()
			js.again("c2")
			if got := js.named("api"); got.State != TaskReviewing || got.Round.Reviewer != critic {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestATaskThatNoFindingHoldsGoesToAnyAgent(t *testing.T) {
	js, api := reviewing(t)
	js.opened("c1", critic)
	js.Stop(api.ID, "it was interrupted", js.tick())
	if again := js.give("api", server, ""); again.Agent != server || again.Worktree != "" || len(again.Review) == 0 {
		t.Errorf("got %+v", again)
	}
}

func TestATaskThatIsJustHandedOutCannotChange(t *testing.T) {
	t.Parallel()
	const refused = `floe is just handing the task "button" to its agent, so it cannot change any more`
	for name, tc := range map[string]struct {
		changed []string
		// begun is set if the task has begun, and to is what floe types to.
		begun bool
		to    string
		want  string
	}{
		"typed to its agent":            {[]string{"button"}, false, "button", refused},
		"typed to another agent":        {[]string{"button"}, false, "api", ""},
		"typed, and another changes":    {[]string{"api"}, false, "button", ""},
		"typed something once it began": {[]string{"button"}, true, "button", ""},
	} {
		js := newJobsAt(t)
		j := js.applies(export(), Party{}, false)
		panes := map[string]PaneID{"button": j.Tasks[0].Agent.Pane, "api": j.Tasks[1].Agent.Pane}
		if tc.begun {
			js.Begin(js.named("button").ID, js.tick())
		}
		err := js.Handing(JobPlan{Job: j.ID, Changed: tc.changed}, func(pane PaneID) bool { return pane == panes[tc.to] })
		if got := fmt.Sprint(err); err == nil && tc.want != "" || err != nil && got != tc.want {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
	if err := newJobsAt(t).Handing(JobPlan{Added: []string{"button"}}, func(PaneID) bool { return true }); err != nil {
		t.Errorf("a job that begins: %v", err)
	}
}
