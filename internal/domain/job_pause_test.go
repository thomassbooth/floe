package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

func (js *jobsAt) paused() {
	js.t.Helper()
	if _, err := js.PauseJob("csv-export", Party{}, js.tick()); err != nil {
		js.t.Fatal(err)
	}
}

func (js *jobsAt) resumed() {
	js.t.Helper()
	if _, err := js.ResumeJob("csv-export", Party{}, js.tick()); err != nil {
		js.t.Fatal(err)
	}
}

// idle fails unless nothing at all is to be done.
func (js *jobsAt) idle() {
	js.t.Helper()
	nobody := func(PaneID) bool { return false }
	if work, review, speak := js.AtWork(), js.InReview(), js.ToSpeakTo(nobody); len(work)+len(review)+len(speak) > 0 {
		js.t.Errorf("there is something to decide about %+v, %+v and %+v", work, review, speak)
	}
	if checks, begun := js.ToCheck(); len(checks) > 0 || begun {
		js.t.Errorf("to check: %+v", checks)
	}
	if scopes := js.ToScope(); len(scopes) > 0 {
		js.t.Errorf("to look at: %+v", scopes)
	}
	if len(js.Minded())+len(js.Awaited()) > 0 {
		js.t.Errorf("held at work: %v and %v", js.Minded(), js.Awaited())
	}
}

func TestAPausedJobDecidesNothing(t *testing.T) {
	t.Parallel()
	busy := func(js *jobsAt) bool {
		checks, _ := js.ToCheck()
		return len(checks)+len(js.ToScope())+len(js.AtWork())+len(js.InReview())+len(js.ToSpeakTo(func(PaneID) bool { return false })) > 0
	}
	for name, begin := range map[string]func(*testing.T) *jobsAt{
		"with a task to hand out": func(t *testing.T) *jobsAt {
			js := newJobsAt(t)
			js.applies(export(), lead, true)
			return js
		},
		"with a task at work": func(t *testing.T) *jobsAt { js, _ := working(t, Retry{}); return js },
		"with a task that is retrying": func(t *testing.T) *jobsAt {
			js, _ := working(t, Retry{Set: true, Times: 5})
			js.fails(TurnFailure{Why: heard.Outside("overloaded"), Kind: FailurePassing}, 0)
			return js
		},
		"with a stuck task": func(t *testing.T) *jobsAt {
			js, api := working(t, Retry{})
			js.end(api.Agent.Pane, TaskStuck, "which format?")
			return js
		},
		"with a check":               func(t *testing.T) *jobsAt { js, _ := checking(t, Retry{}); return js },
		"with a checkout to be made": func(t *testing.T) *jobsAt { js, _ := reviewing(t); return js },
		"with a reviewer":            func(t *testing.T) *jobsAt { js, _ := reviewing(t); js.opened("c1", critic); return js },
		"with a finding that is run": func(t *testing.T) *jobsAt {
			js, _ := reviewing(t)
			js.opened("c1", critic)
			js.finds(critic, "false")
			return js
		},
		"with a check of its own": func(t *testing.T) *jobsAt {
			js := newJobsAt(t)
			js.applies(export(), lead, true)
			js.finish()
			return js
		},
		"with an end yet to be heard": func(t *testing.T) *jobsAt {
			js, api := working(t, Retry{})
			js.Stop(api.ID, "it exited", js.tick())
			return js
		},
	} {
		t.Run(name, func(t *testing.T) {
			js := begin(t)
			if !busy(js) {
				t.Fatal("there was nothing to do before")
			}
			js.paused()
			js.idle()
			if got := js.List()[0]; got.Status() != "paused" || got.Why != "paused by you" || !got.Ended() {
				t.Errorf("it is %s, %q", got.Status(), got.Why)
			}
			js.resumed()
			if got := js.List()[0]; !busy(js) || got.Status() == "paused" || got.Why != "" {
				t.Errorf("once resumed it is %s, %q", got.Status(), got.Why)
			}
		})
	}
}

func TestWhatIsSaidWhileAJobIsPausedIsKept(t *testing.T) {
	t.Parallel()
	js, api := working(t, Retry{})
	button := js.named("button").Agent.Pane
	js.paused()
	if got := js.says(api.Agent.Pane, "GET /export"); got.State != TaskChecking || got.Report.ForUser() != "GET /export" {
		t.Fatalf("got %+v", got)
	}
	js.idle()
	js.resumed()
	js.checked(CheckFailure{})
	js.next(button, "button")

	js.paused()
	js.next(button, "")
	js.resumed()
	js.Begin(js.next(button, "button").ID, js.tick())
	js.paused()
	js.end(button, TaskStuck, "which toolbar?")
	js.idle()
	js.resumed()
	if news := js.News(lead.Pane); len(news) != 2 || news[0].State != TaskStuck {
		t.Errorf("its leader is to hear of %+v", news)
	}
}

