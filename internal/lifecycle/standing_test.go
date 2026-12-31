package lifecycle

import (
	"reflect"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/observed"
)

func (f *fixture) upgraded() *fixture { return &fixture{t: f.t, l: passedOn(f.t, f.l)} }

func TestAnotherLifecycleGoesOnWithAllThatIsOpen(t *testing.T) {
	t.Parallel()
	f := start(t)
	lead, kid := robot(1, "c1"), childOf(robot(1, "c1"), "k")
	f.see(robot(9, "gone"), 1, "", observed.Began{})
	f.see(robot(9, "gone"), 2, "", observed.Ended{Reason: agent.Finished})
	f.see(lead, 3, "t1", observed.PromptTaken{})
	f.see(lead, 3.5, "", observed.Prompted{Text: "fix it"})
	f.see(lead, 4, "t1", observed.ChildAnnounced{Details: observed.Details{Call: "x1", Kind: "critic", About: "Looking"}})
	f.see(kid, 5, "", observed.Began{Kind: "critic"})
	f.see(childOf(lead, "deep"), 6, "", observed.Began{})
	f.see(lead, 7, "t1", observed.ToolBegan{Call: "x2", Tool: "shell", Mark: "ls"})
	f.see(lead, 8, "t1", observed.Asked{Kind: agent.Permission, Text: "ls?", Mark: "ls"})
	f.see(kid, 9, "", observed.Asked{Request: "q", Kind: agent.Input, Text: "Which?"})
	f.see(hosted(2, "s1"), 10, "", observed.Began{})
	f.see(hosted(2, "s2"), 11, "", observed.PromptTaken{})
	f.see(hosted(2, "s2"), 12, "", observed.TurnEnded{How: agent.Failed, Why: "overloaded", Kind: agent.Passing, Waits: true})

	next := f.upgraded()
	want, made := f.l.Standing()
	got, madeNext := next.l.Standing()
	for i := range want {
		// It may have missed what became of these.
		want[i].Tells.EndsUnsaid = want[i].Turn.State == agent.Active
		want[i].Tells.AnswersUnsaid = len(want[i].Requests) > 0
	}
	if !reflect.DeepEqual(got, want) || made != madeNext {
		t.Errorf("it stands at\n%+v\nnot at\n%+v", got, want)
	}
	if need, ok := next.l.Asking(kid, "q"); !ok || need.Request.Text != "Which?" {
		t.Errorf("it does not know what was asked: %+v", need)
	}
	if len(next.l.Children("agent-2")) != 2 || next.l.Details("agent-3").About != "Looking" || next.l.Prompt("agent-2") != "fix it" {
		t.Errorf("it does not know the children: %v, %+v", next.l.Children("agent-2"), next.l.Details("agent-3"))
	}
	next.see(lead, 13, "t1", observed.ToolEnded{Call: "x2"})
	next.see(kid, 13, "", observed.Settled{Request: "q"})
	next.want("agent-2#1 working", "agent-3#1 working", "agent-4#1 working", "agent-5#1 idle", "agent-6#1 failed")
	next.refuse(ErrLate, hosted(2, "s2"), 11.5, "", observed.ToolBegan{Call: "y"})
	next.see(lead, 14, "t1", observed.TurnEnded{How: agent.Completed})
	next.see(robot(3, "c3"), 15, "", observed.Began{})
	next.want("agent-2#1 idle", "agent-3#1 exited", "agent-4#1 exited", "agent-5#1 idle", "agent-6#1 failed", "agent-7#1 idle")
}

func TestNoLifecycleGoesOnFromWhatCannotBe(t *testing.T) {
	t.Parallel()
	at := func(id agent.ID) agent.Place { return agent.Place{Execution: agent.ExecutionID{Agent: id, Number: 1}} }
	for name, agents := range map[string][]observed.Standing{
		"one inside none":   {{Agent: "a", Execution: 1, Inside: at("b")}},
		"two in each other": {{Agent: "a", Execution: 1, Inside: at("b")}, {Agent: "b", Execution: 1, Inside: at("a")}},
		"a child of none":   {{Agent: "a", Execution: 1, Lead: "b", Parent: "b"}},
		"the same twice":    {{Agent: "a", Execution: 1}, {Agent: "a", Execution: 2}},
		"an endless turn":   {{Agent: "a", Execution: 1, Turn: observed.StandingTurn{Number: 1}}},
	} {
		if New().GoOn(agents, 2) == nil {
			t.Errorf("%s is taken for so", name)
		}
	}
}
