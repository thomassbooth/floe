package domain

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

// cutOff is the job of export as floe finds it after a restart, with api at work and button
// waiting for it.
func cutOff(t *testing.T, changes ...func(*Task)) (*jobsAt, Task) {
	t.Helper()
	js, api := working(t, Retry{Set: true})
	for _, change := range changes {
		change(js.at(api.ID))
	}
	js.Restore(js.List(), js.tick())
	return js, js.named("api")
}

func byHand(t *Task) { t.Command = nil }

func recovering(r Recovery) func(*jobsAt) {
	return func(js *jobsAt) {
		t := js.at(js.named("api").ID)
		if t.Recovery = r; r == AgentAnew {
			t.AgentStarted = js.restored.Add(time.Minute)
		}
	}
}

func TestWhatIsDecidedAboutATaskThatARestartCutOff(t *testing.T) {
	t.Parallel()
	atPrompt := AgentView{Exited: true}
	resting := func(r Return) AgentView { return AgentView{State: AgentIdle, Open: true, Return: r} }
	for name, tc := range map[string]struct {
		task   []func(*Task)
		is     func(*jobsAt)
		a      AgentView
		after  time.Duration
		want   ActionKind
		why    string
		lookIn time.Duration
	}{
		"its agent is not back yet":            {a: AgentView{Exited: true, Return: Returning}, after: time.Minute, want: ActLook, lookIn: InterruptedGrace},
		"its agent is back and rests":          {a: resting(Returned), want: ActAgentBack},
		"its agent is back and works":          {a: AgentView{State: AgentWorking, Return: Returned}, want: ActAgentBack},
		"its agent has yet to hear":            {is: recovering(AgentBack), a: resting(Returned), want: ActCarryOn},
		"its agent has yet to say who it is":   {is: recovering(AgentBack), a: resting(Returning), want: ActLook, lookIn: TaskGrace},
		"its agent never says who it is":       {is: recovering(AgentBack), a: resting(Returning), after: TaskGrace, want: ActCarryOn},
		"a draft is in its window":             {is: recovering(AgentBack), a: AgentView{State: AgentIdle, Open: true, Drafted: true, Return: Returned}, want: ActStop, why: unsentText},
		"its agent left again once back":       {is: recovering(AgentBack), a: atPrompt, after: InterruptedGrace, want: ActStop, why: agentExited},
		"its shell has yet to read lines":      {a: atPrompt, want: ActLook, lookIn: shellGrace},
		"no agent, but a command":              {a: atPrompt, after: shellGrace, want: ActStartAgent},
		"its conversation never came back":     {a: AgentView{Exited: true, Return: Returning}, after: InterruptedGrace, want: ActStartAgent},
		"another program runs there":           {a: AgentView{}, want: ActLook, lookIn: TaskGrace},
		"another program goes on there":        {a: AgentView{}, after: InterruptedGrace, want: ActStop, why: notBack},
		"no agent and no command":              {task: []func(*Task){byHand}, a: atPrompt, want: ActStop, why: notBack},
		"another agent, and no command":        {task: []func(*Task){byHand}, a: resting(NotReturning), want: ActStop, why: notItsOwn},
		"another agent, and a command":         {a: resting(NotReturning), want: ActTakeAnew},
		"it was started and has yet to show":   {is: recovering(AgentAnew), a: atPrompt, want: ActLook, lookIn: time.Minute + InterruptedGrace},
		"it was started and never showed":      {is: recovering(AgentAnew), a: atPrompt, after: time.Minute + InterruptedGrace, want: ActStop, why: notStarted},
		"it was started and rests":             {is: recovering(AgentAnew), a: resting(NotReturning), want: ActHandAgain},
		"brought back twice":                   {task: []func(*Task){func(t *Task) { t.Revivals = 2 }}, a: resting(Returned), want: ActAgentBack},
		"brought back too often":               {task: []func(*Task){func(t *Task) { t.Revivals = 3 }}, a: resting(Returned), want: ActStop, why: noFurther},
		"started again too often":              {task: []func(*Task){func(t *Task) { t.Revivals = 3 }}, a: atPrompt, after: shellGrace, want: ActStop, why: noFurther},
		"it cannot be brought back, too often": {task: []func(*Task){byHand, func(t *Task) { t.Revivals = 3 }}, a: atPrompt, want: ActStop, why: notBack},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			js, api := cutOff(t, tc.task...)
			if tc.is != nil {
				tc.is(js)
			}
			tc.a.Since = js.restored
			got := decided(js, Worker, api, tc.a, js.restored.Add(tc.after))
			if len(got) != 1 || got[0].Kind != tc.want {
				t.Fatalf("got %+v", got)
			}
			switch act := got[0]; {
			case tc.want == ActLook:
				if want := js.restored.Add(tc.lookIn); !act.At.Equal(want) {
					t.Errorf("looks after %v, not %v", act.At.Sub(js.restored), tc.lookIn)
				}
			case act.Task != api.ID || act.Why != tc.why:
				t.Errorf("got %+v", act)
			}
		})
	}
}

