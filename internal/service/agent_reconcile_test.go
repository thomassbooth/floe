package service

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
	"github.com/thomassbooth/floe/internal/queue"
)

// reconciled is the loop on its own, with an agent in pane 1.
type reconciled struct {
	t     *testing.T
	clock *clock
	life  *lifeService
	loop  *reconcileService
}

func startReconciled(t *testing.T) *reconciled {
	clk := &clock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	life := newLifeService(nil, clk.Now)
	return &reconciled{t: t, clock: clk, life: life, loop: newReconcileService(life, newPlaceService().lost, clk.Now, clk.After)}
}

// pass lets time go by in steps, as the actor would.
func (r *reconciled) pass(d time.Duration) {
	const step = 100 * time.Millisecond
	for ; d > 0; d -= step {
		r.clock.advance(step)
		select {
		case <-r.loop.due():
			r.loop.tick()
		default:
		}
		r.loop.check()
	}
}

func (r *reconciled) hear(who observed.Origin, turn string, what ...observed.Claim) {
	for _, w := range what {
		r.clock.advance(time.Millisecond)
		r.life.observe([]observed.Observation{{Who: who, Turn: turn, At: r.clock.Now(), What: w}})
		r.loop.check()
	}
}

func (r *reconciled) see(st domain.AgentState, sure bool) {
	r.loop.sighted(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: st, Sure: sure})
	r.loop.check()
}

// agentView is what the agents in a pane come to.
type agentView struct {
	state     domain.AgentState
	subagents int
}

func robot(pid int) observed.Origin {
	return observed.Origin{Harness: "claude", Window: "1", Process: observed.Process{PID: pid, Started: 1}}
}

func (r *reconciled) view() agentView {
	var v agentView
	for _, lead := range r.life.life.In("1") {
		v.state = max(v.state, shownAs[r.life.life.TeamStatus(lead).State])
		v.subagents += len(r.life.life.Children(lead))
	}
	return v
}

func (r *reconciled) want(when string, st domain.AgentState, subagents int) {
	r.t.Helper()
	if got, want := r.view(), (agentView{state: st, subagents: subagents}); got != want {
		r.t.Fatalf("%s: got %v, want %v", when, got, want)
	}
}

const long = 2*screenGrace + time.Second

func TestAnAnswerNoOneReportsShowsOnTheScreen(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	a := robot(10)
	r.hear(a, "t1", observed.Began{}, observed.PromptTaken{}, observed.ToolBegan{Call: "build"}, observed.Asked{Kind: agent.Permission, Call: "build"})
	r.see(domain.AgentBlocked, true)
	r.pass(time.Minute)
	r.want("while it asks", domain.AgentBlocked, 0)
	r.see(domain.AgentWorking, true)
	r.want("while the call it may make goes on", domain.AgentWorking, 0)
}

// The screen had moved on before the news that it asks came, so no change of
// the screen was left to tell of it.
func TestNewsThatComesAfterTheScreenMovedOnIsPutRight(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	a := robot(10)
	r.hear(a, "t1", observed.Began{}, observed.PromptTaken{})
	r.see(domain.AgentBlocked, true)
	r.see(domain.AgentWorking, true)
	r.hear(a, "t1", observed.Asked{Kind: agent.Permission})
	r.want("at first", domain.AgentBlocked, 0)
	r.pass(long)
	r.want("in the end", domain.AgentWorking, 0)
}

func TestATurnCutShortWithoutAWordEndsEvenIfItAsked(t *testing.T) {
	t.Parallel()
	for _, asked := range []bool{false, true} {
		r := startReconciled(t)
		a := robot(10)
		r.hear(a, "t1", observed.Began{}, observed.PromptTaken{})
		waited, background := a, observed.Details{Background: true}
		waited.Child = "waited for"
		r.hear(waited, "", observed.Began{})
		r.hear(a, "t1", observed.ChildDescribed{Child: "background", Details: background})
		goesOn := a
		goesOn.Child = "background"
		r.hear(goesOn, "", observed.Began{})
		if asked {
			r.hear(a, "t1", observed.Asked{Kind: agent.Permission})
		}
		r.see(domain.AgentIdle, true)
		r.pass(long)
		// Only the child in the background goes on.
		r.want("after escape", domain.AgentWorking, 1)
		r.hear(goesOn, "", observed.Ended{Reason: agent.Finished})
		r.want("once that is done", domain.AgentIdle, 0)
	}
}

