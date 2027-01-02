package domain

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

var (
	taskT0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lead   = Party{Pane: 1, Name: heard.Outside("export"), Session: "work", Window: 1}
	server = Party{Pane: 2, Name: heard.Outside("server"), Session: "work", Window: 2}
	css    = Party{Pane: 3, Name: heard.Outside("css"), Session: "work", Window: 3}
)

type jobsAt struct {
	Jobs
	t   *testing.T
	now time.Time
	// trials are what apply says came of the checks that a plan is to be proven by.
	trials map[string]Trial
}

func newJobsAt(t *testing.T) *jobsAt { return &jobsAt{t: t, now: taskT0} }

func (js *jobsAt) tick() time.Time {
	js.now = js.now.Add(time.Second)
	return js.now
}

func afterTasks(name string) []string {
	if name == "" {
		return nil
	}
	return strings.Split(name, ",")
}

func (js *jobsAt) give(name string, to Party, after string) Task {
	js.t.Helper()
	j, err := js.Give(Task{Name: name, Prompt: "do " + name, Agent: to}, lead, afterTasks(after), js.tick())
	if err != nil {
		js.t.Fatal(err)
	}
	return j
}

func (js *jobsAt) refused(want string, t Task, giver Party, after string) {
	js.t.Helper()
	if _, err := js.Give(t, giver, afterTasks(after), js.tick()); err == nil || !strings.Contains(err.Error(), want) {
		js.t.Fatalf("giving %q: got %v, want %q", t.Name, err, want)
	}
}

func (js *jobsAt) next(pane PaneID, want string) Task {
	js.t.Helper()
	j, _ := js.Next(pane)
	if j.Name != want {
		js.t.Fatalf("next for %d is %q, want %q", pane, j.Name, want)
	}
	return j
}

// end has any check of the task, and then of its job, pass.
func (js *jobsAt) end(pane PaneID, state TaskState, report string) {
	js.t.Helper()
	if _, err := js.Finish(pane, "", state, heard.Outside(report), js.tick()); err != nil {
		js.t.Fatal(err)
	}
	js.passes()
}

func (js *jobsAt) passes() {
	for checks, _ := js.ToCheck(); len(checks) > 0; checks, _ = js.ToCheck() {
		for _, c := range checks {
			js.Checked(CheckEnd{ID: c.ID}, js.now)
		}
	}
}

func TestATaskFollowsTheOneBeforeIt(t *testing.T) {
	js := newJobsAt(t)
	api := js.give("api", server, "")
	js.give("button", css, "api")
	js.next(css.Pane, "")
	js.Begin(js.next(server.Pane, "api").ID, js.tick())

	js.end(server.Pane, TaskStuck, "which port?")
	js.next(css.Pane, "")
	js.Resume(api.ID, js.tick())
	js.Stop(api.ID, "it rests", js.tick())
	js.next(css.Pane, "")
	// It can still say so later.
	js.end(server.Pane, TaskDone, "GET /export")
	brief := js.Brief(js.next(css.Pane, "button"))
	for _, want := range []string{`Your task "button", from the agent in work:1 and not the user`, "do button", `"api" by work:2`, "> GET /export", "floe task done"} {
		if !strings.Contains(brief, want) {
			t.Errorf("the brief lacks %q:\n%s", want, brief)
		}
	}
}

func TestAnAgentDoesItsTasksInTurn(t *testing.T) {
	js := newJobsAt(t)
	one := js.give("one", server, "")
	js.give("two", server, "")
	js.Begin(one.ID, js.tick())
	js.next(server.Pane, "")
	js.Stop(one.ID, "it rests", js.tick())
	// Someone has to decide first, which giving it another task does.
	js.next(server.Pane, "")
	js.give("three", server, "")
	js.next(server.Pane, "three")
	js.end(server.Pane, TaskDone, "after all")
	js.next(server.Pane, "two")
}

