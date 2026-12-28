package lifecycle

import (
	"github.com/thomassbooth/floe/internal/observed"
	"slices"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
)

// place is whom an agent was started by and what it runs inside.
func (f *fixture) place(id agent.ID) (by agent.ID, in agent.Place) {
	f.t.Helper()
	a, ok := f.l.Agent(id)
	if !ok {
		f.t.Fatalf("no %s", id)
	}
	return a.SpawnedBy, a.Execution.Inside
}

func turnOf(id agent.ID, number int) agent.Place {
	return agent.Place{Execution: agent.ExecutionID{Agent: id, Number: 1}, Turn: number}
}

// lineage has a lead at work with a child "a", which is agent-2.
func lineage(t *testing.T) (*fixture, observed.Origin) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", observed.PromptTaken{})
	f.see(childOf(r, "a"), 2, "", observed.Began{Kind: "planner"})
	return f, r
}

func TestAChildIsThatOfTheOneThatAnnouncedIt(t *testing.T) {
	t.Parallel()
	f, r := lineage(t)
	a, b := childOf(r, "a"), childOf(r, "b")
	f.see(a, 3, "", observed.ToolBegan{Call: "x"})
	f.see(a, 3, "", observed.ChildAnnounced{Details: observed.Details{Call: "x", Kind: "explorer", About: "Find the bug"}})
	f.see(b, 4, "", observed.Began{Kind: "explorer"})
	if by, in := f.place("agent-3"); by != "agent-2" || in != turnOf("agent-2", 1) {
		t.Errorf("started by %q inside %+v, want agent-2 and its turn", by, in)
	}
	if got := f.l.Details("agent-3").About; got != "Find the bug" {
		t.Errorf("about %q", got)
	}
	if got, want := f.l.Children("agent-1"), []agent.ID{"agent-2", "agent-3"}; !slices.Equal(got, want) {
		t.Errorf("the lead has %v, want %v", got, want)
	}
	f.see(b, 5, "", observed.Asked{Request: "q", Kind: agent.Permission})
	if got := f.l.TeamStatus("agent-1"); got.State != agent.TeamWaiting || got.Needs[0].Agent != "agent-3" {
		t.Errorf("team = %+v, want waiting on agent-3", got)
	}
	f.see(a, 6, "", observed.Ended{Reason: agent.Stopped})
	f.want("agent-1#1 working", "agent-2#1 exited", "agent-3#1 exited")
}

func TestAParentThatIsInDoubtIsTheLead(t *testing.T) {
	t.Parallel()
	announce := observed.ChildAnnounced{Details: observed.Details{Kind: "explorer", About: "Find it"}}
	for name, others := range map[string][]string{
		"the lead or a child": {""}, "two children": {"c"}, "one of no kind": {"untyped"},
	} {
		t.Run(name, func(t *testing.T) {
			f, r := lineage(t)
			f.see(childOf(r, "c"), 2, "", observed.Began{Kind: "planner"})
			f.see(childOf(r, "a"), 3, "", announce)
			switch others[0] {
			case "untyped":
				f.see(r, 3, "t1", observed.ChildAnnounced{Details: observed.Details{About: "Look"}})
			case "":
				f.see(r, 3, "t1", observed.ChildAnnounced{Details: observed.Details{Kind: "explorer", About: "Map it"}})
			default:
				f.see(childOf(r, others[0]), 3, "", announce)
			}
			// Nor does what is left over then tell whose the next one is.
			for _, id := range []agent.ID{"agent-4", "agent-5"} {
				f.see(childOf(r, string(id)), 4, "", observed.Began{Kind: "explorer"})
				if by, in := f.place(id); by != "agent-1" || in != turnOf("agent-1", 1) {
					t.Errorf("%s was started by %q inside %+v, want the lead", id, by, in)
				}
			}
			if got := f.l.Details("agent-4").About; got == "Find it" {
				t.Error("it has the details of what may be another's child")
			}
		})
	}
	t.Run("unannounced", func(t *testing.T) {
		f, r := lineage(t)
		f.see(childOf(r, "a"), 3, "", observed.ChildAnnounced{Details: observed.Details{Kind: "writer"}})
		f.see(childOf(r, "b"), 4, "", observed.Began{Kind: "explorer"})
		if by, _ := f.place("agent-3"); by != "agent-1" {
			t.Errorf("started by %q, want the lead", by)
		}
	})
}