func TestWhatOnlyTheScreenShowsIsTakenIn(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	a := robot(10)
	r.hear(a, "", observed.Began{})
	r.see(domain.AgentBlocked, true)
	r.pass(long)
	r.want("a dialog between turns", domain.AgentBlocked, 0)
	r.see(domain.AgentWorking, true)
	r.pass(long)
	r.want("work without a prompt", domain.AgentWorking, 0)
	r.hear(a, "t1", observed.ToolBegan{Call: "x"}, observed.TurnEnded{How: agent.Completed})
	r.want("its end is reported", domain.AgentIdle, 0)
}

func TestTheScreenMustBeSureAndHaveHadTime(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	a := robot(10)
	r.hear(a, "t1", observed.Began{}, observed.PromptTaken{})
	r.see(domain.AgentIdle, false)
	r.pass(time.Minute)
	r.want("a guess", domain.AgentWorking, 0)

	r.see(domain.AgentIdle, true)
	r.pass(screenGrace / 2)
	r.want("too soon", domain.AgentWorking, 0)
	r.see(domain.AgentWorking, true)
	r.pass(time.Minute)
	r.want("a flicker", domain.AgentWorking, 0)

	// It keeps reporting that it works, so an idle look is wrong.
	r.see(domain.AgentIdle, true)
	for range 20 {
		r.hear(a, "t1", observed.ToolBegan{Call: "x"}, observed.ToolEnded{Call: "x"})
		r.pass(screenGrace / 2)
		r.want("busy by its own word", domain.AgentWorking, 0)
	}
}

// The first of two dialogs is answered, and the screen is yet to show the next.
func TestAQuestionJustAskedIsNotTakenForAnswered(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	a := robot(10)
	r.hear(a, "t1", observed.Began{}, observed.PromptTaken{}, observed.Asked{Kind: agent.Permission, Text: "one"})
	r.see(domain.AgentWorking, true)
	r.pass(screenGrace - 200*time.Millisecond)
	r.hear(a, "t1", observed.Asked{Kind: agent.Permission, Text: "two"})
	r.pass(500 * time.Millisecond)
	r.want("the second is new", domain.AgentBlocked, 0)
	r.see(domain.AgentBlocked, true)
	r.pass(time.Minute)
	r.want("the second waits", domain.AgentBlocked, 0)
}

// Whatever came before, in whatever order, a screen that stays as it is has
// the last word.
func TestTheTwoAlwaysAgreeInTheEnd(t *testing.T) {
	t.Parallel()
	states := []domain.AgentState{domain.AgentIdle, domain.AgentWorking, domain.AgentBlocked}
	for seed := range uint64(2000) {
		rng := rand.New(rand.NewPCG(seed, 1))
		r := startReconciled(t)
		a := robot(10)
		r.hear(a, "", observed.Began{})
		for range 30 {
			turn := []string{"", "t1", "t2"}[rng.IntN(3)]
			claims := []observed.Claim{
				observed.PromptTaken{}, observed.TurnEnded{How: agent.Completed}, observed.ToolBegan{Call: "x", Mark: "m"},
				observed.ToolEnded{Call: "x"}, observed.Asked{Kind: agent.Permission, Mark: "m"}, observed.StillWaits{Kind: agent.Input},
				observed.Settled{}, observed.NobodyWaits{}, observed.NowIs{Status: agent.StatusIdle},
				observed.NowIs{Status: agent.StatusWorking}, observed.NowIs{Status: agent.StatusNeedsInput, Text: "Which?"},
			}
			r.hear(a, turn, claims[rng.IntN(len(claims))])
			r.see(states[rng.IntN(3)], rng.IntN(4) > 0)
			r.pass(time.Duration(rng.IntN(15)) * 200 * time.Millisecond)
		}
		last := states[rng.IntN(3)]
		r.see(last, true)
		r.pass(2 * long)
		if got := r.view().state; got != last {
			t.Fatalf("seed %d: the screen says %v, but its lifecycle %v", seed, last, got)
		}
		if len(r.loop.apart) > 0 || r.loop.timer != nil {
			t.Fatalf("seed %d: still at it once they agree", seed)
		}
	}
}