// Someone may have quit it on purpose.
func TestAnAgentThatExitsWhileFloeRunsIsNotBroughtBack(t *testing.T) {
	t.Parallel()
	js, api := working(t, Retry{Set: true})
	gone := AgentView{Exited: true, AbsentSince: js.now}
	wants(t, decided(js, Worker, api, gone, js.now.Add(TaskGrace)), Action{Kind: ActStop, Task: api.ID, Why: agentExited})
	js.says(api.Agent.Pane, "GET /export")
	js.passes()
	button := js.named("button")
	wants(t, decided(js, NextWorker, button, gone, js.now), Action{Kind: ActStop, Task: button.ID, Why: noAgent})
}

func TestTheAgentOfAWaitingTaskIsStartedOnceItsTurnComes(t *testing.T) {
	t.Parallel()
	js, api := cutOff(t)
	button := js.named("button")
	atPrompt := AgentView{Exited: true}
	late := js.restored.Add(time.Hour)
	wants(t, decided(js, NextWorker, button, atPrompt, late))
	js.end(api.Agent.Pane, TaskDone, "GET /export")
	wants(t, decided(js, NextWorker, button, AgentView{}, late))
	wants(t, decided(js, NextWorker, button, atPrompt, late), Action{Kind: ActStartAgent, Task: button.ID})
	js.Revived(button.ID, ActStartAgent, late)
	wants(t, decided(js, NextWorker, button, atPrompt, late), look(late.Add(InterruptedGrace))...)
	wants(t, decided(js, NextWorker, button, AgentView{State: AgentIdle, Open: true}, late), Action{Kind: ActHand, Task: button.ID})
	msg, ok := js.Message(Action{Kind: ActHand, Task: button.ID})
	if !ok {
		t.Fatal("it has nothing to say")
	}
	// It was out of front as floe came to type, as while a wrapper starts it.
	wants(t, js.Unsaid(msg, NotThere))
	wants(t, decided(js, NextWorker, button, atPrompt, late.Add(InterruptedGrace)), Action{Kind: ActStop, Task: button.ID, Why: notStarted})
	js.Begin(button.ID, late)
	if got := js.named("button"); got.Recovery != NoRecovery || got.Revivals != 0 {
		t.Errorf("once it has its task: %+v", got)
	}

	// One that was seen since the restart has exited while floe ran.
	js, api = cutOff(t)
	js.end(api.Agent.Pane, TaskDone, "GET /export")
	js.AgentSeen(button.Agent.Pane)
	wants(t, decided(js, NextWorker, button, atPrompt, late), Action{Kind: ActStop, Task: button.ID, Why: noAgent})
}

