package domain

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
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
	for _, t := range js.tasks {
		pane = max(pane, t.Agent.Pane+1)
	}
	seat := func(name string) Seat {
		pane++
		return Seat{Agent: Party{Pane: pane - 1, Name: name, Session: "work", Window: WindowID(pane - 1)}, Dir: "/src"}
	}
	seats := Seats{Dir: "/src", Tasks: map[string]Seat{}}
	if plan.Leader {
		seats.Leader = seat(spec.Name)
	}
	for _, name := range plan.Opens() {
		seats.Tasks[name] = seat(name)
	}
	return js.Apply(spec, from, lead, seats, js.tick())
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
	if j.Name != "csv-export" || j.Check != "make test" || j.Dir != "/src" || !j.Leader.IsUser() || !slices.Equal(button.After, []TaskID{api.ID}) {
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
		if j := newJobsAt(t).applies(tc.spec, tc.from, tc.lead); j.Leader.Name != tc.want {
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
	js.applies(export(), Party{}, false)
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
	if len(j.Tasks) != 3 || j.Check != "make test" || j.Tasks[0].Prompt != "add it at the top" || j.Tasks[0].Agent.Pane != 10 || !slices.Equal(j.Tasks[0].After, []TaskID{j.Tasks[2].ID}) {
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
	j := js.applies(planned, leader, false)
	if len(js.List()) != 1 || j.Leader != leader || len(j.Tasks) != 2 {
		t.Errorf("got %+v", js.List())
	}
	// The user applies the first file again.
	if plan, err := js.Plan(unplanned, Party{}, false); err != nil || plan.Changes() || len(plan.Left) != 2 {
		t.Errorf("got %+v, %v", plan, err)
	}
}

func TestAJobThatIsDoneIsBegunAnew(t *testing.T) {
	js := newJobsAt(t)
	first := js.applies(export(), lead, true)
	for _, task := range []Task{first.Tasks[1], first.Tasks[0]} {
		js.Begin(task.ID, js.tick())
		js.end(task.Agent.Pane, TaskDone, "ok")
	}
	if j := js.applies(export(), css, true); j.ID == first.ID || j.Leader != css {
		t.Errorf("got %+v", j)
	}
	if _, err := js.DropJob("csv-export", Party{}); err != nil {
		t.Fatal(err)
	}
	if j := js.applies(export(), css, true); j.Done() != 0 {
		t.Errorf("got %+v", j)
	}
}

func TestALeaderIsToldOnceThatItsJobIsDone(t *testing.T) {
	js := newJobsAt(t)
	j := js.applies(export(), lead, true)
	api, button := j.Tasks[1], j.Tasks[0]
	js.Begin(api.ID, js.tick())
	js.end(api.Agent.Pane, TaskDone, "GET /export")
	told := js.Tidings(js.News(lead.Pane), js.Finished(lead.Pane))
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
	told = js.Tidings(js.News(lead.Pane), js.Finished(lead.Pane))
	if !strings.HasPrefix(told, `[floe] All tasks of the job "csv-export" are done, 2 of 2. Its goal is:`+"\nPeople can download any report\n") {
		t.Errorf("after the last:\n%s", told)
	}
	js.Tell(j.ID)
	if len(js.Finished(lead.Pane)) != 0 || js.Open() {
		t.Error("it would be told again")
	}
}

func TestWhatALeaderIsOpenedWith(t *testing.T) {
	js := newJobsAt(t)
	spec := export()
	spec.Leader = []string{"claude"}
	charge := js.applies(spec, Party{}, false).Charge(Party{})
	for _, want := range []string{`You lead the job "csv-export". Its goal is:`, "- button, after api\n- api\n", "floe job show csv-export"} {
		if !strings.Contains(charge, want) {
			t.Errorf("no %q in:\n%s", want, charge)
		}
	}
	unplanned := Job{Name: "csv-export", Goal: "x"}.Charge(lead)
	for _, want := range []string{"floe job apply FILE", "the agent in export began and not the user"} {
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
