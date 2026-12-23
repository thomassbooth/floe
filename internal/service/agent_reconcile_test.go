package service

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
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
	return &reconciled{t: t, clock: clk, life: life, loop: newReconcileService(life, clk.Now, clk.After)}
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

func (r *reconciled) hear(who lifecycle.Origin, turn string, what ...lifecycle.Claim) {
	for _, w := range what {
		r.clock.advance(time.Millisecond)
		r.life.observe([]lifecycle.Observation{{Who: who, Turn: turn, At: r.clock.Now(), What: w}})
		r.loop.check()
	}
}

func (r *reconciled) see(st domain.AgentState, sure bool) {
	r.loop.sighted(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Agent: st, Sure: sure})
	r.loop.check()
}

func (r *reconciled) want(when string, st domain.AgentState, subagents int) {
	r.t.Helper()
	if got, want := r.life.view(1), (agentView{state: st, subagents: subagents}); got != want {
		r.t.Fatalf("%s: got %v, want %v", when, got, want)
	}
}

const long = 2*screenGrace + time.Second

func TestAnAnswerNoOneReportsShowsOnTheScreen(t *testing.T) {
	r := startReconciled(t)
	a := robot(10)
	r.hear(a, "t1", lifecycle.Began{}, lifecycle.PromptTaken{}, lifecycle.ToolBegan{Call: "build"}, lifecycle.Asked{Kind: agent.Permission, Call: "build"})
	r.see(domain.AgentBlocked, true)
	r.pass(time.Minute)
	r.want("while it asks", domain.AgentBlocked, 0)
	r.see(domain.AgentWorking, true)
	r.pass(long)
	r.want("while the call it may make goes on", domain.AgentWorking, 0)
}

// The screen had moved on before the news that it asks came, so no change of
// the screen was left to tell of it.
func TestNewsThatComesAfterTheScreenMovedOnIsPutRight(t *testing.T) {
	r := startReconciled(t)
	a := robot(10)
	r.hear(a, "t1", lifecycle.Began{}, lifecycle.PromptTaken{})
	r.see(domain.AgentBlocked, true)
	r.see(domain.AgentWorking, true)
	r.hear(a, "t1", lifecycle.Asked{Kind: agent.Permission})
	r.want("at first", domain.AgentBlocked, 0)
	r.pass(long)
	r.want("in the end", domain.AgentWorking, 0)
}

func TestATurnCutShortWithoutAWordEndsEvenIfItAsked(t *testing.T) {
	for _, asked := range []bool{false, true} {
		r := startReconciled(t)
		a := robot(10)
		r.hear(a, "t1", lifecycle.Began{}, lifecycle.PromptTaken{})
		waited, background := a, lifecycle.Details{Background: true}
		waited.Child = "waited for"
		r.hear(waited, "", lifecycle.Began{})
		r.hear(a, "t1", lifecycle.ChildDescribed{Child: "background", Details: background})
		goesOn := a
		goesOn.Child = "background"
		r.hear(goesOn, "", lifecycle.Began{})
		if asked {
			r.hear(a, "t1", lifecycle.Asked{Kind: agent.Permission})
		}
		r.see(domain.AgentIdle, true)
		r.pass(long)
		// Only the child in the background goes on.
		r.want("after escape", domain.AgentWorking, 1)
		r.hear(goesOn, "", lifecycle.Ended{Reason: agent.Finished})
		r.want("once that is done", domain.AgentIdle, 0)
	}
}

func TestWhatOnlyTheScreenShowsIsTakenIn(t *testing.T) {
	r := startReconciled(t)
	a := robot(10)
	r.hear(a, "", lifecycle.Began{})
	r.see(domain.AgentBlocked, true)
	r.pass(long)
	r.want("a dialog between turns", domain.AgentBlocked, 0)
	r.see(domain.AgentWorking, true)
	r.pass(long)
	r.want("work without a prompt", domain.AgentWorking, 0)
	r.hear(a, "t1", lifecycle.ToolBegan{Call: "x"}, lifecycle.TurnEnded{How: agent.Completed})
	r.want("its end is reported", domain.AgentIdle, 0)
}

func TestTheScreenMustBeSureAndHaveHadTime(t *testing.T) {
	r := startReconciled(t)
	a := robot(10)
	r.hear(a, "t1", lifecycle.Began{}, lifecycle.PromptTaken{})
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
		r.hear(a, "t1", lifecycle.ToolBegan{Call: "x"}, lifecycle.ToolEnded{Call: "x"})
		r.pass(screenGrace / 2)
		r.want("busy by its own word", domain.AgentWorking, 0)
	}
}

// The first of two dialogs is answered, and the screen is yet to show the next.
func TestAQuestionJustAskedIsNotTakenForAnswered(t *testing.T) {
	r := startReconciled(t)
	a := robot(10)
	r.hear(a, "t1", lifecycle.Began{}, lifecycle.PromptTaken{}, lifecycle.Asked{Kind: agent.Permission, Text: "one"})
	r.see(domain.AgentWorking, true)
	r.pass(screenGrace - 200*time.Millisecond)
	r.hear(a, "t1", lifecycle.Asked{Kind: agent.Permission, Text: "two"})
	r.pass(500 * time.Millisecond)
	r.want("the second is new", domain.AgentBlocked, 0)
	r.see(domain.AgentBlocked, true)
	r.pass(time.Minute)
	r.want("the second waits", domain.AgentBlocked, 0)
}

// Whatever came before, in whatever order, a screen that stays as it is has
// the last word.
func TestTheTwoAlwaysAgreeInTheEnd(t *testing.T) {
	states := []domain.AgentState{domain.AgentIdle, domain.AgentWorking, domain.AgentBlocked}
	for seed := range uint64(2000) {
		rng := rand.New(rand.NewPCG(seed, 1))
		r := startReconciled(t)
		a := robot(10)
		r.hear(a, "", lifecycle.Began{})
		for range 30 {
			turn := []string{"", "t1", "t2"}[rng.IntN(3)]
			claims := []lifecycle.Claim{
				lifecycle.PromptTaken{}, lifecycle.TurnEnded{How: agent.Completed}, lifecycle.ToolBegan{Call: "x", Mark: "m"},
				lifecycle.ToolEnded{Call: "x"}, lifecycle.Asked{Kind: agent.Permission, Mark: "m"}, lifecycle.StillWaits{Kind: agent.Input},
				lifecycle.Settled{}, lifecycle.NobodyWaits{},
			}
			r.hear(a, turn, claims[rng.IntN(len(claims))])
			r.see(states[rng.IntN(3)], rng.IntN(4) > 0)
			r.pass(time.Duration(rng.IntN(15)) * 200 * time.Millisecond)
		}
		last := states[rng.IntN(3)]
		r.see(last, true)
		r.pass(2 * long)
		if got := r.life.view(1).state; got != last {
			t.Fatalf("seed %d: the screen says %v, but its lifecycle %v", seed, last, got)
		}
		if len(r.loop.apart) > 0 || r.loop.timer != nil {
			t.Fatalf("seed %d: still at it once they agree", seed)
		}
	}
}
