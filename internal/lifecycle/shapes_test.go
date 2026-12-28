package lifecycle

import (
	"github.com/thomassbooth/floe/internal/observed"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
)

// hosted is an agent of a harness that runs all of them in one process.
func hosted(process int, conversation string) observed.Origin {
	who := robot(process, conversation)
	who.Shared = true
	return who
}

// remote is an agent that runs where neither its process nor a window shows.
func remote(conversation string) observed.Origin {
	return observed.Origin{Conversation: conversation, Harness: "robot"}
}

func TestAgentsThatShareAProcessAreToldByConversation(t *testing.T) {
	t.Parallel()
	f := start(t)
	f.see(hosted(1, "c1"), 1, "t1", observed.PromptTaken{})
	f.see(hosted(1, "c2"), 2, "", observed.Began{})
	f.see(childOf(hosted(1, "c2"), "k"), 3, "", observed.Began{})
	f.want("agent-1#1 working", "agent-2#1 idle", "agent-3#1 working")
	// One that ends leaves the others be.
	f.see(hosted(1, "c2"), 4, "", observed.Ended{Reason: agent.Finished})
	f.want("agent-1#1 working", "agent-2#1 exited", "agent-3#1 exited")
	f.refuse(ErrLate, hosted(1, "c2"), 3, "t1", observed.PromptTaken{})
	// Its process still runs, so it can go on there.
	f.see(hosted(1, "c2"), 5, "t2", observed.PromptTaken{})
	f.want("agent-1#1 working", "agent-2#2 working", "agent-3#1 exited")
	// Without a conversation it could be either.
	nobody := hosted(1, "")
	f.refuse(ErrUnknown, nobody, 6, "", observed.PromptTaken{})
	f.refuse(ErrUnknown, childOf(nobody, "k"), 6, "", observed.Ended{Reason: agent.Finished})
}

func TestASharedProcessTakesAllItsAgentsWithIt(t *testing.T) {
	t.Parallel()
	for name, who := range map[string]observed.Origin{
		"said to be shared": {Process: pid(1), Shared: true},
		"just the process":  {Process: pid(1)},
	} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			f.see(hosted(1, "c1"), 1, "t1", observed.PromptTaken{})
			f.see(hosted(1, "c2"), 1, "", observed.Began{})
			f.see(hosted(2, "c3"), 1, "", observed.Began{})
			f.see(who, 2, "", observed.Ended{Reason: agent.Crashed})
			f.want("agent-1#1 exited", "agent-2#1 exited", "agent-3#1 idle")
			f.refuse(ErrLate, who, 2, "", observed.Ended{Reason: agent.Crashed})
			f.refuse(ErrLate, hosted(1, "c1"), 3, "t2", observed.PromptTaken{})
			f.refuse(ErrLate, hosted(1, "c9"), 3, "", observed.Began{})
			// Another process that takes up the conversation has the same agent.
			f.see(hosted(3, "c1"), 4, "", observed.Began{})
			f.want("agent-1#2 idle", "agent-2#1 exited", "agent-3#1 idle")
		})
	}
}

func TestAnAgentCanMoveBetweenSharedProcesses(t *testing.T) {
	t.Parallel()
	f := start(t)
	f.see(hosted(1, "c1"), 1, "", observed.Began{})
	f.see(hosted(1, "c1"), 2, "", observed.Ended{Reason: agent.Finished})
	f.see(hosted(2, "c1"), 3, "", observed.Began{})
	f.refuse(ErrLate, hosted(1, "c1"), 1.5, "t1", observed.PromptTaken{})
	f.see(hosted(2, "c1"), 4, "", observed.Ended{Reason: agent.Finished})
	f.see(hosted(1, "c1"), 5, "t2", observed.PromptTaken{})
	f.want("agent-1#3 working")
}

