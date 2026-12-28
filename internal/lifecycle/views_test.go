package lifecycle

import (
	"github.com/thomassbooth/floe/internal/observed"
	"slices"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
)

func TestTheOpenCallsOfAnAgentHaveTheirHarnesssIDs(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "", observed.Began{})
	id := f.l.In("w1")[0]
	if got := f.l.Calls(id); len(got) != 0 {
		t.Fatalf("calls %q before any", got)
	}
	f.see(r, 2, "t1", observed.ToolBegan{Call: "x"})
	f.see(r, 3, "t1", observed.ToolEnded{Call: "x"})
	// The harness counts anew.
	f.see(r, 4, "t1", observed.ToolBegan{Call: "y"})
	f.see(r, 5, "t1", observed.ToolBegan{Call: "x"})
	if got := f.l.Calls(id); !slices.Equal(got, []agent.ToolCallID{"y", "x"}) {
		t.Fatalf("calls %q", got)
	}
	f.see(r, 6, "t1", observed.TurnEnded{How: agent.Completed})
	if got := f.l.Calls(id); len(got) != 0 {
		t.Fatalf("calls %q after the turn", got)
	}
}

// Not every harness tells which call began, though it does of one it asks about.
func TestACallThatIsAskedAboutIsOpenUntilThatIsSettled(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", observed.ToolBegan{Call: "x"})
	id := f.l.In("w1")[0]
	f.see(r, 2, "t1", observed.Asked{Request: "1", Kind: agent.Permission, Call: "x"})
	f.see(r, 3, "t1", observed.Asked{Request: "2", Kind: agent.Permission, Call: "y"})
	if got := f.l.Calls(id); !slices.Equal(got, []agent.ToolCallID{"x", "y"}) {
		t.Fatalf("calls %q", got)
	}
	f.see(r, 4, "t1", observed.Settled{Request: "2"})
	if got := f.l.Calls(id); !slices.Equal(got, []agent.ToolCallID{"x"}) {
		t.Fatalf("calls %q once it is settled", got)
	}
}

func TestAnAnswerCanBeAboutACall(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", observed.ToolBegan{Call: "x", Mark: "m"})
	f.see(r, 2, "t1", observed.ToolBegan{Call: "y"})
	f.see(r, 3, "t1", observed.Asked{Request: "1", Kind: agent.Permission, Mark: "m"})
	f.see(r, 4, "t1", observed.Asked{Request: "2", Kind: agent.Permission, Call: "y"})
	f.see(r, 5, "", observed.Settled{Call: "y"})
	a, _ := f.l.Agent(f.l.In("w1")[0])
	if len(a.Execution.Requests) != 1 || len(f.l.Calls(a.ID)) != 2 {
		t.Fatalf("want one request less and both calls open: %+v", a.Execution)
	}
	f.refuse(ErrLate, r, 6, "", observed.Settled{Call: "y"})
	f.see(r, 7, "", observed.Settled{Call: "x"})
	f.want("agent-1#1 working")
	// One that does not say what it is about may be about any.
	f.see(r, 8, "t1", observed.Asked{Kind: agent.Input})
	f.see(r, 9, "", observed.Settled{Call: "x"})
	f.want("agent-1#1 working")
}

func TestEveryAgentInAWindowIsKnownAsItsHarnessKnowsIt(t *testing.T) {
	t.Parallel()
	f := start(t)
	outer := robot(1, "c1")
	f.see(outer, 1, "t1", observed.PromptTaken{})
	f.see(childOf(outer, "k"), 2, "", observed.Began{})
	inner := robot(2, "c2")
	inner.Outer = []observed.Process{pid(1)}
	f.see(inner, 3, "", observed.Began{})

	all := f.l.AllIn("w1")
	if len(all) != 3 || len(f.l.AllIn("w2")) != 0 {
		t.Fatalf("in the window: %q", all)
	}
	for i, want := range []struct{ conversation, child string }{{"c1", ""}, {f.l.Conversation(all[1]), "k"}, {"c2", ""}} {
		if c, k := f.l.Conversation(all[i]), f.l.ChildID(all[i]); c != want.conversation || k != want.child {
			t.Errorf("%s: conversation %q, child %q", all[i], c, k)
		}
	}
	if f.l.RunByAnother(outer) || !f.l.RunByAnother(inner) || f.l.RunByAnother(robot(9, "c9")) {
		t.Error("only the inner one is run by another")
	}
	f.see(f.l.Origin(all[2]), 4, "", observed.Ended{Reason: agent.Finished})
	f.want("agent-1#1 working", "agent-2#1 working", "agent-3#1 exited")
	if f.l.RunByAnother(inner) {
		t.Error("it is gone")
	}
}