// An agent without hooks is as its screen is, at once and even where that is
// only a guess, as there is nothing else to go by.
func TestAnAgentNobodyReportsOnIsAsItsScreenIs(t *testing.T) {
	t.Parallel()
	states := []domain.AgentState{domain.AgentNone, domain.AgentIdle, domain.AgentWorking, domain.AgentBlocked}
	for seed := range uint64(500) {
		rng := rand.New(rand.NewPCG(seed, 2))
		r := startReconciled(t)
		var before screenSight
		for range 30 {
			r.clock.advance(time.Millisecond)
			st := states[rng.IntN(len(states))]
			kind := []string{"codex", "gemini"}[rng.IntN(2)]
			r.loop.sighted(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: kind, Agent: st, Sure: rng.IntN(2) > 0})
			r.loop.check()
			if before.harness == kind && before.state == domain.AgentIdle && st == domain.AgentWorking {
				r.want("maybe a blink", domain.AgentIdle, 0)
				r.pass(blinkGrace)
			}
			before = screenSight{harness: kind, state: st}
			r.want("seen", st, 0)
			if leads := r.life.life.In("1"); st != domain.AgentNone && (len(leads) != 1 || r.life.life.Harness(leads[0]) != kind) {
				t.Fatalf("seed %d: %d agents for the one %s", seed, len(leads), kind)
			}
		}
		if r.loop.timer != nil {
			t.Fatalf("seed %d: still at it", seed)
		}
	}
}

func TestWorkThatOnlyFlashesOnAScreenIsNone(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	r.see(domain.AgentIdle, false)
	r.see(domain.AgentWorking, true)
	r.pass(blinkGrace / 3)
	r.want("for an instant", domain.AgentIdle, 0)
	r.see(domain.AgentIdle, true)
	r.pass(time.Minute)
	r.want("at rest all along", domain.AgentIdle, 0)
	r.see(domain.AgentWorking, true)
	r.pass(blinkGrace)
	r.want("at work", domain.AgentWorking, 0)
	r.see(domain.AgentIdle, true)
	r.want("done", domain.AgentIdle, 0)
}

func TestAnAgentSeenBeforeItsFirstReportStaysTheSame(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	r.see(domain.AgentWorking, true)
	r.want("seen", domain.AgentWorking, 0)
	r.hear(robot(10), "t1", observed.PromptTaken{}, observed.ToolBegan{Call: "x"})
	if n := len(r.life.life.Agents()); n != 1 {
		t.Fatalf("%d agents, want the one", n)
	}
	// From here on its reports count for more than a passing look.
	r.see(domain.AgentIdle, true)
	r.want("a look", domain.AgentWorking, 0)
	r.pass(long)
	r.want("a lasting one", domain.AgentIdle, 0)
}

// The screen shows an agent for a moment after its last word.
func TestAnAgentThatSaidGoodbyeIsNotTakenForAnother(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	r.see(domain.AgentIdle, true)
	r.hear(robot(10), "", observed.Began{}, observed.Ended{Reason: agent.Finished})
	r.pass(screenGrace / 2)
	r.see(domain.AgentNone, false)
	r.pass(long)
	r.want("it is gone", domain.AgentNone, 0)
	if n := len(r.life.life.Agents()); n != 1 {
		t.Fatalf("%d agents, want the one", n)
	}
	// The next has no reports to wait for.
	r.see(domain.AgentWorking, false)
	r.want("another", domain.AgentWorking, 0)
}

// One agent is in the background, so the screen is another's.
func TestAScreenSaysNothingOfAnAgentOnAnotherHarness(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	r.hear(robot(10), "t1", observed.Began{}, observed.PromptTaken{})
	r.loop.sighted(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "codex", Agent: domain.AgentIdle, Sure: true})
	r.loop.check()
	r.pass(long)
	r.want("it works on", domain.AgentWorking, 0)
}

func TestAnAgentOnlySeenGoesWithItsWindow(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	r.see(domain.AgentBlocked, true)
	r.loop.forget(1)
	r.want("closed", domain.AgentNone, 0)
	if len(r.loop.screens)+len(r.loop.reported)+len(r.loop.apart) > 0 {
		t.Error("the window is still remembered")
	}
}