func TestAnUnseenAgentsEndIsRememberedWithoutAProcessOfItsOwn(t *testing.T) {
	t.Parallel()
	for name, who := range map[string]observed.Origin{"shared": hosted(1, "c1"), "remote": remote("c1")} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			f.refuse(ErrUnknown, who, 5, "", observed.Ended{Reason: agent.Finished})
			f.refuse(ErrUnknown, who, 4, "", observed.Ended{Reason: agent.Finished})
			f.refuse(ErrLate, who, 4.5, "", observed.Began{})
			f.refuse(ErrLate, who, 6, "", observed.ToolEnded{Call: "x"}) // it would take a beginning
			f.refuse(ErrLate, who, 2, "t1", observed.PromptTaken{})
			f.see(who, 6, "", observed.Began{})
			f.want("agent-1#1 idle")
			// The same goes for one that is forgotten.
			f.see(who, 7, "", observed.Ended{Reason: agent.Finished})
			if err := f.l.Retire("agent-1"); err != nil {
				t.Fatal(err)
			}
			f.refuse(ErrLate, who, 6.5, "t2", observed.PromptTaken{})
			f.see(who, 8, "t3", observed.PromptTaken{})
			f.want("agent-2#1 working")
		})
	}
}

func TestAConversationIsEnoughWhereNothingElseShows(t *testing.T) {
	t.Parallel()
	f := start(t)
	f.see(remote("c1"), 1, "", observed.Began{})
	f.see(remote("c2"), 2, "t1", observed.PromptTaken{})
	f.want("agent-1#1 idle", "agent-2#1 working")
	f.see(remote("c2"), 3, "", observed.Ended{Reason: agent.Finished})
	f.see(remote("c2"), 4, "t2", observed.PromptTaken{})
	f.want("agent-1#1 idle", "agent-2#2 working")
}

func TestHarnessesDoNotShareConversations(t *testing.T) {
	t.Parallel()
	f := start(t)
	other := remote("1")
	other.Harness = "android"
	f.see(remote("1"), 1, "t1", observed.PromptTaken{})
	f.see(other, 2, "", observed.Began{})
	f.want("agent-1#1 working", "agent-2#1 idle")
}

// A harness without IDs for its calls has the tool's name instead.
func TestACallCanHaveTheIDOfAnEarlierOne(t *testing.T) {
	t.Parallel()
	for _, turn := range []string{"t1", ""} {
		f := start(t)
		r := robot(1, "c1")
		tools := func() int { return len(f.l.Agents()[0].Execution.Turn.Tools) }
		f.see(r, 1, turn, observed.PromptTaken{})
		f.see(r, 2, turn, observed.ToolBegan{Call: "shell"})
		f.see(r, 3, turn, observed.ToolEnded{Call: "shell"})
		f.see(r, 4, turn, observed.ToolBegan{Call: "shell"})
		if tools() != 1 {
			t.Fatalf("turn %q: %d calls open, want the second", turn, tools())
		}
		f.see(r, 5, turn, observed.Asked{Kind: agent.Permission, Call: "shell"})
		f.refuse(ErrLate, r, 3, turn, observed.ToolEnded{Call: "shell"})
		f.refuse(ErrLate, r, 2, turn, observed.ToolBegan{Call: "shell"})
		f.want("agent-1#1 permission")
		f.see(r, 6, turn, observed.ToolEnded{Call: "shell"})
		f.want("agent-1#1 working")
		f.refuse(ErrLate, r, 3, turn, observed.ToolEnded{Call: "shell"})
		f.refuse(ErrLate, r, 4, turn, observed.ToolBegan{Call: "shell"})
		if tools() != 0 {
			t.Fatalf("turn %q: %d calls open, want none", turn, tools())
		}
	}
}

func TestARequestCanHaveTheIDOfAnEarlierOne(t *testing.T) {
	t.Parallel()
	for _, id := range []agent.RequestID{"1", ""} {
		f := start(t)
		r := robot(1, "c1")
		f.see(r, 1, "t1", observed.PromptTaken{})
		f.see(r, 2, "t1", observed.Asked{Request: id, Kind: agent.Input, Text: "Which?"})
		f.see(r, 3, "t1", observed.Settled{Request: id})
		f.see(r, 4, "t1", observed.Asked{Request: id, Kind: agent.Input, Text: "Which?"})
		f.want("agent-1#1 input")
		f.refuse(ErrLate, r, 3, "t1", observed.Settled{Request: id})
		f.see(r, 5, "t1", observed.Settled{Request: id})
		f.refuse(ErrLate, r, 4, "t1", observed.Asked{Request: id, Kind: agent.Input, Text: "Which?"})
		f.want("agent-1#1 working")
	}
}

