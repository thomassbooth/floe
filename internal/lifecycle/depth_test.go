package lifecycle

import (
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
func lineage(t *testing.T) (*fixture, Origin) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", PromptTaken{})
	f.see(r.childOf("a"), 2, "", Began{Kind: "planner"})
	return f, r
}

func TestAChildIsThatOfTheOneThatAnnouncedIt(t *testing.T) {
	f, r := lineage(t)
	a, b := r.childOf("a"), r.childOf("b")
	f.see(a, 3, "", ToolBegan{Call: "x"})
	f.see(a, 3, "", ChildAnnounced{Details{Call: "x", Kind: "explorer", About: "Find the bug"}})
	f.see(b, 4, "", Began{Kind: "explorer"})
	if by, in := f.place("agent-3"); by != "agent-2" || in != turnOf("agent-2", 1) {
		t.Errorf("started by %q inside %+v, want agent-2 and its turn", by, in)
	}
	if got := f.l.Details("agent-3").About; got != "Find the bug" {
		t.Errorf("about %q", got)
	}
	if got, want := f.l.Children("agent-1"), []agent.ID{"agent-2", "agent-3"}; !slices.Equal(got, want) {
		t.Errorf("the lead has %v, want %v", got, want)
	}
	f.see(b, 5, "", Asked{Request: "q", Kind: agent.Permission})
	if got := f.l.TeamStatus("agent-1"); got.State != agent.TeamWaiting || got.Needs[0].Agent != "agent-3" {
		t.Errorf("team = %+v, want waiting on agent-3", got)
	}
	f.see(a, 6, "", Ended{agent.Stopped})
	f.want("agent-1#1 working", "agent-2#1 exited", "agent-3#1 exited")
}

