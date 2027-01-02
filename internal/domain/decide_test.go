package domain

import (
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

// decided says what the job is to do about the agent of a task, each action in short.
func decided(js *jobsAt, role Role, t Task, a AgentView, now time.Time) []Action {
	js.t.Helper()
	m := Matter{Role: role, Pane: t.Agent.Pane, Task: t.ID}
	if role == NextWorker || role == Leader {
		m.Task = 0
	}
	before := js.named(t.Name)
	got := js.Decide(m, a, now)
	if !slices.Equal(got, js.Decide(m, a, now)) || js.named(t.Name).State != before.State {
		js.t.Error("deciding changed something")
	}
	return got
}

func wants(t *testing.T, got []Action, want ...Action) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestWhatIsDecidedAboutAnAgentAtWork(t *testing.T) {
	t.Parallel()
	at := func(d time.Duration) time.Time { return taskT0.Add(time.Hour + d) }
	resting := AgentView{State: AgentIdle, Since: at(0), Open: true}
	type change = func(*jobsAt, *AgentView)
	reminded := func(js *jobsAt, _ *AgentView) { js.Remind(js.named("api").ID) }
	untold := func(js *jobsAt, _ *AgentView) {
		js.says(js.named("api").Agent.Pane, "GET /export")
		js.checked(red)
	}
	failed := func(heeds, counted bool) change {
		return func(_ *jobsAt, a *AgentView) {
			a.Turn = TurnView{Heeds: heeds, Failed: true, Failure: TurnFailure{Why: heard.Outside("overloaded"), Kind: FailurePassing, At: at(0), Counted: counted}}
		}
	}
	// retrying has the task be tried again half a minute after the agent came to rest.
	retrying := func(since SinceFailure) change {
		return func(js *jobsAt, a *AgentView) {
			js.TurnFailed(js.named("api").ID, TurnFailure{Why: heard.Outside("overloaded"), Kind: FailurePassing, At: at(0)}, 0, at(0))
			a.Turn.SinceFailure = since
		}
	}
	absent := func(js *jobsAt, a *AgentView) { *a = AgentView{AbsentSince: at(0)} }
	for name, tc := range map[string]struct {
		changes []change
		after   time.Duration
		want    []Action
	}{
		"at work":         {[]change{func(_ *jobsAt, a *AgentView) { a.State = AgentWorking }}, time.Hour, nil},
		"asks":            {[]change{func(_ *jobsAt, a *AgentView) { a.State = AgentBlocked }}, time.Hour, nil},
		"window closed":   {[]change{func(_ *jobsAt, a *AgentView) { *a = AgentView{Closed: true} }}, time.Hour, nil},
		"just rests":      {nil, time.Second, []Action{{Kind: ActLook, At: at(TaskGrace)}}},
		"rests":           {nil, TaskGrace, []Action{{Kind: ActRemind}}},
		"is typed to now": {[]change{func(_ *jobsAt, a *AgentView) { a.Typing, a.Open = true, false }}, time.Hour, nil},
		"was just typed to": {[]change{func(_ *jobsAt, a *AgentView) { a.TypedAt = at(time.Second) }}, TaskGrace, []Action{
			{Kind: ActLook, At: at(time.Second + TaskGrace)},
		}},
		"someone types there": {[]change{func(_ *jobsAt, a *AgentView) { a.OpenFrom = at(time.Minute) }}, TaskGrace, []Action{
			{Kind: ActLook, At: at(time.Minute)},
		}},
		"a draft is there":          {[]change{func(_ *jobsAt, a *AgentView) { a.Drafted = true }}, TaskGrace, []Action{{Kind: ActStop, Why: unsentText}}},
		"rests once more":           {[]change{reminded}, TaskGrace, []Action{{Kind: ActStop, Why: silentAgent}}},
		"rests until its tests end": {[]change{reminded, func(_ *jobsAt, a *AgentView) { a.Waits = true }}, time.Hour, nil},
		"was just interrupted": {[]change{func(_ *jobsAt, a *AgentView) { a.Turn = TurnView{Heeds: true, Interrupted: true} }}, TaskGrace, []Action{
			{Kind: ActLook, At: at(InterruptedGrace)},
		}},
		"was interrupted": {[]change{func(_ *jobsAt, a *AgentView) { a.Turn = TurnView{Heeds: true, Interrupted: true} }}, InterruptedGrace, []Action{
			{Kind: ActStop, Why: wasStopped},
		}},
		"was interrupted before floe typed": {[]change{func(_ *jobsAt, a *AgentView) { a.Turn.Interrupted = true }}, TaskGrace, []Action{{Kind: ActRemind}}},

		"just gone": {[]change{absent}, time.Second, []Action{{Kind: ActLook, At: at(TaskGrace)}}},
		"gone":      {[]change{absent}, TaskGrace, []Action{{Kind: ActStop, Why: agentExited}}},
		"gone since a restart": {[]change{absent, func(js *jobsAt, _ *AgentView) { js.restored = at(0) }}, TaskGrace, []Action{
			{Kind: ActLook, At: at(InterruptedGrace)},
		}},

		"its turn failed": {[]change{failed(true, false)}, 0, []Action{
			{Kind: ActTurnFailed, Failure: TurnFailure{Why: heard.Outside("overloaded"), Kind: FailurePassing, At: at(0)}},
		}},
		"its turn failed before floe typed": {[]change{failed(false, false)}, TaskGrace, []Action{{Kind: ActRemind}}},
		"its turn failed as was counted":    {[]change{failed(true, true)}, TaskGrace, []Action{{Kind: ActRemind}}},
		"its check failed":                  {[]change{untold}, 0, []Action{{Kind: ActSetback}}},
		"its check and its turn failed": {[]change{untold, failed(true, true)}, 0, []Action{
			{Kind: ActTurnFailed, Failure: TurnFailure{Why: heard.Outside("overloaded"), Kind: FailurePassing, At: at(0), Counted: true}},
		}},

		"waits to be tried again": {[]change{retrying(StillFailed)}, 10 * time.Second, []Action{{Kind: ActLook, At: at(firstRetryWait)}}},
		"is tried again":          {[]change{retrying(StillFailed)}, firstRetryWait, []Action{{Kind: ActGoOn}}},
		"is not tried again over a draft": {[]change{retrying(StillFailed), func(_ *jobsAt, a *AgentView) { a.Drafted = true }}, firstRetryWait, []Action{
			{Kind: ActStop, Why: unsentText},
		}},
		"another took its place":      {[]change{retrying(Replaced)}, 0, []Action{{Kind: ActStop, Why: otherAgent}}},
		"went on by itself":           {[]change{retrying(WentOnAlone), func(_ *jobsAt, a *AgentView) { a.State = AgentWorking }}, 0, []Action{{Kind: ActWentOn}}},
		"went on as someone wrote":    {[]change{retrying(WentOnAsked), func(_ *jobsAt, a *AgentView) { a.State = AgentWorking }}, 0, []Action{{Kind: ActCallOff}}},
		"went on, and rests since":    {[]change{retrying(WentOnAlone)}, TaskGrace, []Action{{Kind: ActWentOn}, {Kind: ActWentWell}, {Kind: ActRemind}}},
		"went on, and just rests now": {[]change{retrying(WentOnAsked)}, 0, []Action{{Kind: ActCallOff}, {Kind: ActWentWell}, {Kind: ActLook, At: at(TaskGrace)}}},
	} {
		t.Run(name, func(t *testing.T) {
			js, api := working(t, Retry{Set: true, Times: 5})
			a := resting
			for _, change := range tc.changes {
				change(js, &a)
			}
			for i := range tc.want {
				if tc.want[i].Kind != ActLook {
					tc.want[i].Task = api.ID
				}
			}
			wants(t, decided(js, Worker, api, a, at(tc.after)), tc.want...)
		})
	}
}

func TestAStuckTaskGoesOnOnceItsAgentRestedAndWorks(t *testing.T) {
	t.Parallel()
	js, api := working(t, Retry{})
	js.end(api.Agent.Pane, TaskStuck, "which format?")
	for name, tc := range map[string]struct {
		a    AgentView
		want []Action
	}{
		"in the turn that said so": {AgentView{State: AgentWorking}, nil},
		"rests":                    {AgentView{State: AgentIdle, Rested: true, Open: true}, nil},
		"works again":              {AgentView{State: AgentWorking, Rested: true}, []Action{{Kind: ActResume, Task: api.ID}}},
		"floe types to it":         {AgentView{State: AgentWorking, Rested: true, Typing: true}, nil},
	} {
		t.Run(name, func(t *testing.T) { wants(t, decided(js, StuckWorker, api, tc.a, js.now), tc.want...) })
	}
}

func TestWhenAnAgentIsHandedItsNextTask(t *testing.T) {
	t.Parallel()
	js := newJobsAt(t)
	api := js.give("api", server, "")
	later := js.now.Add(time.Minute)
	for name, tc := range map[string]struct {
		a    AgentView
		want []Action
	}{
		"free":          {AgentView{State: AgentIdle, Open: true}, []Action{{Kind: ActHand, Task: api.ID}}},
		"at work":       {AgentView{State: AgentWorking}, nil},
		"not yet":       {AgentView{State: AgentIdle, Open: true, OpenFrom: later}, []Action{{Kind: ActLook, At: later}}},
		"none shows":    {AgentView{}, nil},
		"none runs":     {AgentView{Exited: true}, []Action{{Kind: ActStop, Task: api.ID, Why: noAgent}}},
		"window closed": {AgentView{Closed: true}, nil},
	} {
		t.Run(name, func(t *testing.T) { wants(t, decided(js, NextWorker, api, tc.a, js.now), tc.want...) })
	}
	js.Begin(api.ID, js.tick())
	wants(t, decided(js, NextWorker, api, AgentView{State: AgentIdle, Open: true}, js.now))
}

func TestWhatIsDecidedAboutAReviewer(t *testing.T) {
	t.Parallel()
	critic := Party{Pane: 30, Name: heard.Outside("critic"), Session: "work", Window: 30}
	told := func(r *ReviewRound) { r.Told = true }
	resting := AgentView{State: AgentIdle, Open: true}
	for name, tc := range map[string]struct {
		round func(*ReviewRound)
		a     AgentView
		after time.Duration
		// want is what comes after looking again once the review has to have ended.
		want []Action
	}{
		"has yet to show":  {nil, AgentView{}, 0, []Action{{Kind: ActLook, At: taskT0.Add(reviewerGrace)}}},
		"never showed":     {nil, AgentView{}, reviewerGrace, []Action{{Kind: ActLoseReviewer, Why: noReviewer}}},
		"reads keys":       {nil, resting, 0, []Action{{Kind: ActBriefReviewer}}},
		"reads":            {told, AgentView{State: AgentWorking}, time.Minute, nil},
		"just rests":       {told, resting, 0, []Action{{Kind: ActLook, At: taskT0.Add(TaskGrace)}}},
		"rests":            {told, resting, TaskGrace, []Action{{Kind: ActRemindReviewer}}},
		"someone types":    {told, AgentView{State: AgentIdle, Open: true, OpenFrom: taskT0.Add(time.Minute)}, TaskGrace, []Action{{Kind: ActLook, At: taskT0.Add(time.Minute)}}},
		"has yet to hear":  {func(r *ReviewRound) { r.Told, r.Unheard = true, "it passed" }, resting, TaskGrace, []Action{{Kind: ActNoteReviewer}}},
		"rests once more":  {func(r *ReviewRound) { r.Told, r.Reminded = true, true }, resting, TaskGrace, []Action{{Kind: ActLoseReviewer, Why: reviewerQuiet, Again: true}}},
		"whose turn fails": {told, AgentView{State: AgentIdle, Open: true, Turn: TurnView{Failed: true}}, 0, []Action{{Kind: ActLoseReviewer, Why: reviewerFails, Again: true}}},
	} {
		t.Run(name, func(t *testing.T) {
			js, api := reviewing(t)
			js.opened("c0ffee", critic)
			round := &js.at(api.ID).Round
			round.Since, tc.a.Since = taskT0, taskT0
			if tc.round != nil {
				tc.round(round)
			}
			for i := range tc.want {
				if tc.want[i].Kind != ActLook {
					tc.want[i].Task = api.ID
				}
			}
			want := append(look(taskT0.Add(MaxReviewTime)), tc.want...)
			wants(t, decided(js, Reviewer, api, tc.a, taskT0.Add(tc.after)), want...)
		})
	}
	js, api := reviewing(t)
	js.opened("c0ffee", critic)
	js.at(api.ID).Round.Since = taskT0
	wants(t, decided(js, Reviewer, api, resting, taskT0.Add(MaxReviewTime)),
		Action{Kind: ActLoseReviewer, Task: api.ID, Why: "its reviewer did not end within " + Took(MaxReviewTime)})
}

func TestAnAgentThatLeadsAndWorksGetsFirstWhatIsAboutTheOlderTask(t *testing.T) {
	t.Parallel()
	js := newJobsAt(t)
	nobody := func(PaneID) bool { return false }
	js.give("api", server, "")
	if _, err := js.Give(Task{Name: "own", Prompt: "do own", Agent: lead}, Party{}, nil, js.tick()); err != nil {
		t.Fatal(err)
	}
	api, own := Matter{Role: NextWorker, Pane: server.Pane}, Matter{Role: NextWorker, Pane: lead.Pane}
	if got := js.ToSpeakTo(nobody); !slices.Equal(got, []Matter{api, own}) {
		t.Errorf("got %+v", got)
	}
	js.Begin(js.named("api").ID, js.tick())
	js.end(server.Pane, TaskDone, "GET /x")
	if got := js.ToSpeakTo(nobody); !slices.Equal(got, []Matter{{Role: Leader, Pane: lead.Pane}, own}) {
		t.Errorf("got %+v", got)
	}
	js.HeardOf(js.News(lead.Pane), nil)
	if got := js.ToSpeakTo(func(pane PaneID) bool { return pane == lead.Pane }); !slices.Equal(got, []Matter{own, {Role: Leader, Pane: lead.Pane}}) {
		t.Errorf("a leader that is asked something is not told: %+v", got)
	}
}

func TestNothingIsLeftToDoOnceItIsDone(t *testing.T) {
	t.Parallel()
	js, api := working(t, Retry{Set: true, Times: 5})
	m := Matter{Role: Worker, Pane: api.Agent.Pane, Task: api.ID}
	now := js.tick()
	a := AgentView{State: AgentIdle, Since: now.Add(-TaskGrace), Open: true}
	remind := js.Decide(m, a, now)
	msg, ok := js.Message(remind[0])
	if !ok || msg.Pane != api.Agent.Pane || msg.Text != js.Reminder(api) || !js.Stands(msg) {
		t.Fatalf("got %+v", msg)
	}
	js.Said(msg, now)
	if js.Stands(msg) {
		t.Error("it would be reminded twice")
	}
	a.TypedAt = now
	wants(t, js.Decide(m, a, now), look(now.Add(TaskGrace))...)

	// What another agent in its place does not hear, it is not to blame for.
	js, api = working(t, Retry{})
	msg, _ = js.Message(Action{Kind: ActRemind, Task: api.ID})
	wants(t, js.Unsaid(msg, NotNow))
	wants(t, js.Unsaid(msg, NotTheSame), Action{Kind: ActStop, Task: api.ID, Why: otherAgent})
	js.Stop(api.ID, "it was dropped", js.tick())
	wants(t, js.Unsaid(msg, NotTheSame))
}

func TestHowATaskShows(t *testing.T) {
	t.Parallel()
	asks, asksLeader := Agent{Kind: "k", State: AgentBlocked}, Agent{Kind: "k", State: AgentBlocked, AsksLeader: true}
	quiet := Agent{Kind: "k", State: AgentQuiet}
	for name, tc := range map[string]struct {
		state TaskState
		// busy is set if the agent works on another task.
		busy bool
		a    Agent
		want string
	}{
		"works and asks the user":        {TaskWorking, false, asks, "needs you"},
		"works and asks its leader":      {TaskWorking, false, asksLeader, "asks leader"},
		"works and is quiet":             {TaskWorking, false, quiet, "quiet"},
		"works":                          {TaskWorking, false, Agent{Kind: "k", State: AgentWorking}, "working"},
		"works in a window that closed":  {TaskWorking, false, Agent{}, "working"},
		"waits for one that asks":        {TaskWaiting, false, asks, "needs you"},
		"waits for one that asks leader": {TaskWaiting, false, asksLeader, "asks leader"},
		"waits for one that is quiet":    {TaskWaiting, false, quiet, "quiet"},
		"waits for one asked of another": {TaskWaiting, true, asks, "waiting"},
		"waits for one quiet at another": {TaskWaiting, true, quiet, "waiting"},
		"is checked":                     {TaskChecking, false, asks, "checking"},
		"is reviewed":                    {TaskReviewing, false, quiet, "reviewing"},
		"is stuck":                       {TaskStuck, false, asks, "stuck"},
		"is done":                        {TaskDone, false, asks, "done"},
	} {
		js := newJobsAt(t)
		if tc.busy {
			js.Begin(js.give("other", server, "").ID, js.tick())
		}
		// What was worked out before does not stay.
		task := Task{Agent: server, State: tc.state, NeedsYou: true, AsksLeader: true, Quiet: true}
		got := js.Shown(task, tc.a)
		if got.Status() != tc.want {
			t.Errorf("one that %s shows as %q, want %q", name, got.Status(), tc.want)
		}
		if set := got.NeedsYou || got.AsksLeader || got.Quiet; set != (tc.want != tc.state.String()) {
			t.Errorf("one that %s: got %+v", name, got)
		}
	}
}

func TestWhoeverIsShownAReportHasHeardOnlyAsTheLeader(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		to    PaneID
		state TaskState
		heard bool
		// task and job are whether hearing of either is new.
		task, job bool
	}{
		"its leader":                    {lead.Pane, TaskDone, false, true, true},
		"its leader, that it is stuck":  {lead.Pane, TaskStuck, false, true, true},
		"its leader, before it ends":    {lead.Pane, TaskWorking, false, false, true},
		"its leader, who heard already": {lead.Pane, TaskDone, true, false, true},
		"another agent":                 {css.Pane, TaskDone, false, false, false},
		"the user":                      {0, TaskDone, false, false, false},
	} {
		begin := func() (*jobsAt, Job) {
			js := newJobsAt(t)
			js.jobs = []*Job{{ID: 1, Name: "x", Leader: lead, Tasks: []Task{{ID: 1, Name: "api", Job: 1, Agent: server, State: tc.state, Since: taskT0, Heard: tc.heard}}}}
			return js, js.List()[0]
		}
		js, j := begin()
		if got := js.Reported(j.Tasks[0], tc.to); got != tc.task || js.named("api").Heard != (tc.heard || tc.task) {
			t.Errorf("%s, of the task: %v, and it is %+v", name, got, js.named("api"))
		}
		js, j = begin()
		if got := js.ReportedAll(j, tc.to); got != tc.job || js.named("api").Heard != (tc.heard || tc.task) {
			t.Errorf("%s, of the job: %v, and its task is %+v", name, got, js.named("api"))
		}
		if told := js.List()[0].Told; told != (tc.job && j.Over()) {
			t.Errorf("%s: the job is told: %v", name, told)
		}
	}
	// A job whose leader's window has closed is led from no pane, as the user asks from none.
	js := newJobsAt(t)
	gone := Party{Name: heard.Outside("export"), Session: "work", Window: 1}
	js.jobs = []*Job{{ID: 1, Leader: gone, Tasks: []Task{{ID: 1, Job: 1, State: TaskDone}}}}
	if j := js.List()[0]; js.Reported(j.Tasks[0], 0) || js.ReportedAll(j, 0) {
		t.Error("the user passed for a leader that is gone")
	}
}
