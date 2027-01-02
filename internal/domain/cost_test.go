package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

func (js *jobsAt) cost(name string) Cost {
	js.t.Helper()
	j, err := js.FindJob(name, 0)
	if err != nil {
		js.t.Fatal(err)
	}
	return j.Cost(js.now)
}

func TestWhatAJobHasTakenIsCounted(t *testing.T) {
	js := newJobsAt(t)
	j := js.applies(export(), lead, true)
	if c := js.cost("csv-export"); c != (Cost{Planned: 2, Tasks: 2, Agents: 2}) || c.Grown() {
		t.Fatalf("as it began: %+v", c)
	}
	button, api := j.Tasks[0], j.Tasks[1]
	js.Begin(api.ID, js.tick())
	js.end(api.Agent.Pane, TaskDone, "ok")

	// A fix for the agent that did the work costs a task and no agent.
	js.give("fix", api.Agent, "")
	if c := js.cost("csv-export"); c.Tasks != 3 || c.Agents != 2 || c.Planned != 2 || !c.Grown() {
		t.Errorf("after a fix: %+v", c)
	}
	// An agent that the job takes in counts, and so does one for a task that is added.
	js.give("review", css, "")
	more := export()
	more.Tasks = append(more.Tasks, TaskSpec{Name: "docs", Agent: []string{"claude"}, Prompt: "write them"})
	js.applies(more, lead, false)
	if c := js.cost("csv-export"); c.Tasks != 5 || c.Agents != 4 || c.Planned != 2 || c.Regiven != 0 {
		t.Errorf("after more: %+v", c)
	}

	// A task that is given again is counted as that, and its new agent too.
	js.Begin(js.next(css.Pane, "review").ID, js.tick())
	js.Closed(css.Pane, js.tick())
	again := Party{Pane: 40, Name: heard.Outside("css 2")}
	if regiven := js.give("review", again, ""); regiven.Past.Times != 1 {
		t.Errorf("the receipt has it as given again %d times", regiven.Past.Times)
	}
	if c := js.cost("csv-export"); c.Tasks != 5 || c.Agents != 5 || c.Regiven != 1 {
		t.Errorf("after a task was given again: %+v", c)
	}
	// Dropping a task gives nothing back but the task.
	if _, err := js.Drop("review", lead); err != nil {
		t.Fatal(err)
	}
	if c := js.cost("csv-export"); c.Tasks != 4 || c.Dropped != 1 || c.Agents != 5 || c.Planned != 2 || c.Regiven != 1 || !c.Grown() {
		t.Errorf("after a drop: %+v", c)
	}
	// A window that is renamed or closed is the same agent still.
	js.Rename(func(pane PaneID) (Party, bool) {
		return Party{Pane: pane, Name: heard.Outside("renamed")}, pane == button.Agent.Pane
	})
	js.Closed(again.Pane, js.tick())
	js.give("more", Party{Pane: button.Agent.Pane, Name: heard.Outside("renamed")}, "")
	if c := js.cost("csv-export"); c.Tasks != 5 || c.Agents != 5 {
		t.Errorf("after a rename: %+v", c)
	}
	want := "began with 2 tasks and has 5, 1 more dropped, in 5 agents, 1 given again, over 11s"
	if got := js.cost("csv-export").String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAJobBegunWithOnlyAGoalCountsFromItsLeadersFirstPlan(t *testing.T) {
	js := newJobsAt(t)
	goal := JobSpec{Name: "csv-export", Goal: "People can download any report", Leader: []string{"claude"}}
	j := js.applies(goal, Party{}, false)
	// The leader that floe opened is one of its agents.
	if c := js.cost("csv-export"); c != (Cost{Agents: 1, For: 0}) || c.Grown() || !strings.HasPrefix(c.String(), "has 0 tasks, in 1 agent, over ") {
		t.Fatalf("with only a goal: %+v, %q", c, c)
	}
	plan := export()
	plan.Check = ""
	js.applies(plan, j.Leader, false)
	if c := js.cost("csv-export"); c.Planned != 2 || c.Tasks != 2 || c.Agents != 3 || c.Grown() {
		t.Errorf("after the first plan: %+v", c)
	}
	plan.Tasks = append(plan.Tasks, TaskSpec{Name: "docs", Agent: []string{"claude"}, Prompt: "write them"})
	js.applies(plan, j.Leader, false)
	if c := js.cost("csv-export"); c.Planned != 2 || c.Tasks != 3 || c.Agents != 4 || !c.Grown() {
		t.Errorf("after the second: %+v", c)
	}
}

func TestALeaderIsToldOfTheCostOnlyOnceItsJobHasGrown(t *testing.T) {
	js := newJobsAt(t)
	j := js.applies(export(), lead, true)
	api := j.Tasks[1]
	js.Begin(api.ID, js.tick())
	js.end(api.Agent.Pane, TaskDone, "ok")
	if told := js.Tidings(js.News(lead.Pane), nil, nil, js.now); strings.Contains(told, "This job") || !strings.Contains(told, "Keep to your plan") {
		t.Errorf("as it began:\n%s", told)
	}
	fix := js.give("fix", api.Agent, "")
	js.Begin(fix.ID, js.tick())
	js.end(api.Agent.Pane, TaskDone, "ok")
	told := js.Tidings(js.News(lead.Pane), nil, nil, js.now.Add(3*time.Hour))
	if want := `2 of the 3 tasks of the job "csv-export" are done. This job began with 2 tasks and has 3, in 2 agents, over 3h.`; !strings.Contains(told, want) {
		t.Errorf("no %q in:\n%s", want, told)
	}
	// Tasks that an agent gives without a file are no job that floe counts.
	other := newJobsAt(t)
	other.give("api", server, "")
	if c := other.List()[0].Cost(other.now); c.Counted() {
		t.Errorf("a job without a name: %+v", c)
	}
}

func TestAJobFromBeforeFloeCountedCountsFromWhatItHas(t *testing.T) {
	at := taskT0
	worker := Party{Pane: 3, Name: heard.Outside("api"), Session: "work", Window: 3}
	gone := Party{Name: heard.Outside("css")}
	old := Job{ID: 1, Name: "csv-export", Goal: "x", Tasks: []Task{
		{ID: 1, Name: "api", Prompt: "x", State: TaskDone, Agent: worker, Given: at, Since: at.Add(time.Minute)},
		{ID: 2, Name: "fix", Prompt: "x", State: TaskDone, Agent: worker, Given: at.Add(time.Minute), Since: at.Add(2 * time.Minute), Past: Past{Times: 2}},
		{ID: 3, Name: "button", Prompt: "x", State: TaskDone, Agent: gone, Given: at.Add(time.Minute), Since: at.Add(5 * time.Minute)},
	}}
	counted := Job{ID: 2, Name: "docs", Goal: "x", Begun: at, Planned: 1, Regiven: 2, Crew: []Party{worker, gone, gone}, Tasks: []Task{
		{ID: 4, Name: "write", Prompt: "x", State: TaskDone, Agent: worker, Given: at, Since: at.Add(time.Hour)},
	}}
	var js Jobs
	js.Restore([]Job{old, counted}, at.Add(24*time.Hour))
	jobs := js.List()
	if c := jobs[0].Cost(at.Add(24 * time.Hour)); c != (Cost{Planned: 3, Tasks: 3, Agents: 2, Regiven: 2, For: 5 * time.Minute}) || c.Grown() {
		t.Errorf("an older job: %+v", c)
	}
	if c := jobs[1].Cost(at.Add(24 * time.Hour)); c != (Cost{Planned: 1, Tasks: 1, Agents: 3, Regiven: 2, For: time.Hour}) {
		t.Errorf("one that was counted: %+v", c)
	}
}

func TestHowLongSomethingLasted(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0s", 59 * time.Second: "59s", 12*time.Minute + 30*time.Second: "12m", 3 * time.Hour: "3h",
		2*time.Hour + 5*time.Minute: "2h5m", 49 * time.Hour: "2d",
	} {
		if got := Lasted(d); got != want {
			t.Errorf("%v: got %q, want %q", d, got, want)
		}
	}
}