func TestWhatFloeTypesToBringATaskBackIsTypedOnce(t *testing.T) {
	t.Parallel()
	for kind, tc := range map[ActionKind]struct {
		brought ActionKind
		ret     Return
		says    []string
	}{
		ActCarryOn:   {ActAgentBack, Returned, []string{"floe was restarted while you worked", "See how far you got", "floe task done"}},
		ActHandAgain: {ActStartAgent, NotReturning, []string{`Your task "api"`, "build it", "Its work may be in this folder"}},
	} {
		js, api := cutOff(t)
		now := js.tick()
		js.Revived(api.ID, tc.brought, now)
		a := AgentView{State: AgentIdle, Open: true, Return: tc.ret, Since: now}
		got := decided(js, Worker, api, a, now)
		wants(t, got, Action{Kind: kind, Task: api.ID})
		msg, ok := js.Message(got[0])
		if !ok || !js.Stands(msg) || msg.Pane != api.Agent.Pane {
			t.Fatalf("got %+v", msg)
		}
		for _, want := range tc.says {
			if !strings.Contains(msg.Text, want) {
				t.Errorf("it lacks %q:\n%s", want, msg.Text)
			}
		}
		js.Said(msg, now)
		if js.Stands(msg) {
			t.Error("it would be typed twice")
		}
		a.TypedAt = now
		wants(t, decided(js, Worker, api, a, now), look(now.Add(TaskGrace))...)
		// From now on it is an agent like any other.
		gone := AgentView{Exited: true, AbsentSince: now}
		wants(t, decided(js, Worker, api, gone, now.Add(InterruptedGrace)), Action{Kind: ActStop, Task: api.ID, Why: agentExited})
	}
}

func TestATaskGotFurtherOnceATurnOfItsAgentWentWell(t *testing.T) {
	t.Parallel()
	js, api := cutOff(t, func(t *Task) { t.Revivals = 2 })
	now := js.tick()
	js.Revived(api.ID, ActAgentBack, now)
	js.told(Message{Kind: ActCarryOn, task: api})
	a := AgentView{State: AgentIdle, Open: true, Since: now, TypedAt: now, Return: Returned}
	wants(t, decided(js, Worker, api, a, now), look(now.Add(TaskGrace))...)
	a.Turn = TurnView{Heeds: true, Interrupted: true}
	wants(t, decided(js, Worker, api, a, now), look(now.Add(InterruptedGrace))...)
	a.Turn.Interrupted = false
	wants(t, decided(js, Worker, api, a, now), Action{Kind: ActWentWell, Task: api.ID}, look(now.Add(TaskGrace))[0])
	if js.TurnWentWell(api.ID); js.named("api").Revivals != 0 {
		t.Error("it still counts")
	}
}

func TestATaskThatIsBroughtBackTooOftenStopsAndTheUserDecides(t *testing.T) {
	t.Parallel()
	tooOften := func(t *Task) { t.Revivals = 3 }
	const ask = `Whether to give "api" again or to drop it is for the user to decide`
	js, api := cutOff(t, tooOften)
	back := AgentView{State: AgentIdle, Return: Returned}
	act := decided(js, Worker, api, back, js.now)[0]
	js.Stop(act.Task, act.Why, js.tick())
	if j, got := js.List()[0], js.named("api"); j.Paused() || got.State != TaskStopped || got.Report.ForUser() != "floe brought it back 3 times after a restart, and it got no further" {
		t.Fatalf("the job is %s, and the task %s: %s", j.Status(), got.State, got.Report)
	}
	if got := js.named("button"); got.State != TaskWaiting {
		t.Errorf("what comes after it is %s", got.State)
	}
	if news := js.RestartNews(js.Recovered(lead.Pane)); !strings.Contains(news, ask) || strings.Contains(news, "Decide what becomes of") {
		t.Errorf("its leader is told:\n%s", news)
	}
	// Told on its own, and after another restart, it says the same.
	saved := js.List()
	saved[0].Tasks[1].Recovery = NoRecovery // which is not saved
	js.Restore(saved, js.tick())
	news := js.News(lead.Pane)
	if len(news) != 1 || !strings.Contains(js.Tidings(news, nil, nil, js.now), ask) {
		t.Errorf("its leader is told %+v", news)
	}

	// Given again it is brought back as often as any other.
	if again := js.give("api", api.Agent, ""); again.Revivals != 0 {
		t.Errorf("it was brought back %d times already", again.Revivals)
	}

	// One that stopped for another reason is the leader's to give again.
	js, api = cutOff(t, tooOften)
	js.Stop(api.ID, notBack, js.tick())
	if news := js.RestartNews(js.Recovered(lead.Pane)); strings.Contains(news, "for the user") || !strings.Contains(news, "Decide what becomes of what stopped") {
		t.Errorf("its leader is told:\n%s", news)
	}
}