func TestACallSaysWhoseAChildIs(t *testing.T) {
	t.Parallel()
	f, r := lineage(t)
	f.see(r, 3, "t1", observed.ChildAnnounced{Details: observed.Details{Call: "x", Kind: "explorer", About: "Map it"}})
	f.see(childOf(r, "a"), 3, "", observed.ChildAnnounced{Details: observed.Details{Call: "y", Kind: "explorer", About: "Find it"}})
	f.see(childOf(r, "b"), 4, "", observed.Began{Kind: "explorer", Call: "y"})
	if by, _ := f.place("agent-3"); by != "agent-2" || f.l.Details("agent-3").About != "Find it" {
		t.Errorf("started by %q", by)
	}
}

func TestAHarnessCanSayWhoseAChildIs(t *testing.T) {
	t.Parallel()
	f, r := lineage(t)
	b, c := childOf(r, "b"), childOf(r, "c")
	b.Parent, c.Parent = "a", "c1"
	// What the others announced plays no part then.
	f.see(r, 3, "t1", observed.ChildAnnounced{Details: observed.Details{Kind: "explorer", About: "Map it"}})
	f.see(b, 4, "", observed.Began{Kind: "explorer"})
	f.see(childOf(r, "a"), 4, "", observed.ChildAnnounced{Details: observed.Details{Kind: "explorer", About: "Find it"}})
	f.see(c, 5, "", observed.Began{Kind: "explorer"})
	for id, want := range map[agent.ID]agent.ID{"agent-3": "agent-2", "agent-4": "agent-1"} {
		if by, in := f.place(id); by != want || in != turnOf(want, 1) {
			t.Errorf("%s was started by %q inside %+v, want %s", id, by, in, want)
		}
	}
	if b, c := f.l.Details("agent-3").About, f.l.Details("agent-4").About; b != "" || c != "Map it" {
		t.Errorf("they are about %q and %q", b, c)
	}
}