func TestTheScreenCorrectsAnAgentThatReportsStatesAlone(t *testing.T) {
	t.Parallel()
	for _, harness := range []string{"claude", ""} {
		r := startReconciled(t)
		a := observed.Origin{Window: "1", Harness: harness}
		says := func(st agent.Status) { r.hear(a, "", observed.NowIs{Status: st, Text: "Allow it?"}) }
		says(agent.StatusWorking)
		r.see(domain.AgentIdle, false)
		r.pass(time.Minute)
		r.want("a guess", domain.AgentWorking, 0)
		r.see(domain.AgentIdle, true)
		r.pass(screenGrace / 2)
		r.want("too soon", domain.AgentWorking, 0)
		r.pass(long)
		r.want("sure for long enough", domain.AgentIdle, 0)

		says(agent.StatusNeedsInput)
		r.want("its own word is newer", domain.AgentBlocked, 0)
		r.see(domain.AgentWorking, true)
		r.pass(long)
		r.want("answered", domain.AgentWorking, 0)
		r.see(domain.AgentIdle, true)
		for range 20 {
			says(agent.StatusWorking)
			r.pass(screenGrace / 2)
			r.want("it keeps saying that it works", domain.AgentWorking, 0)
		}
		if n := len(r.life.life.Agents()); n != 1 {
			t.Fatalf("%d agents, want the one", n)
		}
	}
}

// guessed is a screen that shows a state by rule, and then one that no rule
// matches.
func (r *reconciled) guessed(sure, guess domain.AgentState) {
	r.see(sure, true)
	r.pass(time.Second)
	r.see(guess, false)
}

func TestAGuessCountsForWhatAnAgentNeverReports(t *testing.T) {
	t.Parallel()
	const idle, working, blocked = domain.AgentIdle, domain.AgentWorking, domain.AgentBlocked
	status := map[domain.AgentState]agent.Status{idle: agent.StatusIdle, working: agent.StatusWorking, blocked: agent.StatusNeedsSomeone}
	type states []domain.AgentState
	for name, c := range map[string]struct {
		// told are the states it reports, the last of which holds.
		told states
		// The screen is sure of one state, and then only guesses.
		sure, guess, want domain.AgentState
	}{
		"rest alone, and it works":            {states{idle}, idle, working, working},
		"work alone, and it rests":            {states{working}, working, idle, idle},
		"both, and it seems to work":          {states{working, idle}, idle, working, idle},
		"both, and it seems to rest":          {states{idle, working}, working, idle, working},
		"requests, and none shows":            {states{blocked}, working, idle, blocked},
		"requests, and one was on the screen": {states{blocked}, blocked, working, working},
		"all, and one was on the screen":      {states{working, idle, blocked}, blocked, idle, idle},
		"rest alone, and it stopped asking":   {states{idle}, blocked, working, working},
	} {
		t.Run(name, func(t *testing.T) {
			r := startReconciled(t)
			for _, st := range c.told {
				r.hear(observed.Origin{Window: "1", Harness: "claude"}, "", observed.NowIs{Status: status[st]})
			}
			r.guessed(c.sure, c.guess)
			r.pass(time.Minute)
			if r.view().state != c.want {
				t.Fatalf("got %v, want %v", r.view().state, c.want)
			}
			if r.loop.timer != nil {
				t.Error("still at it")
			}
		})
	}
}

// The dialog that was on the screen says nothing of a request made since, which
// may be one that no rule reads.
func TestAGuessSettlesNoRequestNewerThanTheDialogThatWent(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	asks := func() {
		r.hear(observed.Origin{Window: "1", Harness: "claude"}, "", observed.NowIs{Status: agent.StatusNeedsSomeone})
	}
	asks()
	r.guessed(domain.AgentBlocked, domain.AgentWorking)
	r.pass(long)
	r.want("answered", domain.AgentWorking, 0)
	asks()
	r.pass(time.Minute)
	r.want("it asks again", domain.AgentBlocked, 0)
}

// It may be about to report the rest as well.
func TestAGuessWaitsForAReport(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	says := func(st agent.Status) {
		r.hear(observed.Origin{Window: "1", Harness: "claude"}, "", observed.NowIs{Status: st})
	}
	says(agent.StatusWorking)
	r.guessed(domain.AgentWorking, domain.AgentIdle)
	r.pass(screenGrace - 200*time.Millisecond)
	r.want("too soon", domain.AgentWorking, 0)
	says(agent.StatusIdle)
	says(agent.StatusWorking)
	r.pass(time.Minute)
	r.want("it does say when it rests", domain.AgentWorking, 0)
}