// Only getting further or being given again sets it back.
func TestResumingAJobDoesNotCountAsGettingFurther(t *testing.T) {
	t.Parallel()
	js, _ := working(t, Retry{Set: true})
	js.at(js.named("api").ID).Revivals = 3
	js.paused()
	js.Restore(js.List(), js.tick())
	js.resumed()
	if got := js.named("api").Revivals; got != 3 {
		t.Errorf("it was brought back %d times", got)
	}
}

func TestNothingIsDoneAfterARestartForAJobThatWasPaused(t *testing.T) {
	t.Parallel()
	js, api := working(t, Retry{Set: true})
	js.paused()
	js.Restore(js.List(), js.tick())
	js.idle()
	if len(js.LostLeaders()) > 0 {
		t.Error("its leader is sought")
	}
	// Once it goes on, its agent has as long to come back as after the restart.
	js.now = js.now.Add(time.Hour)
	js.resumed()
	wants(t, decided(js, Worker, api, AgentView{Exited: true, Return: Returning}, js.now), look(js.now.Add(InterruptedGrace))...)
}

func TestAStuckTaskGoesOnAfterARestartOnlyWithItsOwnAgent(t *testing.T) {
	t.Parallel()
	js, api := working(t, Retry{})
	js.end(api.Agent.Pane, TaskStuck, "which format?")
	js.Restore(js.List(), js.tick())
	works := AgentView{State: AgentWorking, Rested: true}
	wants(t, decided(js, StuckWorker, api, works, js.now))
	works.Return = Returned
	wants(t, decided(js, StuckWorker, api, works, js.now), Action{Kind: ActResume, Task: api.ID})
}

func TestALeaderIsToldOnceWhatFloeDidAfterARestart(t *testing.T) {
	t.Parallel()
	js := newJobsAt(t)
	worker := func(pane PaneID) Party {
		return Party{Pane: pane, Name: heard.Outside("w"), Session: "work", Window: WindowID(pane)}
	}
	task := func(id TaskID, name string) Task {
		return Task{ID: id, Name: name, State: TaskWorking, Begun: taskT0, Agent: worker(PaneID(id))}
	}
	js.Restore([]Job{{ID: 1, Name: "x", Goal: "y", Leader: lead, Tasks: []Task{task(11, "back"), task(12, "anew"), task(13, "gone")}}}, js.tick())
	nobody := func(PaneID) bool { return false }
	js.Revived(11, ActAgentBack, js.now)
	js.Stop(13, notBack, js.now)
	if got := js.ToSpeakTo(nobody); len(got) != 0 || len(js.News(lead.Pane)) != 0 {
		t.Fatalf("it is told before all is known: %+v", got)
	}
	js.Revived(12, ActStartAgent, js.now)
	if got := js.ToSpeakTo(nobody); !slices.Equal(got, []Matter{{Role: Leader, Pane: lead.Pane}}) {
		t.Fatalf("to speak to: %+v", got)
	}
	cut := js.Recovered(lead.Pane)
	news := js.RestartNews(cut)
	for _, want := range []string{`Of the job "x"`, `"back" carries on`, `"anew" begins again`, `"gone" stopped`, notBack} {
		if !strings.Contains(news, want) {
			t.Errorf("it is not told %q:\n%s", want, news)
		}
	}
	js.HeardOfRestart(cut)
	if got := js.ToSpeakTo(nobody); len(got)+len(js.News(lead.Pane))+len(js.Recovered(lead.Pane)) != 0 {
		t.Errorf("it is told again: %+v", got)
	}
}