// Its SpawnedBy is what was known when it came, but it ends with its parent.
func TestAChildWhoseParentIsKnownLateStaysTheSame(t *testing.T) {
	t.Parallel()
	said := func(o observed.Origin) observed.Origin { o.Parent = "a"; return o }
	for name, tell := range map[string]func(*fixture, observed.Origin){
		"by the parent": func(f *fixture, r observed.Origin) {
			f.see(childOf(r, "a"), 5, "", observed.ChildDescribed{Child: "b", Details: observed.Details{Kind: "explorer", About: "Find it"}})
		},
		"by itself": func(f *fixture, r observed.Origin) {
			f.see(said(childOf(r, "b")), 5, "", observed.ToolBegan{Call: "z"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, r := lineage(t)
			b := childOf(r, "b")
			f.see(b, 3, "", observed.Began{Kind: "explorer"})
			f.see(b, 4, "", observed.ToolBegan{Call: "y"})
			f.see(b, 4, "", observed.Asked{Request: "q", Kind: agent.Permission, Call: "y"})
			f.see(b, 4, "", observed.ChildAnnounced{Details: observed.Details{Kind: "digger", About: "Dig"}})
			f.see(childOf(r, "c"), 4, "", observed.Began{Kind: "digger"})
			f.see(childOf(r, "c"), 4, "", observed.Asked{Request: "q", Kind: agent.Input})
			tell(f, r)
			// Nothing that was open in it is lost, nor what runs inside it.
			f.want("agent-1#1 working", "agent-2#1 working", "agent-3#2 permission", "agent-4#2 input")
			by, in := f.place("agent-3")
			if by != "agent-1" || in != turnOf("agent-2", 1) {
				t.Errorf("started by %q inside %+v", by, in)
			}
			if _, in := f.place("agent-4"); in.Execution != (agent.ExecutionID{Agent: "agent-3", Number: 2}) || in.Turn != 1 {
				t.Errorf("its own child is inside %+v", in)
			}
			f.see(b, 6, "", observed.ToolEnded{Call: "y"})
			f.see(childOf(r, "c"), 6, "", observed.Settled{Request: "q"})
			f.want("agent-1#1 working", "agent-2#1 working", "agent-3#2 working", "agent-4#2 working")
			f.see(childOf(r, "a"), 7, "", observed.Ended{Reason: agent.Stopped})
			f.want("agent-1#1 working", "agent-2#1 exited", "agent-3#2 exited", "agent-4#2 exited")
		})
	}
}

func TestAParentCanBeHeardOfAfterItsChild(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	b := childOf(r, "b")
	b.Parent = "a"
	f.see(r, 1, "t1", observed.PromptTaken{})
	f.see(b, 3, "", observed.Began{Kind: "explorer"})
	if got := f.l.Details("agent-2").Kind; got != "explorer" {
		t.Errorf("it is a %q", got)
	}
	f.see(childOf(r, "a"), 2, "", observed.Began{})
	if _, in := f.place("agent-2"); in != turnOf("agent-3", 1) {
		t.Errorf("inside %+v, want its parent's turn", in)
	}

	// Or only once that is gone.
	f = start(t)
	f.see(r, 1, "t1", observed.PromptTaken{})
	f.see(b, 3, "", observed.Began{})
	if _, err := f.l.Observe(observed.Observation{Who: childOf(r, "a"), At: at(4), What: observed.Ended{Reason: agent.Stopped}}); err != ErrLate {
		t.Fatal(err)
	}
	f.want("agent-1#1 working", "agent-2#1 exited")
	c := childOf(r, "c")
	c.Parent = "a"
	f.refuse(ErrLate, c, 3.5, "", observed.Began{})
}

func TestNonsenseOfWhoseAChildIsDoesNoHarm(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	a, b := childOf(r, "a"), childOf(r, "b")
	a.Parent, b.Parent = "b", "a"
	f.see(r, 1, "t1", observed.PromptTaken{})
	f.see(a, 2, "", observed.Began{})
	f.see(b, 3, "", observed.Began{})
	f.see(a, 4, "", observed.ToolBegan{Call: "x"})
	f.see(a, 5, "", observed.ChildDescribed{Child: "a"})
	f.see(a, 6, "", observed.Ended{Reason: agent.Stopped})
	f.want("agent-1#1 working", "agent-2#1 exited", "agent-3#1 exited")
}

// A child that begins again may name anyone as its parent, itself and those below
// it included. It keeps the one it had.
func TestAChildThatBeginsAgainIsNotBelowItself(t *testing.T) {
	t.Parallel()
	said := func(o observed.Origin, parent string) observed.Origin { o.Parent = parent; return o }
	for name, parent := range map[string]string{"itself": "a", "its child": "b", "its child's child": "c"} {
		t.Run(name, func(t *testing.T) {
			f, r := lineage(t)
			a := childOf(r, "a")
			f.see(said(childOf(r, "b"), "a"), 3, "", observed.Began{})
			f.see(said(childOf(r, "c"), "b"), 4, "", observed.Began{})
			f.see(a, 5, "", observed.Ended{Reason: agent.Finished})
			f.see(said(a, parent), 6, "", observed.Began{})
			f.want("agent-1#1 working", "agent-2#2 working", "agent-3#1 exited", "agent-4#1 exited")
			if _, in := f.place("agent-2"); in != turnOf("agent-1", 1) {
				t.Errorf("inside %+v, want the lead's turn", in)
			}
			if got := f.l.Children("agent-1"); !slices.Equal(got, []agent.ID{"agent-2"}) {
				t.Errorf("the lead has %v", got)
			}
			f.see(a, 7, "", observed.Ended{Reason: agent.Stopped})
			f.want("agent-1#1 working", "agent-2#2 exited", "agent-3#1 exited", "agent-4#1 exited")
		})
	}
}

// Nor is one below a child that named it before it was known itself.
func TestAParentThatComesAfterItsChildEndedIsNotBelowThat(t *testing.T) {
	t.Parallel()
	f, r := lineage(t)
	b, c := childOf(r, "b"), childOf(r, "c")
	b.Parent, c.Parent = "c", "b"
	f.see(b, 3, "", observed.Began{})
	f.see(b, 4, "", observed.Ended{Reason: agent.Finished})
	f.see(c, 5, "", observed.Began{})
	f.see(c, 6, "", observed.Ended{Reason: agent.Stopped})
	f.want("agent-1#1 working", "agent-2#1 working", "agent-3#1 exited", "agent-4#1 exited")
}

// Such as where floe is first heard of in the middle of a turn. Nothing would
// tell of the child again if it was cut short.
func TestAChildThatIsWaitedForDoesNotOutliveTheNextTurn(t *testing.T) {
	t.Parallel()
	for name, next := range map[string][]observed.Claim{
		"a turn":              {observed.PromptTaken{}, observed.TurnEnded{How: agent.Interrupted}},
		"only the end of one": {observed.TurnEnded{How: agent.Interrupted}},
		"a state":             {observed.NowIs{Status: agent.StatusWorking}, observed.NowIs{Status: agent.StatusIdle}},
		"rest again":          {observed.NowIs{Status: agent.StatusIdle}},
	} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			r := robot(1, "c1")
			f.see(r, 1, "", observed.Began{})
			f.see(childOf(r, "a"), 2, "", observed.Began{})
			f.see(r, 2, "", observed.ChildDescribed{Child: "b", Details: observed.Details{Background: true}})
			f.see(childOf(r, "b"), 2, "", observed.Began{})
			f.want("agent-1#1 idle", "agent-2#1 working", "agent-3#1 working")
			for i, what := range next {
				f.see(r, float64(3+i), "", what)
			}
			f.want("agent-1#1 idle", "agent-2#1 exited", "agent-3#1 working")
		})
	}
	t.Run("missed", func(t *testing.T) {
		f := start(t)
		r := robot(1, "c1")
		f.see(r, 1, "", observed.Began{})
		f.see(childOf(r, "a"), 2, "", observed.Began{})
		f.see(r, 3, "t1", observed.PromptTaken{})
		f.see(r, 4, "t2", observed.PromptTaken{})
		f.want("agent-1#1 working", "agent-2#1 exited")
	})
	t.Run("how the last one ended", func(t *testing.T) {
		f := start(t)
		r := robot(1, "c1")
		f.see(r, 1, "", observed.PromptTaken{})
		f.see(r, 2, "", observed.TurnEnded{How: agent.EndUnknown})
		f.see(childOf(r, "a"), 3, "", observed.Began{})
		f.see(r, 4, "", observed.TurnEnded{How: agent.Failed})
		f.want("agent-1#1 failed", "agent-2#1 exited")
	})
	t.Run("late", func(t *testing.T) {
		f := start(t)
		r := robot(1, "c1")
		f.see(r, 1, "", observed.Began{})
		f.see(childOf(r, "a"), 5, "", observed.Began{})
		f.refuse(ErrLate, r, 4, "", observed.TurnEnded{How: agent.Completed})
		f.want("agent-1#1 idle", "agent-2#1 working")
	})
}