func TestWithoutTurnIDsAnEndCanStillOvertakeItsPrompt(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 0, "", observed.Began{})
	f.refuse(ErrLate, r, 2, "", observed.TurnEnded{How: agent.Failed, Why: "overloaded"})
	f.see(r, 1, "", observed.PromptTaken{})
	f.want("agent-1#1 failed")
	f.see(r, 3, "", observed.PromptTaken{})
	f.want("agent-1#1 working")
	// This began before the turn that failed was over.
	f.refuse(ErrLate, r, 1.5, "", observed.ToolBegan{Call: "x"})
}

func TestAnAgentRunFromASharedProcessIsInsideWhatIsSure(t *testing.T) {
	t.Parallel()
	f := start(t)
	f.see(robot(1, "c1"), 1, "", observed.Began{})
	server := hosted(2, "c2")
	server.Outer = []observed.Process{pid(1)}
	f.see(server, 2, "", observed.Began{})
	// Any agent of the server may run it, but the server runs in the first.
	inner := robot(3, "c3")
	inner.Outer = []observed.Process{pid(2), pid(1)}
	f.see(inner, 3, "u1", observed.PromptTaken{})
	for i, want := range []agent.ID{"", "agent-1", "agent-1"} {
		if got := f.l.Agents()[i].Execution.Inside.Execution.Agent; got != want {
			t.Errorf("agent-%d is inside %q, want %q", i+1, got, want)
		}
	}
}

func TestAConversationIsKnownAgainOnceItsSharedProcessShows(t *testing.T) {
	t.Parallel()
	f := start(t)
	f.see(remote("c1"), 1, "", observed.Began{})
	f.see(hosted(1, "c1"), 2, "t1", observed.PromptTaken{})
	f.want("agent-1#1 working")
	f.see(observed.Origin{Process: pid(1), Shared: true}, 3, "", observed.Ended{Reason: agent.Finished})
	f.want("agent-1#1 exited")
	// An agent without a conversation is not taken for one of the server's.
	f.see(observed.Origin{Window: "w1"}, 4, "", observed.Began{})
	f.see(hosted(2, "c2"), 5, "t1", observed.PromptTaken{})
	f.want("agent-1#1 exited", "agent-2#1 idle", "agent-3#1 working")
}

func TestAForgottenAgentInAWindowStaysForgotten(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(0, "c1") // its process does not show
	f.see(r, 1, "", observed.Began{})
	f.see(r, 3, "", observed.Ended{Reason: agent.Finished})
	if err := f.l.Retire("agent-1"); err != nil {
		t.Fatal(err)
	}
	f.refuse(ErrLate, r, 2, "", observed.Began{})
	f.see(r, 4, "", observed.Began{})
	f.want("agent-2#1 idle")
}

func TestASharedProcessCanEndAfterSomeOfItsAgents(t *testing.T) {
	t.Parallel()
	f := start(t)
	f.see(hosted(1, "c1"), 1, "", observed.Began{})
	f.see(hosted(1, "c2"), 1, "", observed.Began{})
	f.see(hosted(1, "c1"), 2, "", observed.Ended{Reason: agent.Finished})
	f.see(hosted(1, ""), 3, "", observed.Ended{Reason: agent.Crashed})
	f.want("agent-1#1 exited", "agent-2#1 exited")
	if got := f.l.Agents()[0].Execution.Exit; got != agent.Finished {
		t.Errorf("the first exited %v, want it to stay finished", got)
	}
}

func TestAnUnnamedAnswerSettlesANamedRequest(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	ask := observed.Asked{Request: "q", Kind: agent.Permission}
	f.see(r, 1, "t1", observed.PromptTaken{})
	f.see(r, 2, "t1", ask)
	f.see(r, 4, "t1", ask)
	f.refuse(ErrLate, r, 3, "t1", observed.Settled{}) // from before it asked again
	f.see(r, 5, "t1", observed.Settled{})
	f.refuse(ErrLate, r, 4, "t1", ask)
	f.want("agent-1#1 working")
}