// Whatever little was heard of an agent that is followed by its events, the
// rest will be as well.
func TestAGuessNeverOverridesAnAgentFollowedByItsEvents(t *testing.T) {
	t.Parallel()
	a := robot(10)
	r := startReconciled(t)
	r.hear(a, "", observed.Began{})
	r.guessed(domain.AgentIdle, domain.AgentWorking)
	r.pass(time.Minute)
	r.want("it only began", domain.AgentIdle, 0)
	r.hear(a, "t1", observed.PromptTaken{})
	r.guessed(domain.AgentWorking, domain.AgentIdle)
	r.pass(time.Minute)
	r.want("it only took a prompt", domain.AgentWorking, 0)
	r.hear(a, "t1", observed.Asked{Kind: agent.Permission})
	r.guessed(domain.AgentBlocked, domain.AgentWorking)
	r.pass(time.Minute)
	r.want("it only asked", domain.AgentBlocked, 0)
}

func TestAGuessEndsATurnWhoseEndCanGoUnsaid(t *testing.T) {
	t.Parallel()
	const idle, working, blocked = domain.AgentIdle, domain.AgentWorking, domain.AgentBlocked
	prompt := observed.PromptTaken{EndUnsaid: true}
	asked := observed.Asked{Kind: agent.Permission, Text: "Run make?"}
	for name, c := range map[string]struct {
		told              []observed.Claim
		sure, guess, want domain.AgentState
	}{
		"interrupted":                          {[]observed.Claim{prompt}, working, idle, idle},
		"interrupted while it asked":           {[]observed.Claim{prompt, asked}, blocked, idle, idle},
		"asks what no rule reads":              {[]observed.Claim{prompt, asked}, working, idle, blocked},
		"a guess at work is no news of a turn": {[]observed.Claim{prompt, observed.TurnEnded{How: agent.Completed}}, idle, working, idle},
	} {
		t.Run(name, func(t *testing.T) {
			r := startReconciled(t)
			r.hear(robot(10), "", c.told...)
			r.guessed(c.sure, c.guess)
			r.pass(time.Minute)
			r.want("after a minute", c.want, 0)
		})
	}

	r := startReconciled(t)
	r.hear(robot(10), "", prompt)
	r.see(idle, false)
	r.pass(time.Minute)
	r.want("no rule ever read the screen", working, 0)
	r.guessed(working, idle)
	r.pass(long)
	r.want("one did", idle, 0)
	r.see(working, true)
	r.pass(long)
	r.want("it was at work after all", working, 0)
}

// A harness may learn only part of the way through a turn that its end can go
// unsaid, as when a request fails. That says nothing of its next turn.
func TestAnEndThatCanGoUnsaidIsSaidOfOneTurn(t *testing.T) {
	t.Parallel()
	const idle, working = domain.AgentIdle, domain.AgentWorking
	r := startReconciled(t)
	r.hear(robot(10), "t1", observed.Began{}, observed.PromptTaken{}, observed.PromptTaken{EndUnsaid: true})
	r.guessed(working, idle)
	r.pass(time.Minute)
	r.want("the turn that failed", idle, 0)
	r.hear(robot(10), "t2", observed.PromptTaken{})
	r.guessed(working, idle)
	r.pass(time.Minute)
	r.want("the next turn", working, 0)
}

func TestAGuessSettlesAnAnswerThatCanGoUnsaid(t *testing.T) {
	t.Parallel()
	const working, blocked = domain.AgentWorking, domain.AgentBlocked
	asked := observed.Asked{Kind: agent.Permission, AnswerUnsaid: true}
	r := startReconciled(t)
	r.hear(robot(10), "t1", observed.Began{}, observed.PromptTaken{}, asked)
	r.see(working, false)
	r.pass(time.Minute)
	r.want("no dialog was read", blocked, 0)
	r.guessed(blocked, working)
	r.want("its dialog went", working, 0)

	r.guessed(blocked, working)
	r.hear(robot(10), "t1", asked)
	r.pass(time.Minute)
	r.want("it asked again since", blocked, 0)
}