// deep has the child "a" start "b" in the background, both of which go on.
func deep(t *testing.T) (*fixture, observed.Origin) {
	f, r := lineage(t)
	f.see(r, 2, "t1", observed.ChildDescribed{Child: "a", Details: observed.Details{Background: true}})
	f.see(childOf(r, "a"), 3, "", observed.ChildDescribed{Child: "b", Details: observed.Details{Background: true}})
	f.see(childOf(r, "b"), 3, "", observed.Began{})
	f.want("agent-1#1 working", "agent-2#2 working", "agent-3#1 working")
	return f, r
}

func TestABackgroundChildOutlivesAParentThatFinished(t *testing.T) {
	t.Parallel()
	f, r := deep(t)
	f.see(childOf(r, "a"), 4, "", observed.Ended{Reason: agent.Finished})
	f.see(r, 5, "t1", observed.TurnEnded{How: agent.Completed})
	f.want("agent-1#1 idle", "agent-2#2 exited", "agent-3#1 working")
	if got := f.l.TeamStatus("agent-1").State; got != agent.TeamWorking {
		t.Errorf("team = %v, want working", got)
	}
	// Forgotten, its parent takes nothing with it.
	if err := f.l.Retire("agent-2"); err != nil {
		t.Fatal(err)
	}
	if got := f.l.Children("agent-1"); !slices.Equal(got, []agent.ID{"agent-3"}) {
		t.Errorf("the lead has %v", got)
	}

	// One that was stopped may never say what became of its children.
	f, r = deep(t)
	f.see(childOf(r, "a"), 4, "", observed.Ended{Reason: agent.Stopped})
	f.want("agent-1#1 working", "agent-2#2 exited", "agent-3#1 exited")
	f.see(childOf(r, "b"), 5, "", observed.ToolBegan{Call: "x"})
	f.want("agent-1#1 working", "agent-2#2 exited", "agent-3#2 working")
}

