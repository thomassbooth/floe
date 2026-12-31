package lifecycle

import (
	"errors"
	"github.com/thomassbooth/floe/internal/observed"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
)

var (
	idle    = observed.NowIs{Status: agent.StatusIdle}
	working = observed.NowIs{Status: agent.StatusWorking}
	gone    = observed.Ended{Reason: agent.Finished}
)

func asks(text string) observed.NowIs {
	return observed.NowIs{Status: agent.StatusNeedsInput, Text: text}
}

// teller is an agent that only says what state it is in, by a command it runs
// below the processes above, nearest first.
func teller(harness string, above ...int) observed.Origin {
	who := observed.Origin{Window: "w1", Harness: harness}
	for _, p := range above {
		who.Outer = append(who.Outer, pid(p))
	}
	return who
}

func (f *fixture) wantAsked(id agent.ID, want ...string) {
	f.t.Helper()
	var got []string
	for _, n := range f.l.TeamStatus(id).Needs {
		got = append(got, n.Request.Text)
	}
	if !slices.Equal(got, want) {
		f.t.Fatalf("asks %q, want %q", got, want)
	}
}

func TestAStateBecomesWhatMustHaveHappened(t *testing.T) {
	t.Parallel()
	f := start(t)
	a := teller("fake", 9, 5)
	f.see(a, 1, "", idle)
	f.want("agent-1#1 idle")
	f.see(a, 2, "", working)
	f.see(a, 3, "", working)
	f.want("agent-1#1 working")
	f.see(a, 4, "", asks("Allow it?"))
	f.want("agent-1#1 input")
	f.wantAsked("agent-1", "Allow it?")
	// Its shells come and go, and one of them is all that tells it.
	f.see(teller("fake", 11, 5), 5, "", working)
	f.want("agent-1#1 working")
	f.see(a, 6, "", asks(""))
	f.see(a, 7, "", idle)
	f.want("agent-1#1 idle")
	f.see(a, 8, "", observed.NowIs{Status: agent.StatusNeedsPermission})
	f.want("agent-1#1 permission")
	f.see(a, 9, "", idle)
	f.want("agent-1#1 idle")
	f.see(a, 10, "", gone)
	f.want("agent-1#1 exited")
	// Nothing says that the next is the same one.
	f.see(a, 11, "", working)
	f.want("agent-1#1 exited", "agent-2#1 working")
	if !f.l.Reported("agent-2") || f.l.HasProcess("agent-2") {
		t.Error("it reports, but its process is not known")
	}
}

// A state says how things are, but not how they came to be so.
func TestAStateClaimsNoMoreThanItKnows(t *testing.T) {
	t.Parallel()
	f := start(t)
	a := teller("fake")
	ex := agent.ExecutionID{Agent: "agent-1", Number: 1}
	says := func(sec float64, st agent.Status, text string, want ...agent.Event) {
		t.Helper()
		if got := f.see(a, sec, "", observed.NowIs{Status: st, Text: text}); !slices.Equal(got, want) {
			t.Fatalf("at %v: got %#v, want %#v", sec, got, want)
		}
	}
	f.see(a, 1, "", working)
	says(2, agent.StatusNeedsSomeone, "Go on?", agent.AttentionRequested{Execution: ex, Turn: 1, Request: "request-1", Text: "Go on?"})
	f.want("agent-1#1 someone")
	// What it is for can come later.
	says(3, agent.StatusNeedsPermission, "",
		agent.PermissionRequested{Execution: ex, Turn: 1, Request: "request-2", Text: "Go on?"}, agent.RequestClosed{Execution: ex, Request: "request-1"})
	says(4, agent.StatusNeedsSomeone, "")
	says(5, agent.StatusWorking, "", agent.RequestClosed{Execution: ex, Request: "request-2"})
	says(6, agent.StatusIdle, "", agent.TurnOver{Turn: agent.TurnID{Execution: ex, Number: 1}})
	f.want("agent-1#1 idle")
}

func TestAnAgentIsKnownByWhatItTells(t *testing.T) {
	t.Parallel()
	r, by := robot(5, "c1"), teller("robot", 9, 5)
	seen := observed.Origin{Window: "w1", Harness: "robot"}
	f := start(t)
	want := func(want Reports) {
		t.Helper()
		if got := f.l.Reports("agent-1"); got != want {
			t.Fatalf("reports %+v, want %+v", got, want)
		}
	}
	f.see(seen, 1, "", observed.Began{})
	f.see(seen, 2, "", observed.PromptTaken{}) // which someone saw, and it did not say
	want(Reports{})
	f.see(by, 3, "", idle)
	want(Reports{Rest: true})
	f.see(by, 4, "", asks("Which?"))
	f.see(by, 5, "", working)
	want(Reports{Work: true, Rest: true, Requests: true})
	f.see(r, 6, "", observed.Began{})
	want(Reports{Events: true, Work: true, Rest: true, Requests: true})
	// Back after it was said to be gone, it is followed as before.
	f.see(by, 7, "", gone)
	f.see(by, 8, "", working)
	want(Reports{Events: true, Work: true})
}