func TestAFailureIsOverWithTheNextTurnOrConversation(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", observed.PromptTaken{})
	id := f.l.In("w1")[0]
	want := func(why string, failed bool) {
		t.Helper()
		if gotWhy, got := f.l.Failure(id); got != failed || gotWhy.Why != why {
			t.Fatalf("failure %+v, %v; want %q, %v", gotWhy, got, why, failed)
		}
	}
	want("", false)
	f.see(r, 2, "t1", observed.TurnEnded{How: agent.Failed, Why: "overloaded"})
	want("overloaded", true)
	f.see(r, 3, "", observed.Began{}) // the same conversation, as after it was compacted
	want("overloaded", true)
	f.see(r, 4, "t2", observed.PromptTaken{})
	want("", false)
	f.see(r, 5, "t2", observed.TurnEnded{How: agent.Failed})
	want("", true)
	f.see(robot(1, "c2"), 6, "", observed.Began{})
	want("", false)
	f.see(robot(1, "c2"), 7, "t3", observed.PromptTaken{})
	f.see(robot(1, "c2"), 8, "t3", observed.TurnEnded{How: agent.Failed, Why: "again"})
	want("again", true)
}

func TestAFailuresKindIsKeptAsItWasSaid(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", observed.PromptTaken{})
	id := f.l.In("w1")[0]
	end := observed.TurnEnded{How: agent.Failed, Why: "used up", Kind: agent.Limited, Resets: at(500)}
	f.see(r, 2, "t1", end)
	want := agent.Failure{Why: "used up", Kind: agent.Limited, Resets: at(500)}
	if got, _ := f.l.Failure(id); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	f.see(r, 3, "t2", observed.PromptTaken{})
	f.see(r, 4, "t2", observed.TurnEnded{How: agent.Failed})
	if got, _ := f.l.Failure(id); got != (agent.Failure{}) {
		t.Fatalf("the next failure says nothing of itself, but is %+v", got)
	}
}

func TestARequestIsFoundByItsHarnesssName(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", observed.ToolBegan{Call: "x"})
	f.see(r, 2, "t1", observed.Asked{Request: "1", Kind: agent.Permission, Call: "x", Text: "one"})
	f.see(r, 3, "t1", observed.Asked{Request: "2", Kind: agent.Permission, Call: "x", Text: "two"})
	f.see(childOf(r, "k"), 4, "", observed.Began{})
	f.see(childOf(r, "k"), 5, "", observed.Asked{Request: "1", Kind: agent.Input, Text: "of the subagent"})
	about := func(who observed.Origin, name agent.RequestID) string {
		need, ok := f.l.Asking(who, name)
		if !ok {
			return ""
		}
		return string(need.Agent) + " " + need.Request.Text
	}
	lead := string(f.l.In("w1")[0])
	if got := []string{about(r, "1"), about(r, "2"), about(childOf(r, "k"), "1")}; got[0] != lead+" one" || got[1] != lead+" two" ||
		got[2] == lead+" of the subagent" || got[2] == "" {
		t.Errorf("found %q", got)
	}
	f.see(r, 6, "", observed.Settled{Request: "1"})
	for name, got := range map[string]string{
		"settled": about(r, "1"), "unknown": about(r, "3"), "no name": about(r, ""),
		"of an unknown subagent": about(childOf(r, "z"), "1"), "of another process": about(robot(2, "c1"), "2"),
	} {
		if got != "" {
			t.Errorf("%s: found %q", name, got)
		}
	}
}