func TestAParentThatIsInDoubtIsTheLead(t *testing.T) {
	announce := ChildAnnounced{Details{Kind: "explorer", About: "Find it"}}
	for name, others := range map[string][]string{
		"the lead or a child": {""}, "two children": {"c"}, "one of no kind": {"untyped"},
	} {
		t.Run(name, func(t *testing.T) {
			f, r := lineage(t)
			f.see(r.childOf("c"), 2, "", Began{Kind: "planner"})
			f.see(r.childOf("a"), 3, "", announce)
			switch others[0] {
			case "untyped":
				f.see(r, 3, "t1", ChildAnnounced{Details{About: "Look"}})
			case "":
				f.see(r, 3, "t1", ChildAnnounced{Details{Kind: "explorer", About: "Map it"}})
			default:
				f.see(r.childOf(others[0]), 3, "", announce)
			}
			// Nor does what is left over then tell whose the next one is.
			for _, id := range []agent.ID{"agent-4", "agent-5"} {
				f.see(r.childOf(string(id)), 4, "", Began{Kind: "explorer"})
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
		f.see(r.childOf("a"), 3, "", ChildAnnounced{Details{Kind: "writer"}})
		f.see(r.childOf("b"), 4, "", Began{Kind: "explorer"})
		if by, _ := f.place("agent-3"); by != "agent-1" {
			t.Errorf("started by %q, want the lead", by)
		}
	})
}

func TestACallSaysWhoseAChildIs(t *testing.T) {
	f, r := lineage(t)
	f.see(r, 3, "t1", ChildAnnounced{Details{Call: "x", Kind: "explorer", About: "Map it"}})
	f.see(r.childOf("a"), 3, "", ChildAnnounced{Details{Call: "y", Kind: "explorer", About: "Find it"}})
	f.see(r.childOf("b"), 4, "", Began{Kind: "explorer", Call: "y"})
	if by, _ := f.place("agent-3"); by != "agent-2" || f.l.Details("agent-3").About != "Find it" {
		t.Errorf("started by %q", by)
	}
}

func TestAHarnessCanSayWhoseAChildIs(t *testing.T) {
	f, r := lineage(t)
	b, c := r.childOf("b"), r.childOf("c")
	b.Parent, c.Parent = "a", "c1"
	// What the others announced plays no part then.
	f.see(r, 3, "t1", ChildAnnounced{Details{Kind: "explorer", About: "Map it"}})
	f.see(b, 4, "", Began{Kind: "explorer"})
	f.see(r.childOf("a"), 4, "", ChildAnnounced{Details{Kind: "explorer", About: "Find it"}})
	f.see(c, 5, "", Began{Kind: "explorer"})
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
	said := func(o Origin) Origin { o.Parent = "a"; return o }
	for name, tell := range map[string]func(*fixture, Origin){
		"by the parent": func(f *fixture, r Origin) {
			f.see(r.childOf("a"), 5, "", ChildDescribed{Child: "b", Details: Details{Kind: "explorer", About: "Find it"}})
		},
		"by itself": func(f *fixture, r Origin) { f.see(said(r.childOf("b")), 5, "", ToolBegan{Call: "z"}) },
	} {
		t.Run(name, func(t *testing.T) {
			f, r := lineage(t)
			b := r.childOf("b")
			f.see(b, 3, "", Began{Kind: "explorer"})
			f.see(b, 4, "", ToolBegan{Call: "y"})
			f.see(b, 4, "", Asked{Request: "q", Kind: agent.Permission, Call: "y"})
			f.see(b, 4, "", ChildAnnounced{Details{Kind: "digger", About: "Dig"}})
			f.see(r.childOf("c"), 4, "", Began{Kind: "digger"})
			f.see(r.childOf("c"), 4, "", Asked{Request: "q", Kind: agent.Input})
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
			f.see(b, 6, "", ToolEnded{"y"})
			f.see(r.childOf("c"), 6, "", Settled{Request: "q"})
			f.want("agent-1#1 working", "agent-2#1 working", "agent-3#2 working", "agent-4#2 working")
			f.see(r.childOf("a"), 7, "", Ended{agent.Stopped})
			f.want("agent-1#1 working", "agent-2#1 exited", "agent-3#2 exited", "agent-4#2 exited")
		})
	}
}

func TestAParentCanBeHeardOfAfterItsChild(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	b := r.childOf("b")
	b.Parent = "a"
	f.see(r, 1, "t1", PromptTaken{})
	f.see(b, 3, "", Began{Kind: "explorer"})
	if got := f.l.Details("agent-2").Kind; got != "explorer" {
		t.Errorf("it is a %q", got)
	}
	f.see(r.childOf("a"), 2, "", Began{})
	if _, in := f.place("agent-2"); in != turnOf("agent-3", 1) {
		t.Errorf("inside %+v, want its parent's turn", in)
	}

	// Or only once that is gone.
	f = start(t)
	f.see(r, 1, "t1", PromptTaken{})
	f.see(b, 3, "", Began{})
	if _, err := f.l.Observe(Observation{Who: r.childOf("a"), At: at(4), What: Ended{agent.Stopped}}); err != ErrLate {
		t.Fatal(err)
	}
	f.want("agent-1#1 working", "agent-2#1 exited")
	c := r.childOf("c")
	c.Parent = "a"
	f.refuse(ErrLate, c, 3.5, "", Began{})
}

func TestNonsenseOfWhoseAChildIsDoesNoHarm(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	a, b := r.childOf("a"), r.childOf("b")
	a.Parent, b.Parent = "b", "a"
	f.see(r, 1, "t1", PromptTaken{})
	f.see(a, 2, "", Began{})
	f.see(b, 3, "", Began{})
	f.see(a, 4, "", ToolBegan{Call: "x"})
	f.see(a, 5, "", ChildDescribed{Child: "a"})
	f.see(a, 6, "", Ended{agent.Stopped})
	f.want("agent-1#1 working", "agent-2#1 exited", "agent-3#1 exited")
}

// A child that begins again may name anyone as its parent, itself and those below
// it included. It keeps the one it had.
func TestAChildThatBeginsAgainIsNotBelowItself(t *testing.T) {
	said := func(o Origin, parent string) Origin { o.Parent = parent; return o }
	for name, parent := range map[string]string{"itself": "a", "its child": "b", "its child's child": "c"} {
		t.Run(name, func(t *testing.T) {
			f, r := lineage(t)
			a := r.childOf("a")
			f.see(said(r.childOf("b"), "a"), 3, "", Began{})
			f.see(said(r.childOf("c"), "b"), 4, "", Began{})
			f.see(a, 5, "", Ended{agent.Finished})
			f.see(said(a, parent), 6, "", Began{})
			f.want("agent-1#1 working", "agent-2#2 working", "agent-3#1 exited", "agent-4#1 exited")
			if _, in := f.place("agent-2"); in != turnOf("agent-1", 1) {
				t.Errorf("inside %+v, want the lead's turn", in)
			}
			if got := f.l.Children("agent-1"); !slices.Equal(got, []agent.ID{"agent-2"}) {
				t.Errorf("the lead has %v", got)
			}
			f.see(a, 7, "", Ended{agent.Stopped})
			f.want("agent-1#1 working", "agent-2#2 exited", "agent-3#1 exited", "agent-4#1 exited")
		})
	}
}

// Nor is one below a child that named it before it was known itself.
func TestAParentThatComesAfterItsChildEndedIsNotBelowThat(t *testing.T) {
	f, r := lineage(t)
	b, c := r.childOf("b"), r.childOf("c")
	b.Parent, c.Parent = "c", "b"
	f.see(b, 3, "", Began{})
	f.see(b, 4, "", Ended{agent.Finished})
	f.see(c, 5, "", Began{})
	f.see(c, 6, "", Ended{agent.Stopped})
	f.want("agent-1#1 working", "agent-2#1 working", "agent-3#1 exited", "agent-4#1 exited")
}

// Such as where floe is first heard of in the middle of a turn. Nothing would
// tell of the child again if it was cut short.
func TestAChildThatIsWaitedForDoesNotOutliveTheNextTurn(t *testing.T) {
	for name, next := range map[string][]Claim{
		"a turn":              {PromptTaken{}, TurnEnded{How: agent.Interrupted}},
		"only the end of one": {TurnEnded{How: agent.Interrupted}},
		"a state":             {NowIs{Status: agent.StatusWorking}, NowIs{Status: agent.StatusIdle}},
		"rest again":          {NowIs{Status: agent.StatusIdle}},
	} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			r := robot(1, "c1")
			f.see(r, 1, "", Began{})
			f.see(r.childOf("a"), 2, "", Began{})
			f.see(r, 2, "", ChildDescribed{Child: "b", Details: Details{Background: true}})
			f.see(r.childOf("b"), 2, "", Began{})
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
		f.see(r, 1, "", Began{})
		f.see(r.childOf("a"), 2, "", Began{})
		f.see(r, 3, "t1", PromptTaken{})
		f.see(r, 4, "t2", PromptTaken{})
		f.want("agent-1#1 working", "agent-2#1 exited")
	})
	t.Run("how the last one ended", func(t *testing.T) {
		f := start(t)
		r := robot(1, "c1")
		f.see(r, 1, "", PromptTaken{})
		f.see(r, 2, "", TurnEnded{How: agent.EndUnknown})
		f.see(r.childOf("a"), 3, "", Began{})
		f.see(r, 4, "", TurnEnded{How: agent.Failed})
		f.want("agent-1#1 failed", "agent-2#1 exited")
	})
	t.Run("late", func(t *testing.T) {
		f := start(t)
		r := robot(1, "c1")
		f.see(r, 1, "", Began{})
		f.see(r.childOf("a"), 5, "", Began{})
		f.refuse(ErrLate, r, 4, "", TurnEnded{How: agent.Completed})
		f.want("agent-1#1 idle", "agent-2#1 working")
	})
}