func TestWhatRanAsAJobWasPausedDoesNotCount(t *testing.T) {
	t.Parallel()
	js, _ := checking(t, Retry{})
	ended := js.check()
	js.paused()
	js.resumed()
	// It is of the run that floe ended, and can come once the job goes on.
	if js.Checked(CheckEnd{ID: ended.ID, Failure: red}, js.tick()) || js.named("api").State != TaskChecking {
		t.Fatalf("it counted: %+v", js.named("api"))
	}
	js.checked(CheckFailure{})
	js.Begin(js.next(js.named("button").Agent.Pane, "button").ID, js.tick())
	js.says(js.named("button").Agent.Pane, "ok")

	own := js.check()
	js.paused()
	js.resumed()
	if again := js.check(); again.ID == own.ID || again.Command != own.Command || js.Checked(CheckEnd{ID: own.ID, Failure: red}, js.tick()) {
		t.Errorf("the job's check runs as %+v after %+v", again, own)
	}
}

func TestAPauseTakesNoneOfTheTimeOfAnAgent(t *testing.T) {
	t.Parallel()
	js, _ := reviewing(t)
	js.opened("c1", critic)
	js.paused()
	js.now = js.now.Add(2 * MaxReviewTime)
	js.resumed()
	if api := js.named("api"); api.ReviewOverdue(js.now) || js.now.After(api.ReviewerDue()) {
		t.Errorf("its reviewer has until %v at %v", api.ReviewEnds(), js.now)
	}

	js, api := working(t, Retry{})
	rested := AgentView{State: AgentIdle, Since: js.now, Open: true, Turn: TurnView{Heeds: true, Interrupted: true}}
	gone := AgentView{AbsentSince: js.now}
	js.paused()
	js.now = js.now.Add(time.Hour)
	js.resumed()
	wants(t, decided(js, Worker, api, rested, js.now), Action{Kind: ActLook, At: js.now.Add(InterruptedGrace)})
	wants(t, decided(js, Worker, api, gone, js.now), Action{Kind: ActLook, At: js.now.Add(TaskGrace)})
	wants(t, decided(js, Worker, api, rested, js.now.Add(InterruptedGrace)), Action{Kind: ActStop, Task: api.ID, Why: wasStopped})
}

func TestATaskIsTriedAgainOnlyOnceItsJobGoesOn(t *testing.T) {
	t.Parallel()
	js, api := working(t, Retry{Set: true, Times: 5})
	js.fails(TurnFailure{Why: heard.Outside("overloaded"), Kind: FailurePassing}, 0)
	due := js.named("api").RetryAt
	resting := AgentView{State: AgentIdle, Since: js.now, Open: true}
	js.paused()
	js.resumed()
	wants(t, decided(js, Worker, api, resting, js.now), Action{Kind: ActLook, At: due})
	js.paused()
	js.now = due
	js.idle()
	js.resumed()
	wants(t, decided(js, Worker, api, resting, js.now), Action{Kind: ActGoOn, Task: api.ID})
}

func TestWhatFloeWasAboutToTypeIsNotTypedOnceTheJobIsPaused(t *testing.T) {
	t.Parallel()
	js := newJobsAt(t)
	js.applies(export(), lead, true)
	hand, ok := js.Message(Action{Kind: ActHand, Task: js.named("api").ID})
	if !ok || !js.Stands(hand) {
		t.Fatal("there was no reason to hand out the task")
	}
	js.paused()
	if js.Stands(hand) || len(js.Unsaid(hand, NotThere)) > 0 {
		t.Error("the task is handed out, or stops")
	}
	js.resumed()
	if !js.Stands(hand) {
		t.Error("the task is not handed out any more")
	}
}

func TestAPausedJobTakesNewTasks(t *testing.T) {
	t.Parallel()
	js := newJobsAt(t)
	spec := export()
	js.applies(spec, lead, true)
	js.paused()
	spec.Tasks = append(spec.Tasks, TaskSpec{Name: "docs", Agent: []string{"codex"}, Prompt: "say how"})
	if got := js.applies(spec, lead, false); !got.Paused() || len(got.Tasks) != 3 {
		t.Fatalf("got %+v", got)
	}
	js.give("more", server, "")
	js.idle()
	js.next(server.Pane, "")
	js.next(js.named("docs").Agent.Pane, "")
	js.resumed()
	js.next(server.Pane, "more")
	js.next(js.named("docs").Agent.Pane, "docs")
}