func TestAJobWhoseLeaderDoesNotComeBackGoesOnWithoutIt(t *testing.T) {
	t.Parallel()
	js, _ := cutOff(t)
	want := []Matter{{Role: LostLeader, Pane: lead.Pane}}
	if got := js.LostLeaders(); !slices.Equal(got, want) {
		t.Fatalf("got %+v", got)
	}
	m := want[0]
	wants(t, js.Decide(m, AgentView{Exited: true}, js.restored), look(js.restored.Add(InterruptedGrace))...)
	wants(t, js.Decide(m, AgentView{State: AgentWorking}, js.restored), Action{Kind: ActLeaderBack, Pane: lead.Pane})
	wants(t, js.Decide(m, AgentView{Exited: true}, js.restored.Add(InterruptedGrace)), Action{Kind: ActLoseLeader, Pane: lead.Pane})
	js.LeaderSought(lead.Pane, false)
	if j := js.List()[0]; !j.Orphaned() || j.Status() != "working" || len(js.LostLeaders()) != 0 {
		t.Errorf("got %+v", j)
	}

	js, _ = cutOff(t)
	js.LeaderSought(lead.Pane, true)
	if js.List()[0].Orphaned() || len(js.LostLeaders()) != 0 {
		t.Error("it lost a leader that is back")
	}
}

func TestHowAnAgentIsStartedAgain(t *testing.T) {
	t.Parallel()
	for want, task := range map[string]Task{
		"codex --full":                          {Command: []string{"codex", "--full"}},
		"cd '/my src' && /bin/codex 'it'\\''s'": {Command: []string{"codex", "it's"}, CommandArgs: []string{"/bin/codex", "it's"}, Dir: "/my src"},
	} {
		if got := task.startLine(); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestAnAgentThatExitsBeforeItsPausedJobGoesOnIsNotStartedAgain(t *testing.T) {
	t.Parallel()
	for _, seen := range []bool{true, false} {
		js, api := working(t, Retry{Set: true})
		js.paused()
		js.Restore(js.List(), js.tick())
		if seen {
			js.AgentSeen(api.Agent.Pane)
		}
		js.idle()
		js.resumed()
		gone, late := AgentView{Exited: true, Return: Returning, AbsentSince: js.restored}, js.now.Add(InterruptedGrace)
		if !seen {
			wants(t, decided(js, Worker, api, gone, late), Action{Kind: ActStartAgent, Task: api.ID})
			continue
		}
		wants(t, decided(js, Worker, api, gone, js.now), look(js.now.Add(TaskGrace))...)
		wants(t, decided(js, Worker, api, gone, late), Action{Kind: ActStop, Task: api.ID, Why: agentExited})
		// One that is still there goes on as after any restart.
		wants(t, decided(js, Worker, api, AgentView{State: AgentIdle, Return: Returned}, js.now), Action{Kind: ActAgentBack, Task: api.ID})
		wants(t, decided(js, Worker, api, AgentView{State: AgentIdle}, js.now), Action{Kind: ActTakeAnew, Task: api.ID})
	}
}

func TestEachRestartThatGetsATaskNoFurtherCounts(t *testing.T) {
	t.Parallel()
	js, api := cutOff(t)
	back := AgentView{State: AgentIdle, Open: true, Return: Returned}
	for range maxRevivals {
		wants(t, decided(js, Worker, api, back, js.now), Action{Kind: ActAgentBack, Task: api.ID})
		js.Revived(api.ID, ActAgentBack, js.tick())
		// The next one cuts it off before its agent got any further.
		js.Restore(js.List(), js.now.Add(time.Minute))
		js.tick()
	}
	wants(t, decided(js, Worker, api, back, js.now), Action{Kind: ActStop, Task: api.ID, Why: noFurther})
}