func TestTheSameStateAgainChangesNothing(t *testing.T) {
	t.Parallel()
	f := start(t)
	a := teller("fake")
	for i, now := range []observed.Claim{idle, working, asks("Allow it?")} {
		f.see(a, float64(10*i+1), "", now)
		if happened := f.see(a, float64(10*i+2), "", now); len(happened) > 0 {
			t.Errorf("%#v again: %v", now, happened)
		}
	}
	// Asked again since, so an older look at the screen does not settle it.
	f.see(observed.Origin{Window: "w1", Harness: "fake"}, 21.5, "", observed.NobodyWaits{})
	f.want("agent-1#1 input")
	f.see(a, 23, "", asks(""))
	f.wantAsked("agent-1", "Allow it?")
	f.see(a, 24, "", asks("And this?"))
	f.wantAsked("agent-1", "And this?")
}

func TestAnOlderStateIsLate(t *testing.T) {
	t.Parallel()
	f := start(t)
	a := teller("fake")
	f.see(a, 5, "", working)
	for _, now := range []observed.Claim{idle, asks("Allow it?"), working, gone} {
		f.refuse(ErrLate, a, 4, "", now)
	}
	f.see(a, 6, "", gone)
	f.refuse(ErrLate, a, 5.5, "", idle)
	f.want("agent-1#1 exited")
	// Nor does one bring in an agent whose end came first.
	b := teller("fake")
	b.Window = "w2"
	f.refuse(ErrUnknown, b, 5, "", gone)
	f.refuse(ErrLate, b, 4, "", working)
	f.see(b, 6, "", working)
	f.want("agent-1#1 exited", "agent-2#1 working")
}

func TestAnAgentIsOneHoweverItIsHeardOf(t *testing.T) {
	t.Parallel()
	r := robot(5, "c1")
	seen := observed.Origin{Window: "w1", Harness: "robot"}
	for name, c := range map[string]struct {
		first  observed.Origin
		claim  observed.Claim
		second observed.Origin
		then   observed.Claim
	}{
		"hooks, then a state":              {r, observed.Began{}, teller("robot", 9, 5), working},
		"hooks, then a state with no name": {r, observed.Began{}, teller("", 9, 5), working},
		"hooks, then a state from nowhere": {r, observed.Began{}, teller(""), working},
		"a state, then hooks":              {teller("robot", 9, 5), idle, r, observed.PromptTaken{}},
		"a state with no name, then hooks": {teller("", 9, 5), idle, r, observed.PromptTaken{}},
		"seen, then a state":               {seen, observed.Began{}, teller("robot", 9, 5), working},
		"seen, then by another name":       {seen, observed.Began{}, teller("mine", 9, 5), working},
		"a state with no name, then seen":  {teller("", 9, 5), idle, seen, observed.PromptTaken{}},
	} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			f.see(c.first, 1, "", c.claim)
			f.see(c.second, 2, "", c.then)
			f.want("agent-1#1 working")
			f.see(teller(c.second.Harness, 10, 5), 3, "", idle)
			f.want("agent-1#1 idle")
			if got := f.l.Harness("agent-1"); got == "" {
				t.Error("its harness is not known")
			}
		})
	}
}

// Someone says that an agent with hooks is gone, which its process belies.
func TestAnAgentSaidToBeGoneComesBackWithItsNextSignOfLife(t *testing.T) {
	t.Parallel()
	r, by := robot(5, "c1"), teller("robot", 9, 5)
	for name, back := range map[string]struct {
		who  observed.Origin
		what observed.Claim
	}{"a hook": {r, observed.PromptTaken{}}, "a state": {by, working}} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			f.see(r, 1, "", observed.Began{})
			f.see(by, 2, "", gone)
			f.want("agent-1#1 exited")
			f.refuse(ErrLate, by, 3, "", gone)
			f.see(back.who, 4, "", back.what)
			f.want("agent-1#2 working")
			f.see(r, 5, "", observed.TurnEnded{How: agent.Completed})
			f.see(by, 6, "", working)
			f.want("agent-1#2 working")
			f.see(observed.Origin{Process: pid(5)}, 7, "", observed.Ended{Reason: agent.ExitUnknown})
			f.refuse(ErrLate, by, 8, "", idle)
			f.want("agent-1#2 exited")
		})
	}
}