// deep has the child "a" start "b" in the background, both of which go on.
func deep(t *testing.T) (*fixture, Origin) {
	f, r := lineage(t)
	f.see(r, 2, "t1", ChildDescribed{Child: "a", Details: Details{Background: true}})
	f.see(r.childOf("a"), 3, "", ChildDescribed{Child: "b", Details: Details{Background: true}})
	f.see(r.childOf("b"), 3, "", Began{})
	f.want("agent-1#1 working", "agent-2#2 working", "agent-3#1 working")
	return f, r
}

func TestABackgroundChildOutlivesAParentThatFinished(t *testing.T) {
	f, r := deep(t)
	f.see(r.childOf("a"), 4, "", Ended{agent.Finished})
	f.see(r, 5, "t1", TurnEnded{How: agent.Completed})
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
	f.see(r.childOf("a"), 4, "", Ended{agent.Stopped})
	f.want("agent-1#1 working", "agent-2#2 exited", "agent-3#1 exited")
	f.see(r.childOf("b"), 5, "", ToolBegan{Call: "x"})
	f.want("agent-1#1 working", "agent-2#2 exited", "agent-3#2 working")
}

func TestTheChildrenLeftAreThoseOfWhoeverSaysSo(t *testing.T) {
	left := func(ids ...string) ChildrenLeft { return ChildrenLeft{Running: ids} }
	f, r := deep(t)
	f.see(r, 4, "t1", left("a")) // which says nothing of a's own
	f.want("agent-1#1 working", "agent-2#2 working", "agent-3#1 working")
	f.see(r.childOf("a"), 5, "", left())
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
	b := r.childOf("b")
	b.Parent = "a"
	f.see(b, 3, "", Began{})
	f.see(r, 4, "t1", left("b"))
	f.want("agent-1#1 working", "agent-2#1 working", "agent-3#1 working")
}

func TestWhatIsSaidOfWhoWaitsGoesForAllBelow(t *testing.T) {
	f, r := deep(t)
	b := r.childOf("b")
	f.see(b, 4, "", Asked{Kind: agent.Permission, Text: "Run it?"})
	f.see(r, 5, "t1", StillWaits{Kind: agent.Permission})
	f.see(r.childOf("a"), 5, "", StillWaits{Kind: agent.Permission})
	f.want("agent-1#1 working", "agent-2#2 working", "agent-3#1 permission")
	f.see(Origin{Window: "w1"}, 6, "", NobodyWaits{})
	f.want("agent-1#1 working", "agent-2#2 working", "agent-3#1 working")
}