func TestARequestIsMatchedToItsCallByWhatBothSay(t *testing.T) {
	t.Parallel()
	began := observed.ToolBegan{Call: "x", Mark: "rm build"}
	ask := observed.Asked{Kind: agent.Permission, Mark: "rm build"}
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", observed.PromptTaken{})
	f.see(r, 2, "t1", began)
	f.see(r, 2, "t1", observed.ToolBegan{Call: "y", Mark: "ls"})
	f.see(r, 3, "t1", ask)
	f.see(r, 4, "t1", observed.ToolEnded{Call: "y"})
	f.want("agent-1#1 permission")
	f.see(r, 5, "t1", observed.ToolEnded{Call: "x"})
	f.want("agent-1#1 working")
	f.refuse(ErrLate, r, 3, "t1", ask)
	// The same thing can be asked again.
	f.see(r, 6, "t1", observed.ToolBegan{Call: "z", Mark: "rm build"})
	f.see(r, 7, "t1", ask)
	f.want("agent-1#1 permission")

	// The end can come first, when it is not known yet what it is the end of.
	f = start(t)
	f.see(r, 1, "t1", observed.PromptTaken{})
	f.see(r, 3, "t1", ask)
	f.see(r, 3, "t1", observed.Asked{Request: "other", Kind: agent.Input})
	f.refuse(ErrLate, r, 5, "t1", observed.ToolEnded{Call: "x"})
	f.want("agent-1#1 permission")
	f.see(r, 2, "t1", began)
	f.want("agent-1#1 input")
	f.see(r, 6, "t1", observed.Settled{Request: "other"})
	f.want("agent-1#1 working")
	f.refuse(ErrLate, r, 3, "t1", ask)
}

func TestAReminderAddsNothingToWhatIsKnown(t *testing.T) {
	t.Parallel()
	still := observed.StillWaits{Kind: agent.Permission}
	r := robot(1, "c1")
	setUp := func() *fixture {
		f := start(t)
		f.see(r, 1, "t1", observed.PromptTaken{})
		f.see(r, 1, "t1", observed.ChildAnnounced{Details: observed.Details{Kind: "explorer", Background: true}})
		f.see(childOf(r, "k"), 2, "", observed.Began{Kind: "explorer"})
		return f
	}

	f := setUp()
	f.see(r, 3, "t1", observed.Asked{Request: "q", Kind: agent.Permission, Text: "Run it?"})
	f.see(r, 9, "t1", still)
	f.see(r, 10, "t1", observed.Settled{Request: "q"})
	f.want("agent-1#1 working", "agent-2#1 working")
	f.refuse(ErrLate, r, 9.5, "t1", still)

	// It is a child that waits, after the turn that is said to.
	f = setUp()
	f.see(r, 3, "t1", observed.TurnEnded{How: agent.Completed})
	f.see(childOf(r, "k"), 4, "", observed.Asked{Request: "q", Kind: agent.Permission})
	f.see(r, 10, "t1", still)
	f.want("agent-1#1 idle", "agent-2#1 permission")
	f.see(childOf(r, "k"), 11, "", observed.Settled{Request: "q"})
	f.refuse(ErrLate, r, 10, "t1", still)
	f.want("agent-1#1 idle", "agent-2#1 working")
	// A reminder does not open a turn, even without word of any request.
	f.refuse(ErrLate, r, 12, "t1", still)
	f.refuse(ErrLate, r, 12, "t2", still)
	f.want("agent-1#1 idle", "agent-2#1 working")

	// During the turn it is all there is to go by.
	f = setUp()
	f.see(r, 4, "t1", still)
	f.want("agent-1#1 permission", "agent-2#1 working")
	// Another agent's requests are its own.
	other := robot(2, "c2")
	f.see(other, 5, "u1", observed.PromptTaken{})
	f.see(other, 6, "u1", still)
	f.want("agent-1#1 permission", "agent-2#1 working", "agent-3#1 permission")
}