func TestTheChildrenLeftAreThoseOfWhoeverSaysSo(t *testing.T) {
	t.Parallel()
	left := func(ids ...string) observed.ChildrenLeft { return observed.ChildrenLeft{Running: ids} }
	f, r := deep(t)
	f.see(r, 4, "t1", left("a")) // which says nothing of a's own
	f.want("agent-1#1 working", "agent-2#2 working", "agent-3#1 working")
	f.see(childOf(r, "a"), 5, "", left())
	f.want("agent-1#1 working", "agent-2#2 working", "agent-3#1 exited")

	f, r = deep(t)
	f.see(r, 4, "t1", left("b")) // it goes on without its parent
	f.want("agent-1#1 working", "agent-2#2 exited", "agent-3#1 working")
	f.see(r, 5, "t1", left()) // with no one else to speak for it
	f.want("agent-1#1 working", "agent-2#2 exited", "agent-3#1 exited")

	f, r = deep(t)
	f.see(r, 4, "t1", left())
	f.want("agent-1#1 working", "agent-2#2 exited", "agent-3#1 exited")

	// One that is waited for shows that its parent runs.
	f, r = lineage(t)
	b := childOf(r, "b")
	b.Parent = "a"
	f.see(b, 3, "", observed.Began{})
	f.see(r, 4, "t1", left("b"))
	f.want("agent-1#1 working", "agent-2#1 working", "agent-3#1 working")
}

func TestWhatIsSaidOfWhoWaitsGoesForAllBelow(t *testing.T) {
	t.Parallel()
	f, r := deep(t)
	b := childOf(r, "b")
	f.see(b, 4, "", observed.Asked{Kind: agent.Permission, Text: "Run it?"})
	f.see(r, 5, "t1", observed.StillWaits{Kind: agent.Permission})
	f.see(childOf(r, "a"), 5, "", observed.StillWaits{Kind: agent.Permission})
	f.want("agent-1#1 working", "agent-2#2 working", "agent-3#1 permission")
	f.see(observed.Origin{Window: "w1"}, 6, "", observed.NobodyWaits{})
	f.want("agent-1#1 working", "agent-2#2 working", "agent-3#1 working")
}