func TestAnAgentGoesOnWithItsOtherJobsWhileOneIsPaused(t *testing.T) {
	t.Parallel()
	js := newJobsAt(t)
	js.applies(export(), lead, true)
	api := js.named("api").Agent
	if _, err := js.Give(Task{Name: "mine", Prompt: "x", Agent: api}, Party{}, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	js.next(api.Pane, "api")
	js.paused()
	js.next(api.Pane, "mine")
}

func TestWhoMayPauseAJobAndWhen(t *testing.T) {
	t.Parallel()
	over := func(js *jobsAt) { js.finish(); js.passes() }
	pause, resume := (*Jobs).PauseJob, (*Jobs).ResumeJob
	for name, tc := range map[string]struct {
		before func(*jobsAt)
		do     func(*Jobs, string, Party, time.Time) (Job, error)
		from   Party
		job    string
		// want is the reason that is kept, or else what the refusal says.
		want, refused string
	}{
		"the user":                   {do: pause, want: "paused by you"},
		"its leader":                 {do: pause, from: lead, want: "paused by its leader"},
		"another agent":              {do: pause, from: server, refused: "only its leader or the user can change it"},
		"another agent resumes":      {before: (*jobsAt).paused, do: resume, from: server, refused: "only its leader or the user can change it"},
		"its leader resumes":         {before: (*jobsAt).paused, do: resume, from: lead},
		"one that is paused":         {before: (*jobsAt).paused, do: pause, from: lead, refused: "is paused already"},
		"one that runs":              {do: resume, refused: "is not paused"},
		"one that is over":           {before: over, do: pause, refused: "is over"},
		"one that there is not":      {do: pause, job: "nope", refused: `no job "nope"`},
		"resumed, but there is none": {do: resume, job: "nope", refused: `no job "nope"`},
	} {
		t.Run(name, func(t *testing.T) {
			js := newJobsAt(t)
			js.applies(export(), lead, true)
			if tc.before != nil {
				tc.before(js)
			}
			before := js.List()[0]
			if tc.job == "" {
				tc.job = "csv-export"
			}
			got, err := tc.do(&js.Jobs, tc.job, tc.from, js.tick())
			switch {
			case tc.refused != "":
				if err == nil || !strings.Contains(err.Error(), tc.refused) {
					t.Errorf("got %v, want %q", err, tc.refused)
				}
				if !js.List()[0].Equal(before) {
					t.Error("it changed all the same")
				}
			case err != nil:
				t.Error(err)
			case got.Why != tc.want || got.Paused() != (tc.want != "") || !got.Since.Equal(js.now):
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestAJobThatIsOverWhilePausedIsToldOfOnceItGoesOn(t *testing.T) {
	t.Parallel()
	js := newJobsAt(t)
	spec := export()
	spec.Check, spec.Tasks = "", spec.Tasks[1:]
	spec.Tasks[0].Check = ""
	api := js.applies(spec, lead, true).Tasks[0]
	js.Begin(api.ID, js.tick())
	js.paused()
	js.says(api.Agent.Pane, "ok")
	if got := js.List()[0]; got.Status() != "done" || !got.Paused() || len(js.Finished(lead.Pane))+len(js.News(lead.Pane)) > 0 {
		t.Errorf("it is %s, and its leader hears of it", got.Status())
	}
	js.idle()
	js.resumed()
	finished := js.Finished(lead.Pane)
	if len(finished) != 1 || !js.ToTell(js.News(lead.Pane), finished) {
		t.Errorf("its leader is to hear of %+v", finished)
	}
}

func TestAPausedJobStaysPausedOverARestart(t *testing.T) {
	t.Parallel()
	js := newJobsAt(t)
	job := js.applies(export(), lead, true)
	js.Begin(js.named("api").ID, js.tick())
	js.end(js.named("api").Agent.Pane, TaskDone, "ok")
	js.Begin(js.named("button").ID, js.tick())
	js.paused()
	js.says(js.named("button").Agent.Pane, "ok")
	js.idle()

	js.Restore(js.List(), js.tick())
	if got, _ := js.Job(job.ID); !got.Paused() || got.Why != "paused by you" || got.Finished() {
		t.Fatalf("got %+v", got)
	}
	js.idle()
	js.resumed()
	// Its check never ran, which is not to say that floe ran none then.
	if c := js.check(); c.Command != "make test" {
		t.Errorf("to check: %+v", c)
	}
}