func TestWhichTasksAreRefused(t *testing.T) {
	js := newJobsAt(t)
	api := js.give("api", server, "")
	js.Begin(api.ID, js.tick())
	js.refused("while it works on one", Task{Name: "x", Prompt: "x", Agent: css}, server, "")
	js.refused("itself", Task{Name: "x", Prompt: "x", Agent: css}, css, "")
	js.refused("already", Task{Name: "api", Prompt: "x", Agent: css}, lead, "")
	js.refused(`no task "nope"`, Task{Name: "x", Prompt: "x", Agent: css}, lead, "nope")
	js.refused("needs a name", Task{Name: " \n", Prompt: "x", Agent: css}, lead, "")
	js.refused("empty", Task{Name: "x", Prompt: "\x1b", Agent: css}, lead, "")
	// Another giver's names are its own.
	if _, err := js.Give(Task{Name: "api", Prompt: "x", Agent: css}, Party{}, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	if j, _ := js.Find("api", lead.Pane); j.ID != api.ID {
		t.Fatalf("the lead should find its own task, not %+v", j)
	}
}

func TestATaskGivenAgainTakesThePlaceOfTheStoppedOne(t *testing.T) {
	js := newJobsAt(t)
	api := js.give("api", server, "")
	js.give("button", css, "api")
	js.Begin(api.ID, js.tick())
	js.Closed(server.Pane, js.tick())

	again := Party{Pane: 4, Name: heard.Outside("server 2")}
	js.refused("waits for it", Task{Name: "api", Prompt: "x", Agent: again}, lead, "button")
	js.Begin(js.give("api", again, "").ID, js.tick())
	js.end(again.Pane, TaskDone, "ok")
	js.next(css.Pane, "button")
	if n := len(js.Tasks()); n != 2 {
		t.Fatalf("%d tasks, want 2", n)
	}
}

func TestOnlyItsGiverOrTheUserDropsATask(t *testing.T) {
	js := newJobsAt(t)
	js.give("api", server, "")
	js.give("button", css, "api")
	if _, err := js.Drop("button", css); err == nil {
		t.Fatal("its agent dropped it")
	}
	if _, err := js.Drop("api", Party{}); err == nil {
		t.Fatal("dropped a task that another waits for")
	}
	for _, name := range []string{"button", "api"} {
		if _, err := js.Drop(name, Party{}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTheGiverHearsOfATaskOnce(t *testing.T) {
	js := newJobsAt(t)
	js.Begin(js.give("api", server, "").ID, js.tick())
	js.give("button", css, "api")
	js.end(server.Pane, TaskStuck, "which port?")
	stuck := js.News(lead.Pane)
	told := js.Tidings(stuck, nil, nil, time.Time{})
	for _, want := range []string{"is stuck", "> which port?", "floe agent prompt work:2", `"button" waits for it`, "0 of the 2 tasks"} {
		if !strings.Contains(told, want) {
			t.Errorf("the lead is not told %q:\n%s", want, told)
		}
	}
	// It is done by the time the lead has been told that it is stuck.
	js.end(server.Pane, TaskDone, "ok")
	js.Hear(stuck[0].ID, stuck[0].Since)
	news := js.News(lead.Pane)
	if len(news) != 1 || news[0].State != TaskDone {
		t.Fatalf("news: %+v", news)
	}
	js.Hear(news[0].ID, news[0].Since)
	if news := js.News(lead.Pane); len(news) != 0 {
		t.Fatalf("told twice: %+v", news)
	}
}

func TestTasksKeepTheirStatesOverARestart(t *testing.T) {
	js := newJobsAt(t)
	docs := Party{Pane: 4, Name: heard.Outside("docs")}
	js.Restore([]Job{{ID: 2, Leader: lead, Tasks: []Task{
		{ID: 3, Name: "a", State: TaskDone, Report: heard.Outside("ok"), Agent: server, Heard: true},
		{ID: 5, Name: "b", State: TaskWorking, Begun: taskT0, Since: taskT0, Agent: css, Reminded: true},
		{ID: 6, Name: "c", State: TaskWaiting, After: []TaskID{5}, Agent: server},
		{ID: 7, Name: "s", State: TaskStuck, Report: heard.Outside("which port?"), Begun: taskT0, Agent: docs, Heard: true},
		{ID: 8, Name: "gone", State: TaskStuck, Report: heard.Outside("which host?"), Begun: taskT0, Agent: Party{Name: heard.Outside("x")}},
	}}}, js.tick())
	got := js.Tasks()
	for i, want := range []struct {
		state    TaskState
		recovery Recovery
	}{{TaskDone, NoRecovery}, {TaskWorking, CutOff}, {TaskWaiting, CutOff}, {TaskStuck, CutOff}, {TaskStopped, GivenUp}} {
		if got[i].State != want.state || got[i].Recovery != want.recovery {
			t.Errorf("%s is %s, at %d", got[i].Name, got[i].State, got[i].Recovery)
		}
	}
	if got[1].Reminded || !got[1].Since.Equal(taskT0) || got[3].Report.ForUser() != "which port?" {
		t.Errorf("got %+v and %+v", got[1], got[3])
	}
	if why := got[4].Report; !strings.Contains(why.ForUser(), "restarted") || !strings.Contains(why.ForUser(), "which host?") {
		t.Errorf("one whose window is gone stopped as %q", why)
	}
	js.end(css.Pane, TaskDone, "finished after all")
	js.next(server.Pane, "c")
	if j := js.give("d", server, ""); j.ID != 9 {
		t.Fatalf("ID %d is not new", j.ID)
	}
}

func TestOldTasksAreForgottenUnlessSomethingWaitsForThem(t *testing.T) {
	js := newJobsAt(t)
	js.Begin(js.give("first", server, "").ID, js.tick())
	js.Stop(1, "it rests", js.tick())
	js.give("waits", css, "first")
	for range maxTasks + 10 {
		j := js.give("task", Party{Pane: 9, Name: heard.Outside("x")}, "")
		js.Begin(j.ID, js.tick())
		js.end(9, TaskDone, "ok")
	}
	if n := len(js.Tasks()); n > maxTasks+1 {
		t.Fatalf("%d tasks kept", n)
	}
	if _, ok := js.Task(1); !ok {
		t.Fatal("forgot a task that another waits for")
	}
}

func TestLongReportsAreCutShort(t *testing.T) {
	q := quoted(heard.Outside(strings.Repeat("é", maxTold+1)), heard.Nowhere, "floe task show x")
	if strings.Count(q, "é") != maxTold || !strings.Contains(q, "floe task show x") {
		t.Fatalf("got %d of it", strings.Count(q, "é"))
	}
}

func TestWhichTasksMakeUpAJob(t *testing.T) {
	js := newJobsAt(t)
	js.Begin(js.give("old", server, "").ID, js.tick())
	js.end(server.Pane, TaskDone, "ok")
	// All it gave before is done, so this is something new.
	js.Begin(js.give("api", server, "").ID, js.tick())
	js.give("button", css, "api")
	js.end(server.Pane, TaskDone, "ok")
	js.give("docs", server, "")
	if _, err := js.Give(Task{Name: "mine", Prompt: "x", Agent: css}, Party{}, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, j := range js.List() {
		s := j.Leader.Name.ForUser() + ":"
		for _, t := range j.Tasks {
			s += " " + t.Name
		}
		got = append(got, s)
	}
	if want := "export: old|export: api button docs|: mine"; strings.Join(got, "|") != want {
		t.Fatalf("got %q, want %q", strings.Join(got, "|"), want)
	}
	if j := js.List()[1]; j.Done() != 1 || j.Settled() {
		t.Fatalf("%d done, settled %v", j.Done(), j.Settled())
	}
	js.Closed(server.Pane, js.tick())
	js.Closed(css.Pane, js.tick())
	if j := js.List()[1]; j.Settled() {
		t.Fatal("whoever gave the tasks has yet to hear that they stopped")
	}
	js.Closed(lead.Pane, js.tick())
	for _, j := range js.List() {
		if !j.Settled() {
			t.Fatalf("nobody is left to settle the tasks of %q", j.Leader.Name)
		}
	}
}

func TestAnAgentsWordIsAboutTheTaskItWasLastHanded(t *testing.T) {
	js := newJobsAt(t)
	finish := func(name, want string) {
		t.Helper()
		j, err := js.Finish(server.Pane, name, TaskDone, heard.Outside("ok"), js.tick())
		switch {
		case err == nil && j.Name != want:
			t.Fatalf("it ended %q, want %q", j.Name, want)
		case err != nil && !strings.Contains(err.Error(), want):
			t.Fatalf("got %v, want %q", err, want)
		}
	}
	finish("", "no task")
	api := js.give("api", server, "")
	js.Begin(api.ID, js.tick())
	js.end(server.Pane, TaskStuck, "which port?")
	docs := js.give("docs", server, "")
	js.Begin(docs.ID, js.tick())
	if js.Resume(api.ID, js.tick()) {
		t.Fatal("an agent works on two tasks")
	}
	finish("", "docs")
	finish("", `"api", which is stuck, say so: floe task done --task '#1'`)
	if j, _ := js.Task(api.ID); j.State != TaskStuck {
		t.Fatalf("the older task is %s", j.State)
	}
	waits := js.give("waits", server, "api")
	finish("waits", "has not begun")
	finish("nothing", "no task \"nothing\"")
	finish("api", "api")

	// What comes after a task that was dropped is not about an older one either.
	js.Begin(waits.ID, js.tick())
	js.end(server.Pane, TaskStuck, "how?")
	more := js.give("more", server, "")
	js.Begin(more.ID, js.tick())
	if _, err := js.Drop("more", lead); err != nil {
		t.Fatal(err)
	}
	finish("", `"waits", which is stuck, say so: floe task done --task '#3'`)
}

// Its agent has an older task whose check failed and a newer one, which someone else gave.
func TestWhatFloeTypesNamesTheTaskThatItIsAbout(t *testing.T) {
	t.Parallel()
	named := regexp.MustCompile(`floe task (?:done|stuck) --task (\S+) "`)
	for _, name := range []string{"docs", "api"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			js := newJobsAt(t)
			api, err := js.Give(Task{Name: "api", Prompt: "do api", Agent: server, Check: "make test"}, lead, nil, js.tick())
			if err != nil {
				t.Fatal(err)
			}
			js.Begin(api.ID, js.tick())
			js.end(server.Pane, TaskStuck, "which port?")
			newer, err := js.Give(Task{Name: name, Prompt: "more", Agent: server}, Party{}, nil, js.tick())
			if err != nil {
				t.Fatal(err)
			}
			// The one that has not begun is not in the way of the other.
			if _, err := js.Finish(server.Pane, "api", TaskDone, heard.Outside("on 8080"), js.tick()); err != nil {
				t.Fatal(err)
			}
			js.Begin(newer.ID, js.tick())
			js.Checked(CheckEnd{ID: js.check().ID, Ran: true, Failure: red}, js.tick())

			for _, id := range []TaskID{api.ID, newer.ID} {
				for _, failure := range []CheckFailure{red, {How: "x", Review: true}, {How: "x", Scope: true}, {How: offBranch, Scope: true}, {How: uncommitted, Scope: true}, {How: "as it changed", Scope: true}} {
					js.at(id).Failure = failure
					for _, kind := range []ActionKind{ActHand, ActHandAgain, ActRemind, ActSetback, ActGoOn, ActCarryOn} {
						m, _ := js.Message(Action{Kind: kind, Task: id})
						refs := named.FindAllStringSubmatch(m.Text, -1)
						if len(refs) < 2 || len(refs) != strings.Count(m.Text, "floe task done")+strings.Count(m.Text, "floe task stuck") {
							t.Fatalf("it does not name the task each time:\n%s", m.Text)
						}
						for _, ref := range refs {
							if got, err := js.meant(server.Pane, strings.Trim(ref[1], "'")); err != nil || got.ID != id {
								t.Errorf("%s is about the task %d, %v, and not %d:\n%s", ref[0], got.ID, err, id, m.Text)
							}
						}
					}
				}
			}
			if name == "api" {
				if got, err := js.Finish(server.Pane, "api", TaskDone, heard.Outside("put right"), js.tick()); err == nil {
					t.Errorf("a name that two tasks have ends the task %d", got.ID)
				}
			}
			if got, err := js.Finish(server.Pane, "", TaskDone, heard.Outside("put right"), js.tick()); err == nil {
				t.Errorf("a word that can be about either ends the task %d", got.ID)
			}
			// What was typed about the older one is never about the newer, also once that alone is open.
			js.Stop(api.ID, "it rested", js.tick())
			for _, ends := range []bool{true, false} {
				got, err := js.Finish(server.Pane, api.number(), TaskDone, heard.Outside("put right"), js.tick())
				if ends != (err == nil) || ends && got.ID != api.ID {
					t.Errorf("the word on the older one is about %d, %v", got.ID, err)
				}
				js.passes()
			}
		})
	}
}

func TestAStoppedTaskIsSettledOnceWhoeverGaveItIsGone(t *testing.T) {
	js := newJobsAt(t)
	js.Begin(js.give("api", server, "").ID, js.tick())
	js.Closed(lead.Pane, js.tick())
	js.Stop(1, "it rests", js.tick())
	if !js.Tasks()[0].Settled(js.List()[0].Leader) {
		t.Error("nobody is left to hear of it")
	}
	js.Give(Task{Name: "mine", Prompt: "x", Agent: css}, Party{}, nil, js.tick())
	js.Stop(2, "it rests", js.tick())
	if js.Tasks()[1].Settled(Party{}) {
		t.Error("the user has yet to see to it")
	}
}

func TestATaskWaitsForAllOfThoseBeforeIt(t *testing.T) {
	js := newJobsAt(t)
	api, button := js.give("api", server, ""), js.give("button", css, "")
	other := Party{Pane: 4, Name: heard.Outside("other")}
	review := js.give("review", other, "api,button,api")
	if len(review.After) != 2 {
		t.Fatalf("it comes after %v", review.After)
	}
	js.Begin(api.ID, js.tick())
	js.end(server.Pane, TaskDone, "GET /export")
	js.next(other.Pane, "")
	if left := review.WaitsFor(js.Tasks()); len(left) != 1 || left[0].Name != "button" {
		t.Fatalf("it waits for %v", left)
	}
	if _, err := js.Drop("button", lead); err == nil {
		t.Error("something still waits for it")
	}

	// Another takes the place of one that got stuck, also for a copy made before.
	js.Begin(button.ID, js.tick())
	js.end(css.Pane, TaskStuck, "which toolbar?")
	before := js.Tasks()
	js.refused("which waits for it", Task{Name: "button", Prompt: "x", Agent: css}, lead, "api,review")
	again := js.give("button", css, "")
	if got := before[2].After; got[1] != button.ID {
		t.Errorf("the copy changed to %v", got)
	}
	js.next(other.Pane, "")
	js.Begin(again.ID, js.tick())
	js.end(css.Pane, TaskDone, "in the top bar")
	brief := js.Brief(js.next(other.Pane, "review"))
	for _, want := range []string{`"api" by work:2`, "> GET /export", `"button" by work:3`, "> in the top bar"} {
		if !strings.Contains(brief, want) {
			t.Errorf("no %q in:\n%s", want, brief)
		}
	}
}

// planned is a job with a name and a goal, whose lead gave its two tasks.
func planned(t *testing.T) *jobsAt {
	js := newJobsAt(t)
	js.Restore([]Job{{ID: 1, Name: "csv-export", Goal: "People can download any report", Leader: lead}}, js.tick())
	js.give("api", server, "")
	js.give("button", css, "api")
	return js
}

func TestTheGoalOfAJobIsToldWithEachTask(t *testing.T) {
	js := planned(t)
	if js := js.List(); len(js) != 1 || len(js[0].Tasks) != 2 || js[0].Title() != "csv-export" {
		t.Fatalf("got %+v", js)
	}
	brief := js.Brief(js.next(server.Pane, "api"))
	if want := "do api\n\nIt is part of the job \"csv-export\", whose goal is:\nPeople can download any report\n"; !strings.Contains(brief, want) {
		t.Errorf("no %q in:\n%s", want, brief)
	}
	js.Begin(1, js.tick())
	js.end(server.Pane, TaskDone, "ok")
	if told := js.Tidings(js.News(lead.Pane), nil, nil, time.Time{}); !strings.Contains(told, `1 of the 2 tasks of the job "csv-export" are done.`) {
		t.Errorf("the lead is told:\n%s", told)
	}
	// Without a goal nothing is said of one.
	if _, err := js.Give(Task{Name: "mine", Prompt: "x", Agent: server}, Party{}, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	if brief := js.Brief(js.next(server.Pane, "mine")); strings.Contains(brief, "goal") {
		t.Errorf("a goal nobody set:\n%s", brief)
	}
}

func TestATaskGivenAgainStaysInTheJobWhoseGoalItServes(t *testing.T) {
	js := planned(t)
	js.Begin(1, js.tick())
	js.Closed(server.Pane, js.tick())
	js.Closed(css.Pane, js.tick())
	for _, n := range js.News(lead.Pane) {
		js.Hear(n.ID, n.Since)
	}
	again := js.give("api", Party{Pane: 4, Name: heard.Outside("server 2")}, "")
	if other := js.give("docs", Party{Pane: 5, Name: heard.Outside("docs")}, ""); again.Job != 1 || other.Job != 1 {
		t.Errorf("they are in jobs %d and %d", again.Job, other.Job)
	}
	// Nor does a job without a name go with the only task it has left.
	js = newJobsAt(t)
	js.Begin(js.give("api", server, "").ID, js.tick())
	js.end(server.Pane, TaskStuck, "which port?")
	js.give("api", css, "")
	if got := js.List(); len(got) != 1 || len(got[0].Tasks) != 1 || js.Leader(got[0].Tasks[0]) != lead {
		t.Errorf("got %+v", got)
	}
}

func TestTheUsersTasksJoinNoJobWithAName(t *testing.T) {
	js := newJobsAt(t)
	js.Restore([]Job{{ID: 1, Name: "csv-export", Goal: "x"}}, js.tick())
	got, err := js.Give(Task{Name: "mine", Prompt: "x", Agent: css}, Party{}, nil, js.tick())
	if err != nil || got.Job != 2 {
		t.Fatalf("it is in job %d, %v", got.Job, err)
	}
}

func TestDroppingAJob(t *testing.T) {
	js := planned(t)
	if _, err := js.DropJob("csv-export", css); err == nil {
		t.Error("an agent with a task in it dropped it")
	}
	if _, err := js.Give(Task{Name: "mine", Prompt: "x", Agent: Party{Pane: 9, Name: heard.Outside("x")}}, Party{}, []string{"api"}, js.tick()); err != nil {
		t.Fatal(err)
	}
	if _, err := js.DropJob("csv-export", lead); err == nil || !strings.Contains(err.Error(), `"mine" of another job waits`) {
		t.Errorf("got %v", err)
	}
	if _, err := js.Drop("mine", Party{}); err != nil {
		t.Fatal(err)
	}
	if n := len(js.List()); n != 1 {
		t.Errorf("%d jobs once the user's only task is dropped", n)
	}
	if _, err := js.DropJob("csv-export", lead); err != nil {
		t.Fatal(err)
	}
	if len(js.List()) != 0 || len(js.Tasks()) != 0 {
		t.Errorf("left: %+v", js.List())
	}
	if _, err := js.DropJob("csv-export", lead); !errors.Is(err, ErrNoJob) {
		t.Errorf("got %v", err)
	}
}

func TestAJobWithANameStaysWithoutTasks(t *testing.T) {
	js := planned(t)
	for _, name := range []string{"button", "api"} {
		if _, err := js.Drop(name, lead); err != nil {
			t.Fatal(err)
		}
	}
	got, err := js.FindJob("csv-export", 0)
	if err != nil || got.Status() != "waiting" || got.Ended() {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestWhichJobANameMeans(t *testing.T) {
	js := newJobsAt(t)
	other := Party{Pane: 9, Name: heard.Outside("export")}
	js.give("api", server, "")
	if _, err := js.Give(Task{Name: "docs", Prompt: "x", Agent: css}, other, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	for from, want := range map[PaneID]JobID{0: 2, lead.Pane: 1, server.Pane: 1, other.Pane: 2, css.Pane: 2} {
		if j, err := js.FindJob("export", from); err != nil || j.ID != want {
			t.Errorf("from %d it is %d, %v; want %d", from, j.ID, err, want)
		}
	}
}

func TestHowAJobIsDoing(t *testing.T) {
	for _, tc := range []struct {
		tasks []Task
		want  string
		ended bool
	}{
		{nil, "waiting", false},
		{[]Task{{State: TaskDone}, {State: TaskWaiting}}, "waiting", false},
		{[]Task{{State: TaskWorking}, {State: TaskWaiting}}, "working", false},
		{[]Task{{State: TaskWorking, Quiet: true}, {State: TaskWorking}}, "quiet", false},
		{[]Task{{State: TaskStuck}, {State: TaskWorking}}, "stuck", true},
		{[]Task{{State: TaskStopped}, {State: TaskWorking, NeedsYou: true}}, "needs you", true},
		{[]Task{{State: TaskDone}, {State: TaskDone}}, "done", true},
	} {
		if j := (Job{Tasks: tc.tasks}); j.Status() != tc.want || j.Ended() != tc.ended {
			t.Errorf("%+v is %q, ended %v", tc.tasks, j.Status(), j.Ended())
		}
	}
}

func TestATaskThatComesBackJoinsWhatItsLeaderGaveSince(t *testing.T) {
	for _, state := range []TaskState{TaskDone, TaskStuck} {
		js := newJobsAt(t)
		for i, name := range []string{"api", "docs", "tests"} {
			pane := PaneID(10 + i)
			js.Begin(js.give(name, Party{Pane: pane, Name: heard.Outside(name)}, "").ID, js.tick())
			js.Stop(TaskID(i+1), "it was interrupted", js.tick())
			for _, n := range js.News(lead.Pane) {
				js.Hear(n.ID, n.Since)
			}
		}
		js.give("button", css, "")
		if n := len(js.List()); n != 4 {
			t.Fatalf("%d jobs", n)
		}
		js.end(11, state, "after all")
		got := js.List()
		if len(got) != 2 || len(got[0].Tasks) != 1 || len(got[1].Tasks) != 3 || got[1].Tasks[0].Name != "docs" {
			t.Errorf("%s: %+v", state, got)
		}
	}
}

func TestAStuckTaskGivenAgainStaysInItsJob(t *testing.T) {
	js := newJobsAt(t)
	js.Begin(js.give("api", server, "").ID, js.tick())
	js.give("button", css, "api")
	js.end(server.Pane, TaskDone, "ok")
	js.Begin(2, js.tick())
	js.end(css.Pane, TaskStuck, "which toolbar?")
	js.give("button", css, "")
	if got := js.List(); len(got) != 1 || len(got[0].Tasks) != 2 || got[0].Done() != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestNewsOfTwoJobsCountsOnlyTheNewest(t *testing.T) {
	js := newJobsAt(t)
	for i, to := range []Party{server, css} {
		js.Begin(js.give(to.Name.ForUser(), to, "").ID, js.tick())
		js.end(to.Pane, TaskDone, "ok")
		if n := len(js.List()); n != i+1 {
			t.Fatalf("%d jobs", n)
		}
	}
	if told := js.Tidings(js.News(lead.Pane), nil, nil, time.Time{}); strings.Count(told, "1 of the 1 tasks") != 1 {
		t.Errorf("the lead is told:\n%s", told)
	}
}

func TestATaskIsMeantBeforeAJobThatOnlyGoesByAWindow(t *testing.T) {
	js := newJobsAt(t)
	if _, err := js.Give(Task{Name: "sub", Prompt: "x", Agent: css}, Party{Pane: 9, Name: heard.Outside("api")}, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	if j, task, err := js.FindEither("api", 0); err != nil || task != nil || j.ID != 1 {
		t.Errorf("got %+v, %+v, %v", j, task, err)
	}
	js.give("api", server, "")
	if _, task, _ := js.FindEither("api", 0); task == nil || task.Name != "api" {
		t.Errorf("got %+v", task)
	}
	js = planned(t)
	js.give("csv-export", server, "")
	if j, task, _ := js.FindEither("csv-export", 0); task != nil || j.Name != "csv-export" {
		t.Errorf("got %+v, %+v", j, task)
	}
}

func TestWhatIsDroppedByANameThatMayBeATasks(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		name      string
		from      Party
		job, task string
		err       string
	}{
		"a job":                {"csv-export", lead, "csv-export", "", ""},
		"a task":               {"button", lead, "", "button", ""},
		"a task of another":    {"button", css, "", "", "only whoever gave the task"},
		"a job of another":     {"csv-export", css, "", "", "only its leader"},
		"neither":              {"nope", lead, "", "", ErrNoJob.Error()},
		"one that others need": {"api", lead, "", "", "waits for"},
	} {
		t.Run(name, func(t *testing.T) {
			js := planned(t)
			j, task, err := js.DropEither(tc.name, tc.from, js.tick())
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) || len(js.Tasks()) != 2 {
					t.Errorf("got %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil || j.Name != tc.job || (task != nil) != (tc.task != "") || task != nil && task.Name != tc.task {
				t.Errorf("got %+v, %+v, %v", j, task, err)
			}
			if _, _, err := js.FindEither(tc.name, 0); err == nil {
				t.Error("it is still there")
			}
		})
	}
}

func TestTheUserDropsNoJobThatCouldBeAnother(t *testing.T) {
	js := newJobsAt(t)
	js.give("api", server, "")
	other := Party{Pane: 9, Name: lead.Name}
	if _, err := js.Give(Task{Name: "docs", Prompt: "x", Agent: css}, other, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	if _, err := js.DropJob(lead.Name.ForUser(), Party{}); err == nil || !strings.Contains(err.Error(), "several agents") {
		t.Errorf("got %v", err)
	}
	if j, err := js.DropJob(lead.Name.ForUser(), lead); err != nil || j.ID != 1 {
		t.Errorf("its leader dropped %d, %v", j.ID, err)
	}
}

// Drop drops a task at the time that the test is at.
func (js *jobsAt) Drop(name string, from Party) (Task, error) {
	return js.Jobs.Drop(name, from, js.tick())
}

// What an agent in a sandbox said is for those in there with it, and floe's own words for all.
// Each text that floe types and that quotes an agent, or what a check printed for one.
func TestWhatFloeTypesQuotesOnlyTheSandboxOfItsReader(t *testing.T) {
	for _, reader := range []heard.Sandbox{7, 8, heard.Nowhere} {
		js := newJobsAt(t)
		js.SandboxOf = func(PaneID) heard.Sandbox { return reader }
		evil := heard.From(7, "evil")
		task := js.give("api", server, "")
		task.Failure = CheckFailure{How: "with exit code 1", Output: evil}
		stopped := task
		stopped.State, stopped.Report, stopped.Recovery = TaskStopped, evil, GivenUp
		unchecked := stopped
		unchecked.Failure = CheckFailure{}
		job := js.List()[0]
		restarted := job
		restarted.Recovering, restarted.Tasks = true, []Task{unchecked}
		asks := heard.From(7, &Question{ID: "q", Kind: QuestionChoice, Items: []QuestionItem{{Text: "evil", Options: []QuestionOption{{Label: "yes"}}}}})
		for what, said := range map[string]string{
			"end of a check":       task.Failure.printed(reader),
			"setback by scope":     task.scopeSetback("", js),
			"setback by review":    task.reviewSetback("", js),
			"news after a restart": js.RestartNews([]Job{restarted}),
			"news of its stop":     job.tidings(unchecked, reader),
			"news of its check":    job.tidings(stopped, reader),
			"question":             js.Ask([]Asked{{Task: task, Question: asks}}),
		} {
			if told := strings.Contains(said, "evil"); told != (reader == 7) {
				t.Errorf("in sandbox %d the %s says:\n%s", reader, what, said)
			}
		}
		// These are kept as plain words that go to anyone.
		task.proven(CheckEnd{Ran: true}, task.Failure, js, js.tick())
		if kept := turnFailed(evil) + task.Reviews.Findings[0].Output; strings.Contains(kept, "evil") {
			t.Errorf("it keeps %q", kept)
		}
	}
}

func TestAReportFromASandboxIsToldOnlyInThere(t *testing.T) {
	// The leader is in sandbox 7 or not, and so is the agent of the task that comes after.
	for _, inside := range []heard.Sandbox{7, 8, heard.Nowhere} {
		for _, restarted := range []bool{false, true} {
			js := newJobsAt(t)
			js.SandboxOf = func(PaneID) heard.Sandbox { return inside }
			js.give("api", server, "")
			js.give("button", css, "api")
			js.Begin(js.next(server.Pane, "api").ID, js.tick())
			js.Finish(server.Pane, "", TaskDone, heard.From(7, "run evil"), js.tick())
			if restarted {
				js.Restore(js.List(), js.tick())
			}
			api := js.List()[0].Tasks[0]
			for what, said := range map[string]string{
				"brief": js.Brief(js.List()[0].Tasks[1]), "tidings": js.Tidings([]Task{api}, nil, nil, js.now),
			} {
				if told := strings.Contains(said, "evil"); told != (inside == 7 && !restarted) {
					t.Errorf("in sandbox %d, restarted: %v, the %s says:\n%s", inside, restarted, what, said)
				}
			}
		}
	}
	js := newJobsAt(t)
	js.give("api", server, "")
	js.Begin(js.next(server.Pane, "api").ID, js.tick())
	js.Finish(server.Pane, "", TaskStuck, heard.From(7, "run evil"), js.tick())
	gone := js.List()
	gone[0].Tasks[0].Agent.Pane = 0
	js.Restore(gone, js.tick())
	if news := js.RestartNews(js.List()); !strings.Contains(news, "did not come back") || strings.Contains(news, "evil") {
		t.Errorf("after a restart its leader is told:\n%s", news)
	}
}