// The screen does not show how a turn ended, or what a person is needed for.
// A plugin that has yet to start says nothing of a question at first, and then
// all of it, but knows nothing of the one that the screen showed meanwhile.
func TestAQuestionOnlySeenGoesWithItsDialog(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	a := robot(10)
	r.see(domain.AgentIdle, false)
	r.see(domain.AgentBlocked, true)
	r.want("before any report", domain.AgentBlocked, 0)
	r.hear(a, "", observed.Began{}, observed.PromptTaken{}, observed.Asked{Request: "r1", Kind: agent.Permission})
	r.hear(a, "", observed.Settled{Request: "r1"}, observed.TurnEnded{How: agent.Completed})
	r.see(domain.AgentIdle, false)
	r.pass(long)
	r.want("once it is answered", domain.AgentIdle, 0)

	r.see(domain.AgentBlocked, true)
	r.pass(long)
	r.hear(a, "", observed.PromptTaken{}, observed.Asked{Request: "r2", Kind: agent.Permission})
	r.see(domain.AgentIdle, false)
	r.pass(long)
	r.want("while one that it told of is open", domain.AgentBlocked, 0)
}

func TestTheScreenClaimsNoMoreThanItShows(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	r.see(domain.AgentWorking, true)
	r.see(domain.AgentBlocked, true)
	lead := r.life.life.In("1")[0]
	if got := r.life.life.Status(lead); got != agent.StatusNeedsSomeone {
		t.Errorf("asking: status %v, want one that does not say for what", got)
	}
	r.see(domain.AgentIdle, true)
	if a, _ := r.life.life.Agent(lead); a.Execution.Turn.State != agent.EndUnknown {
		t.Errorf("at rest: its turn is %v, want it over somehow", a.Execution.Turn.State)
	}
}

func TestTheShellsPromptEndsOnlyWhatHasNoProcessToTell(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	prompt := func() {
		r.clock.advance(time.Millisecond)
		r.loop.sighted(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, AtPrompt: true})
		r.loop.check()
	}
	a := observed.Origin{Window: "1", Harness: "fake"}
	r.hear(a, "", observed.NowIs{Status: agent.StatusWorking})
	r.see(domain.AgentNone, false)
	r.pass(time.Minute)
	r.want("a program floe does not know is in front", domain.AgentWorking, 0)
	prompt()
	r.want("it exits without a word", domain.AgentNone, 0)
	// As from the prompt itself, or from the background.
	r.hear(a, "", observed.NowIs{Status: agent.StatusWorking})
	r.pass(time.Minute)
	r.want("reported since", domain.AgentWorking, 0)
	r.loop.forget(1)
	r.want("its window closes", domain.AgentNone, 0)

	r.hear(robot(10), "t1", observed.PromptTaken{})
	prompt()
	r.pass(long)
	r.want("suspended", domain.AgentWorking, 0)
}

func TestAFailureHeardOfAfterTheScreenCameToRestCounts(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	a := robot(10)
	r.hear(a, "t1", observed.Began{}, observed.PromptTaken{})
	r.see(domain.AgentIdle, true)
	r.pass(long)
	r.want("once its screen is at rest", domain.AgentIdle, 0)
	r.hear(a, "t1", observed.TurnEnded{How: agent.Failed, Why: "overloaded"})
	if why, failed := r.life.life.Failure(r.life.life.In("1")[0]); !failed || why.Why != "overloaded" {
		t.Fatalf("failed = %v for %q, want it to be known", failed, why.Why)
	}
}

// drained lets the loop do all that it will without any time passing, and
// returns how often it came back for more.
func (r *reconciled) drained() int {
	const enough = 100
	for i := range enough {
		r.loop.check()
		if r.loop.timer == nil || r.loop.timerAt.After(r.clock.Now()) {
			return i
		}
		r.loop.tick()
	}
	return enough
}

// What an agent last did is dated ahead of the clock, so all that its screen
// shows is refused as older.
func TestARefusedCorrectionWaitsForTimeToPass(t *testing.T) {
	t.Parallel()
	r := startReconciled(t)
	who, ahead := observed.Origin{Harness: "claude", Window: "1"}, r.clock.Now().Add(time.Minute)
	r.life.observe([]observed.Observation{
		{Who: who, At: r.clock.Now(), What: observed.Began{}},
		{Who: who, At: r.clock.Now().Add(time.Millisecond), What: observed.PromptTaken{}},
		{Who: who, At: ahead, What: observed.TurnEnded{How: agent.Completed}},
	})
	r.loop.check()
	r.see(domain.AgentWorking, true)
	r.clock.advance(time.Second)
	before := r.life.news
	if n := r.drained(); n > 2 {
		t.Fatalf("it came back %d times or more at the same moment, and took in %d observations", n, r.life.news-before)
	}
	r.pass(time.Minute + long)
	r.want("once the clock has caught up", domain.AgentWorking, 0)
}