// Who stops a child does not always have it say goodbye.
func TestOnlyTheChildrenSaidToBeLeftGoOn(t *testing.T) {
	t.Parallel()
	for name, r := range map[string]observed.Origin{"own process": robot(1, "c1"), "shared": hosted(1, "c1"), "remote": remote("c1")} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			f.see(r, 1, "", observed.PromptTaken{})
			for i, id := range []string{"a", "b", "c"} {
				f.see(r, 2+float64(i)/10, "", observed.ChildDescribed{Child: id, Details: observed.Details{Background: true}})
				f.see(childOf(r, id), 3+float64(i)/10, "", observed.Began{})
			}
			f.see(childOf(r, "a"), 4, "", observed.ToolBegan{Call: "x"})
			f.see(childOf(r, "a"), 4, "", observed.Asked{Kind: agent.Permission, Call: "x"})
			f.want("agent-1#1 working", "agent-2#1 permission", "agent-3#1 working", "agent-4#1 working")
			// c began after this was so, and only the news of it is late.
			f.see(r, 3.15, "", observed.ChildrenLeft{Running: []string{"b"}})
			f.want("agent-1#1 working", "agent-2#1 permission", "agent-3#1 working", "agent-4#1 working")
			f.see(r, 5, "", observed.ChildrenLeft{Running: []string{"b"}})
			f.want("agent-1#1 working", "agent-2#1 exited", "agent-3#1 working", "agent-4#1 exited")
			f.see(r, 6, "", observed.TurnEnded{How: agent.Completed})
			f.see(r, 7, "", observed.ChildrenLeft{})
			f.want("agent-1#1 idle", "agent-2#1 exited", "agent-3#1 exited", "agent-4#1 exited")
			if got := f.l.TeamStatus("agent-1").State; got != agent.TeamAtRest {
				t.Fatalf("the team is %v, want at rest", got)
			}
		})
	}
}

// What is seen can show that no one is asked any more, but not who had asked.
func TestOnceNobodyWaitsNoRequestIsOpen(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	seen := observed.Origin{Window: "w1"}
	f.see(r, 1, "t1", observed.PromptTaken{})
	f.see(childOf(r, "k"), 2, "", observed.Began{})
	f.see(r, 3, "t1", observed.ToolBegan{Call: "x", Mark: "m"})
	f.see(r, 3, "t1", observed.Asked{Kind: agent.Permission, Mark: "m"})
	f.see(childOf(r, "k"), 4, "", observed.Asked{Kind: agent.Input, Text: "Which?"})
	f.want("agent-1#1 permission", "agent-2#1 input")
	f.see(seen, 3.5, "", observed.NobodyWaits{}) // the child asked later
	f.want("agent-1#1 working", "agent-2#1 input")
	f.see(seen, 5, "", observed.NobodyWaits{})
	f.want("agent-1#1 working", "agent-2#1 working")
	// A reminder from before then changes nothing, nor does the call's end.
	f.refuse(ErrLate, r, 4.5, "t1", observed.StillWaits{Kind: agent.Permission})
	f.see(r, 60, "t1", observed.ToolEnded{Call: "x"})
	f.want("agent-1#1 working", "agent-2#1 working")
}

// Two that report on one process under different names would undo each other.
func TestAProcessIsOnOneHarnessAtATime(t *testing.T) {
	t.Parallel()
	for name, who := range map[string]observed.Origin{"own": robot(1, "c1"), "shared": hosted(1, "c1")} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			other := who
			other.Harness = "android"
			f.see(who, 1, "t1", observed.PromptTaken{})
			f.refuse(ErrUnknown, other, 2, "x1", observed.PromptTaken{})
			f.refuse(ErrUnknown, other, 3, "", observed.Ended{Reason: agent.Finished})
			f.see(who, 4, "t1", observed.ToolBegan{Call: "a"})
			f.want("agent-1#1 working")
			if h := f.l.Harness("agent-1"); h != who.Harness {
				t.Errorf("it is on %s", h)
			}
			// Whoever sees a process end does not have to know what ran in it.
			f.see(observed.Origin{Process: who.Process, Harness: other.Harness}, 5, "", observed.Ended{Reason: agent.ExitUnknown})
			f.want("agent-1#1 exited")
		})
	}
}