func TestAStateIsOfTheNearestAgentAbove(t *testing.T) {
	t.Parallel()
	f := start(t)
	inner := robot(7, "c2")
	inner.Outer = []observed.Process{pid(6), pid(5)}
	f.see(robot(5, "c1"), 1, "t1", observed.PromptTaken{})
	f.see(inner, 2, "", observed.Began{})
	f.see(teller("robot", 8, 7, 6, 5), 3, "", asks("Allow it?"))
	f.want("agent-1#1 working", "agent-2#1 input")
	// One on another harness is found again without a process to tell it.
	f.see(teller("fake", 8, 7, 6, 5), 4, "", working)
	f.see(teller("fake", 9, 7, 6, 5), 5, "", idle)
	f.want("agent-1#1 working", "agent-2#1 input", "agent-3#1 idle")
}

func TestAStateLeavesWhatHooksTellBetter(t *testing.T) {
	t.Parallel()
	f := start(t)
	r, by := robot(5, "c1"), teller("robot", 9, 5)
	child := childOf(r, "k")
	f.see(r, 1, "t1", observed.PromptTaken{})
	f.see(r, 2, "t1", observed.ChildDescribed{Child: "k", Details: observed.Details{Background: true}})
	f.see(child, 3, "", observed.Began{})
	f.see(child, 4, "", observed.Asked{Request: "q", Kind: agent.Permission, Text: "Run make?"})
	f.see(by, 5, "", asks("It needs you"))
	f.wantAsked("agent-1", "Run make?")
	f.see(by, 6, "", idle)
	f.want("agent-1#1 idle", "agent-2#1 permission")
	// The turn goes on, whatever was said of it.
	f.see(r, 7, "t1", observed.ToolBegan{Call: "x"})
	f.want("agent-1#1 working", "agent-2#1 permission")
	f.see(r, 8, "t1", observed.Asked{Request: "p", Kind: agent.Permission, Text: "Push?"})
	f.see(by, 9, "", asks("It needs you"))
	f.wantAsked("agent-1", "Push?", "Run make?")
}

// TestStatesAloneShowTheSameAsEvents has the robot also say its state whenever
// that may have changed, and takes in nothing else.
func TestStatesAloneShowTheSameAsEvents(t *testing.T) {
	t.Parallel()
	seen := make(map[agent.Status]int)
	for seed := range uint64(1000) {
		rng := rand.New(rand.NewPCG(seed, 3))
		events := New()
		var states []observed.Observation
		var want agent.Status
		for _, o := range live(rng, robot(5, "c1"), false) {
			if _, err := events.Observe(o); err != nil && !errors.Is(err, ErrLate) {
				t.Fatalf("seed %d: %v", seed, err)
			}
			want = events.Status("agent-1")
			said := observed.Observation{Who: teller("robot", 100+rng.IntN(50), 5), At: o.At, What: observed.NowIs{Status: want}}
			switch want {
			case agent.StatusExited:
				said.What = gone
			case agent.StatusFailed:
				want = agent.StatusIdle
				said.What = idle
			}
			states = append(states, said)
		}
		seen[want]++
		for how, all := range map[string][]observed.Observation{"in order": states, "mixed up": mixUp(rng, states)} {
			l := deliver(t, seed, all)
			got, live := agent.StatusExited, 0
			for _, a := range l.Agents() {
				if a.Execution.Running() {
					got, live = a.Status(), live+1
				}
			}
			if got != want || live > 1 {
				t.Fatalf("seed %d, %s: %d live, status %d, want %d", seed, how, live, got, want)
			}
		}
	}
	if len(seen) < 4 {
		t.Errorf("only %v came of it, too few to tell", seen)
	}
}

// Word of what it did in between can come later, or not at all.
func TestAnAgentThatNeedsSomethingElseAsksAnew(t *testing.T) {
	t.Parallel()
	f := start(t)
	by := teller("robot", 9, 5)
	needs := func(s agent.Status, text string) observed.NowIs { return observed.NowIs{Status: s, Text: text} }
	f.see(by, 1, "", needs(agent.StatusNeedsInput, "Which?"))
	f.see(by, 3, "", needs(agent.StatusNeedsPermission, ""))
	f.want("agent-1#1 permission")
	f.wantAsked("agent-1", "")
	f.refuse(ErrLate, by, 2, "", working)
	// This may well be about the same.
	f.see(by, 4, "", needs(agent.StatusNeedsSomeone, ""))
	f.want("agent-1#1 permission")
}