// An agent's own report may call it something that its program does not.
func TestAnAgentReportedUnderAnotherNameIsStillTheOneOnTheScreen(t *testing.T) {
	t.Parallel()
	front := observed.Process{PID: 10, Started: 1}
	by := func(who observed.Origin) observed.Origin {
		who.Harness, who.Window = "wrapper", "1"
		return who
	}
	for name, who := range map[string]observed.Origin{
		"a state by a command":    by(observed.Origin{Outer: []observed.Process{front}}),
		"events of a process":     by(observed.Origin{Process: front, Conversation: "c"}),
		"events of one within it": by(observed.Origin{Process: observed.Process{PID: 11, Started: 1}, Outer: []observed.Process{front}, Conversation: "c"}),
	} {
		for _, seenFirst := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				r := startReconciled(t)
				r.life.processes = &fakeProcesses{over: queue.New[observed.Process]()}
				see := func(st domain.AgentState) {
					r.loop.sighted(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: st, Sure: true, Process: front})
					r.loop.check()
				}
				if seenFirst {
					see(domain.AgentIdle)
				}
				r.hear(who, "", observed.Began{}, observed.NowIs{Status: agent.StatusIdle})
				see(domain.AgentIdle)
				r.pass(long)
				see(domain.AgentBlocked)
				r.want("a report may be on its way", domain.AgentIdle, 0)
				r.pass(long)
				r.want("its screen asks", domain.AgentBlocked, 0)
				see(domain.AgentIdle)
				r.pass(long)
				r.want("answered", domain.AgentIdle, 0)
				leads := r.life.life.In("1")
				if seenFirst && who.Process.PID == 11 {
					return // it may as well be another, that the one on the screen runs
				}
				if len(leads) != 1 || r.life.life.Harness(leads[0]) != "wrapper" {
					t.Fatalf("%d agents, want the one by the name it gave", len(leads))
				}
			})
		}
	}
}

// Two calls ask at once or one after the other, and their dialogs queue up.
func TestAnAnswerSettlesOnlyWhatItsDialogAsked(t *testing.T) {
	t.Parallel()
	first := &domain.Dialog{Action: domain.CallRun, Title: "Bash command", New: "make", Cursor: 1}
	moved := *first
	moved.Cursor = 2
	second := &domain.Dialog{Action: domain.CallRun, Title: "Bash command", New: "make test", Cursor: 1}
	start := func() (*reconciled, func(domain.AgentState, *domain.Dialog)) {
		r := startReconciled(t)
		r.hear(robot(10), "t1", observed.PromptTaken{}, observed.Asked{Request: "one", Kind: agent.Permission})
		return r, func(st domain.AgentState, d *domain.Dialog) {
			r.clock.advance(500 * time.Millisecond)
			r.loop.sighted(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: st, Sure: true, Dialog: d})
			r.loop.check()
		}
	}

	r, see := start()
	see(domain.AgentBlocked, first)
	r.hear(robot(10), "t1", observed.Asked{Request: "two", Kind: agent.Permission})
	see(domain.AgentBlocked, &moved)
	see(domain.AgentWorking, nil)
	r.want("only the first was answered", domain.AgentBlocked, 0)
	see(domain.AgentBlocked, second)
	r.pass(time.Minute)
	if n := len(r.life.life.TeamStatus(r.life.life.In("1")[0]).Needs); n != 1 {
		t.Fatalf("%d requests are open, want the second", n)
	}
	see(domain.AgentWorking, nil)
	r.want("both are answered", domain.AgentWorking, 0)

	r, see = start()
	see(domain.AgentBlocked, first)
	r.hear(robot(10), "t1", observed.Asked{Request: "two", Kind: agent.Permission})
	see(domain.AgentBlocked, second)
	see(domain.AgentWorking, nil)
	r.want("the second took the place of the first", domain.AgentWorking, 0)
}
