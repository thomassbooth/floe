package lifecycle

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func at(sec float64) time.Time { return epoch.Add(time.Duration(sec * float64(time.Second))) }

func pid(n int) Process { return Process{PID: n, Started: 1} }

// robot is a made-up harness that says all there is to say. Tests leave out
// what they are about.
func robot(process int, conversation string) Origin {
	return Origin{Process: pid(process), Conversation: conversation, Window: "w1", Harness: "robot"}
}

func (o Origin) childOf(id string) Origin {
	o.Child = id
	return o
}

type fixture struct {
	t *testing.T
	l *Lifecycle
}

func start(t *testing.T) *fixture { return &fixture{t: t, l: New()} }

func (f *fixture) see(who Origin, sec float64, turn string, what Claim) []agent.Event {
	f.t.Helper()
	happened, err := f.l.Observe(Observation{Who: who, At: at(sec), Turn: turn, What: what})
	if err != nil {
		f.t.Fatalf("%#v at %v: %v", what, sec, err)
	}
	var out []agent.Event
	for _, h := range happened {
		out = append(out, h.Event)
	}
	return out
}

func (f *fixture) refuse(want error, who Origin, sec float64, turn string, what Claim) {
	f.t.Helper()
	before := fmt.Sprintf("%+v", f.l.Agents())
	happened, err := f.l.Observe(Observation{Who: who, At: at(sec), Turn: turn, What: what})
	if !errors.Is(err, want) || len(happened) > 0 {
		f.t.Fatalf("%#v at %v: got %v, %v; want %v", what, sec, happened, err, want)
	}
	if after := fmt.Sprintf("%+v", f.l.Agents()); before != after {
		f.t.Fatalf("%#v at %v changed\n%s\nto\n%s", what, sec, before, after)
	}
}

// want checks the agents, as "id status" in the order they came.
func (f *fixture) want(want ...string) {
	f.t.Helper()
	names := map[agent.Status]string{
		agent.StatusExited: "exited", agent.StatusNeedsPermission: "permission", agent.StatusNeedsInput: "input", agent.StatusNeedsSomeone: "someone",
		agent.StatusWorking: "working", agent.StatusFailed: "failed", agent.StatusIdle: "idle",
	}
	var got []string
	for _, a := range f.l.Agents() {
		got = append(got, fmt.Sprintf("%s#%d %s", a.ID, a.Execution.ID.Number, names[a.Status()]))
	}
	if !slices.Equal(got, want) {
		f.t.Fatalf("agents = %q, want %q", got, want)
	}
}

func TestAProcessIsOneExecution(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "", Began{})
	f.see(r, 2, "t1", PromptTaken{})
	// The same program goes on in another conversation.
	r.Conversation = "c2"
	f.see(r, 3, "", Began{})
	f.want("agent-1#1 working")
	// Another program in the window is another agent.
	f.see(Origin{Process: pid(1), Window: "w1"}, 4, "", Ended{agent.Finished})
	f.see(robot(2, "c3"), 5, "", Began{})
	f.want("agent-1#1 exited", "agent-2#1 idle")
	// So is one with the same PID, which the system uses again.
	f.see(Origin{Process: pid(2), Window: "w1"}, 6, "", Ended{agent.Crashed})
	again := robot(2, "c4")
	again.Process.Started = 7
	f.see(again, 7, "", Began{})
	f.want("agent-1#1 exited", "agent-2#1 exited", "agent-3#1 idle")
}

func TestLateNewsDoesNotBringBackAnAgent(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", PromptTaken{})
	f.see(Origin{Process: pid(1), Window: "w1"}, 2, "", Ended{agent.Crashed})
	// Even if it began a moment later, as clocks and polls are not exact.
	f.refuse(ErrLate, r, 3, "t1", ToolBegan{Call: "x"})
	f.refuse(ErrLate, r, 3, "t2", PromptTaken{})
	r.Process = Process{}
	f.refuse(ErrLate, r, 3, "t2", PromptTaken{})
	f.want("agent-1#1 exited")

	// Nor does it bring in one that was never seen to run.
	f.refuse(ErrUnknown, Origin{Process: pid(9), Window: "w2"}, 4, "", Ended{agent.Finished})
	f.refuse(ErrLate, Origin{Process: pid(9), Conversation: "c9", Window: "w2"}, 5, "", Began{})
}

func TestAResumedConversationIsTheSameAgent(t *testing.T) {
	f := start(t)
	f.see(robot(1, "c1"), 1, "", Began{})
	f.see(robot(1, "c1"), 2, "", Ended{agent.Finished})
	f.see(robot(2, "c1"), 3, "", Began{})
	f.want("agent-1#2 idle")
	f.refuse(ErrLate, robot(1, "c1"), 4, "t1", PromptTaken{})

	// Two at once cannot both be that agent.
	f.see(robot(3, "c1"), 5, "", Began{})
	f.want("agent-1#2 idle", "agent-2#1 idle")
	// Without a process to tell them apart, it is the first one's.
	f.see(remote("c1"), 6, "t1", PromptTaken{})
	f.want("agent-1#2 working", "agent-2#1 idle")
}

// The system shows a process before the agent says what it resumes.
func TestAnAgentTakenForNewTurnsOutToBeAnEarlierOne(t *testing.T) {
	f := start(t)
	f.see(robot(1, "c1"), 1, "", Began{})
	f.see(robot(1, "c1"), 2, "", Ended{agent.Finished})
	f.see(Origin{Process: pid(2), Window: "w1", Harness: "robot"}, 3, "", Began{})
	f.want("agent-1#1 exited", "agent-2#1 idle")
	f.see(robot(2, "c1"), 4, "", Began{})
	f.want("agent-1#2 idle")
	f.see(robot(2, "c1"), 5, "t1", PromptTaken{})
	f.want("agent-1#2 working")
}

// So does its window, where that is all there is at first.
func TestAnAgentSeenInItsWindowTurnsOutToBeAnEarlierOne(t *testing.T) {
	f := start(t)
	f.see(robot(1, "c1"), 1, "", Began{})
	f.see(robot(1, "c1"), 2, "", Ended{agent.Finished})
	f.see(Origin{Window: "w1", Harness: "robot"}, 3, "", Began{})
	f.want("agent-1#1 exited", "agent-2#1 idle")
	if f.l.Reported("agent-2") {
		t.Error("one that was only seen counts as reported")
	}
	f.see(robot(2, "c1"), 4, "", Began{})
	f.want("agent-1#2 idle")
	if !f.l.Reported("agent-1") {
		t.Error("one that reports counts as only seen")
	}
}

func TestAWindowTellsAnAgentOnlyOnItsHarness(t *testing.T) {
	f := start(t)
	f.see(Origin{Window: "w1", Harness: "android"}, 1, "", Began{})
	f.see(robot(1, "c1"), 2, "", Began{})
	f.want("agent-1#1 idle", "agent-2#1 idle")
	f.see(Origin{Window: "w1", Harness: "android"}, 3, "", PromptTaken{})
	f.want("agent-1#1 working", "agent-2#1 idle")
	f.refuse(ErrUnknown, Origin{Window: "w1"}, 4, "", PromptTaken{})
}

func TestTheWeakerEvidenceStandsInForAProcess(t *testing.T) {
	f := start(t)
	f.see(robot(1, "c1"), 1, "", Began{})
	talk := remote("c1")
	f.see(talk, 2, "t1", PromptTaken{})
	f.see(Origin{Window: "w1"}, 3, "t1", TurnEnded{How: agent.Completed})
	f.want("agent-1#1 idle")

	f.refuse(ErrUnknown, Origin{}, 4, "t2", PromptTaken{})
	f.refuse(ErrUnknown, Origin{Window: "elsewhere"}, 4, "t2", PromptTaken{})
	// It may be the window's agent or one that runs inside it.
	f.refuse(ErrUnknown, Origin{Conversation: "c2", Window: "w1", Harness: "robot"}, 4, "t2", PromptTaken{})
}

func TestAnAgentWithoutAProcessIsKnownAgainOnceItHasOne(t *testing.T) {
	f := start(t)
	f.see(Origin{Conversation: "c1", Window: "w1", Harness: "robot"}, 1, "", Began{})
	f.see(robot(1, "c1"), 2, "t1", PromptTaken{})
	f.see(Origin{Process: pid(1)}, 3, "t1", TurnEnded{How: agent.Completed})
	f.want("agent-1#1 idle")
}

func TestAnAgentRunByAnotherIsInsideIt(t *testing.T) {
	f := start(t)
	f.see(robot(1, "c1"), 1, "t1", PromptTaken{})
	inner := robot(2, "c2")
	inner.Outer = []Process{pid(99), pid(1)}
	f.see(inner, 2, "u1", PromptTaken{})
	f.see(inner, 3, "u1", Asked{Request: "q", Kind: agent.Permission})
	f.want("agent-1#1 working", "agent-2#1 permission")
	if got := f.l.TeamStatus("agent-1"); got.State != agent.TeamWaiting || got.Needs[0].Agent != "agent-2" {
		t.Fatalf("team = %+v, want waiting on agent-2", got)
	}
	// It has a process of its own, so the turn's end is not its end.
	f.see(robot(1, "c1"), 4, "t1", TurnEnded{How: agent.Interrupted})
	f.want("agent-1#1 idle", "agent-2#1 permission")
	f.see(robot(1, "c1"), 5, "", Ended{agent.Finished})
	f.want("agent-1#1 exited", "agent-2#1 exited")
	// But if its process did not end, it goes on.
	f.refuse(ErrLate, inner, 4, "u1", ToolBegan{Call: "x"})
	f.see(inner, 6, "u2", PromptTaken{})
	f.want("agent-1#1 exited", "agent-2#2 working")
}

func TestAnAgentThatMovedOnIsNotInItsOldProcess(t *testing.T) {
	f := start(t)
	inner := robot(2, "c2")
	inner.Outer = []Process{pid(1)}
	f.see(robot(1, "c1"), 1, "", Began{})
	f.see(inner, 2, "", Began{})
	f.see(robot(1, "c1"), 3, "", Ended{agent.Finished})
	f.see(robot(3, "c2"), 4, "", Began{})
	f.refuse(ErrLate, inner, 5, "u1", PromptTaken{})
	f.want("agent-1#1 exited", "agent-2#2 idle")
}

func TestOnlyABeginningOpensATurn(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "", Began{})
	f.refuse(ErrLate, r, 2, "t1", ToolEnded{"x"})
	f.refuse(ErrLate, r, 2, "t1", TurnEnded{How: agent.Completed})
	f.refuse(ErrLate, r, 2, "", ToolBegan{Call: "x"}) // without an ID, only a prompt does
	f.want("agent-1#1 idle")
	f.see(r, 3, "t2", ToolBegan{Call: "y"})
	f.want("agent-1#1 working")
	// The prompt, overtaken by its tool call.
	if got := f.see(r, 2.9, "t2", PromptTaken{}); len(got) > 0 {
		t.Fatalf("the prompt of a turn that goes on changed %v", got)
	}
}

func TestAPromptDuringATurnJoinsIt(t *testing.T) {
	for _, turn := range []string{"t1", ""} {
		f := start(t)
		r := robot(1, "c1")
		f.see(r, 1, turn, PromptTaken{})
		f.see(r.childOf("k"), 2, "", Began{})
		if got := f.see(r, 3, turn, PromptTaken{}); len(got) > 0 {
			t.Fatalf("turn %q: a second prompt changed %v", turn, got)
		}
		f.want("agent-1#1 working", "agent-2#1 working")
	}
}

func TestANewTurnEndsOneWhoseEndWasMissed(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", PromptTaken{})
	f.see(r, 2, "t1", ToolBegan{Call: "x"})
	want := []agent.Event{
		agent.ToolEnded{Turn: agent.TurnID{Execution: agent.ExecutionID{Agent: "agent-1", Number: 1}, Number: 1}, Call: "x"},
		agent.TurnOver{Turn: agent.TurnID{Execution: agent.ExecutionID{Agent: "agent-1", Number: 1}, Number: 1}},
		agent.TurnStarted{Turn: agent.TurnID{Execution: agent.ExecutionID{Agent: "agent-1", Number: 1}, Number: 2}},
	}
	if got := f.see(r, 3, "t2", PromptTaken{}); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	f.refuse(ErrLate, r, 2.5, "t1", ToolBegan{Call: "z"})
	f.refuse(ErrLate, r, 2.8, "t1", TurnEnded{How: agent.Completed})
	f.want("agent-1#1 working")
}

func TestATurnThatGoesOnAfterItsEndIsANewOne(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", PromptTaken{})
	f.see(r, 5, "t1", TurnEnded{How: agent.Completed})
	f.refuse(ErrLate, r, 4, "t1", ToolBegan{Call: "x"})
	f.refuse(ErrLate, r, 6, "t1", ToolEnded{"y"})
	f.see(r, 7, "t1", ToolBegan{Call: "z"})
	f.want("agent-1#1 working")
	// The end from before it went on says nothing of it.
	f.refuse(ErrLate, r, 5, "t1", TurnEnded{How: agent.Completed})
	f.see(r, 8, "t1", TurnEnded{How: agent.Failed, Why: "overloaded"})
	f.want("agent-1#1 failed")
	if got := f.l.Agents()[0].Execution.Turn; got.Number != 2 || got.Failure != "overloaded" {
		t.Fatalf("turn = %+v", got)
	}
}

// An agent that comes back starts anew, but what it did before is still over.
func TestNewsFromBeforeAnAgentCameBackIsLate(t *testing.T) {
	for _, turn := range []string{"t1", ""} {
		f := start(t)
		r := robot(1, "c1")
		f.see(r, 1, turn, PromptTaken{})
		f.see(r, 4, turn, TurnEnded{How: agent.Completed})
		f.see(teller("robot", 1), 5, "", Ended{agent.Finished}) // which its process belies
		f.see(r, 7, "", Began{})
		f.want("agent-1#2 idle")
		for _, what := range []Claim{PromptTaken{}, ToolBegan{Call: "x"}, Asked{Kind: agent.Input}, NowIs{Status: agent.StatusWorking}, TurnEnded{How: agent.Completed}} {
			f.refuse(ErrLate, r, 3, turn, what)
		}
		f.refuse(ErrLate, r.childOf("k"), 3, "", Began{})
		f.refuse(ErrLate, teller("robot", 1), 5, "", Ended{agent.Finished})
		// This is of what goes on, though it was overtaken by its beginning.
		f.see(r, 6, "t2", PromptTaken{})
		f.want("agent-1#2 working")
		// Its process is gone whenever that was seen.
		f.see(Origin{Process: pid(1)}, 5, "", Ended{agent.ExitUnknown})
		f.want("agent-1#2 exited")
	}

	f := start(t)
	r := robot(1, "c1")
	k := r.childOf("k")
	f.see(r, 1, "t1", PromptTaken{})
	f.see(k, 2, "", Began{})
	f.see(k, 4, "", Ended{agent.Finished})
	f.see(k, 5, "", ToolBegan{Call: "y"})
	f.refuse(ErrLate, k, 3, "", ToolBegan{Call: "x"})
	f.refuse(ErrLate, k, 4, "", Ended{agent.Finished})
	f.want("agent-1#1 working", "agent-2#2 working")
}

// Agents that cannot tell their calls apart may still have several at once.
func TestCallsKnownByTheirToolAlone(t *testing.T) {
	began, ended := ToolBegan{Call: "shell", Tool: "shell"}, ToolEnded{"shell"}
	ask := Asked{Kind: agent.Permission, Text: "Run make?", Call: "shell"}
	open := func(f *fixture, want int) {
		t.Helper()
		if got := len(f.l.Agents()[0].Execution.Turn.Tools); got != want {
			t.Fatalf("%d calls are open, want %d", got, want)
		}
		if got := len(f.l.Calls("agent-1")); got != min(want, 1) {
			t.Fatalf("%d IDs of open calls", got)
		}
	}
	begin := func() (*fixture, Origin) {
		f := start(t)
		r := robot(1, "c1")
		f.see(r, 1, "", PromptTaken{})
		f.see(r, 2, "", began)
		f.see(r, 3, "", began)
		f.see(r, 3, "", began) // said twice
		open(f, 2)
		return f, r
	}

	f, r := begin()
	f.see(r, 4, "", ask)
	f.see(r, 5, "", ended) // which may be that of the other
	f.want("agent-1#1 permission")
	open(f, 1)
	f.refuse(ErrLate, r, 5, "", ended)
	f.see(r, 2, "", began) // said twice, the first of them after its end
	open(f, 1)
	f.want("agent-1#1 permission")
	f.see(r, 6, "", ended)
	f.want("agent-1#1 working")
	open(f, 0)
	f.refuse(ErrLate, r, 5.5, "", ask)
	f.see(r, 7, "", began)
	open(f, 1)

	// It can ask only after another ended, or word of it come late.
	f, r = begin()
	f.see(r, 5, "", ended)
	f.see(r, 4, "", ask)
	f.want("agent-1#1 permission")
	f.see(r, 6, "", Settled{Call: "shell"})
	f.want("agent-1#1 working")
	open(f, 1)

	// One that began since then has no part in it.
	f = start(t)
	f.see(r, 1, "", PromptTaken{})
	f.see(r, 2, "", began)
	f.see(r, 3, "", ask)
	f.see(r, 6, "", began)
	f.see(r, 5, "", ended)
	f.want("agent-1#1 working")
	open(f, 1)

	// What was given to each tells what is asked, but not which one ended.
	f = start(t)
	f.see(r, 1, "", PromptTaken{})
	f.see(r, 2, "", ToolBegan{Call: "shell", Tool: "shell", Mark: "make"})
	f.see(r, 3, "", ToolBegan{Call: "shell", Tool: "shell", Mark: "ls"})
	f.see(r, 4, "", Asked{Kind: agent.Permission, Mark: "make"})
	f.see(r, 5, "", ended)
	f.want("agent-1#1 permission")
	f.see(r, 6, "", ended)
	f.want("agent-1#1 working")
}

func TestTurnsWithoutIDsGoByTime(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "", PromptTaken{})
	f.see(r, 2, "", TurnEnded{How: agent.Completed})
	f.refuse(ErrLate, r, 1.5, "", PromptTaken{})
	f.see(r, 3, "", PromptTaken{})
	f.refuse(ErrLate, r, 2.5, "", TurnEnded{How: agent.Completed})
	f.want("agent-1#1 working")
	f.see(r, 4, "", TurnEnded{How: agent.Completed})
	f.want("agent-1#1 idle")
}

func TestAnEndCanOvertakeItsBeginning(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", PromptTaken{})
	f.refuse(ErrLate, r, 3, "t1", ToolEnded{"x"})
	f.refuse(ErrLate, r, 2, "t1", ToolBegan{Call: "x"})
	f.refuse(ErrLate, r, 3, "t1", Settled{Request: "q"})
	f.refuse(ErrLate, r, 2, "t1", Asked{Request: "q", Kind: agent.Input})
	f.refuse(ErrLate, r, 2, "t1", Asked{Request: "p", Kind: agent.Input, Call: "x"})
	f.refuse(ErrLate, r.childOf("k"), 3, "", Ended{agent.Finished})
	f.refuse(ErrLate, r.childOf("k"), 2, "", Began{})
	f.want("agent-1#1 working")
}

func TestATurnWhoseEndCameFirstIsNotLost(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", PromptTaken{})
	f.see(r, 2, "t1", TurnEnded{How: agent.Failed})
	f.refuse(ErrLate, r, 4, "t2", TurnEnded{How: agent.Completed})
	f.want("agent-1#1 failed")
	f.see(r, 3, "t2", PromptTaken{})
	f.want("agent-1#1 idle")
	f.refuse(ErrLate, r, 3.5, "t2", ToolBegan{Call: "x"})
	f.see(r, 5, "t2", ToolBegan{Call: "y"})
	f.want("agent-1#1 working")
}

// Nor is one whose end may have been that of the turn before, said again.
func TestATurnThatOnlySeemedToBeOverGoesOn(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "", PromptTaken{})
	f.see(r, 2, "", TurnEnded{How: agent.Completed})
	f.refuse(ErrLate, r, 62, "", TurnEnded{How: agent.EndUnknown}) // it rests, as it says after a minute
	f.see(r, 61.9, "", PromptTaken{})
	f.want("agent-1#1 idle")
	f.refuse(ErrLate, r, 61.95, "", ToolBegan{Call: "x"})
	f.see(r, 63, "", ToolBegan{Call: "y"})
	f.want("agent-1#1 working")
	f.see(r, 64, "", TurnEnded{How: agent.Completed})
	f.refuse(ErrLate, r, 65, "", ToolBegan{Call: "z"})
	f.want("agent-1#1 idle")
}

// As what one hook says all happened at once.
func TestOfTwoThingsAtOnceTheFirstHeardCameFirst(t *testing.T) {
	for _, turns := range [][2]string{{"", ""}, {"t1", "t2"}} {
		f := start(t)
		r := robot(1, "c1")
		done := TurnEnded{How: agent.Completed}
		f.see(r, 1, turns[0], PromptTaken{})
		f.see(r, 2, turns[0], done)
		f.see(r, 2, turns[1], PromptTaken{})
		f.want("agent-1#1 working")
		// Said twice, neither says more.
		f.refuse(ErrLate, r, 2, turns[0], done)
		f.see(r, 2, turns[1], PromptTaken{})
		f.want("agent-1#1 working")
		f.see(r, 3, turns[1], done)
		f.want("agent-1#1 idle")

		// This one is the same turn's, said twice.
		f = start(t)
		f.see(r, 2, turns[0], PromptTaken{})
		f.see(r, 2, turns[0], done)
		f.refuse(ErrLate, r, 2, turns[0], PromptTaken{})
		f.want("agent-1#1 idle")
	}

	// Nor does an end miss a turn that began and ended at once, after another.
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", PromptTaken{})
	f.see(r, 2, "t2", PromptTaken{})
	f.see(r, 2, "t2", TurnEnded{How: agent.Completed})
	f.want("agent-1#1 idle")
}

func TestARequestIsSettledByWhatItAsksAbout(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", PromptTaken{})
	f.see(r, 2, "t1", ToolBegan{Call: "x"})
	ask := Asked{Kind: agent.Permission, Text: "Allow it?", Call: "x"}
	f.see(r, 3, "t1", ask)
	if got := f.see(r, 3, "t1", ask); len(got) > 0 {
		t.Fatalf("asking again changed %v", got)
	}
	f.want("agent-1#1 permission")
	f.see(r, 4, "t1", ToolEnded{"x"})
	f.want("agent-1#1 working")

	f.see(r, 5, "t1", Asked{Kind: agent.Input, Text: "Which one?"})
	f.want("agent-1#1 input")
	f.see(r, 6, "t1", Settled{})
	f.want("agent-1#1 working")
	f.refuse(ErrLate, r, 6, "t1", Settled{})
}

func TestAnAgentCanAskBeforeItsFirstTurn(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "", Asked{Request: "trust", Kind: agent.Permission})
	f.want("agent-1#1 permission")
	f.see(r, 2, "", Settled{Request: "trust", Withdrawn: true})
	f.want("agent-1#1 idle")
}

func TestAChildIsMadeByItsIDAndNotByItsAnnouncement(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", PromptTaken{})
	f.see(r, 2, "t1", ChildAnnounced{Details{Kind: "explorer", About: "Map it", Background: true}})
	f.see(r, 2.1, "t1", ChildAnnounced{Details{Kind: "explorer", About: "Count it"}})
	f.see(r, 2.2, "t1", ChildAnnounced{Details{Kind: "writer", About: "Write it"}})
	f.want("agent-1#1 working")
	f.see(r.childOf("k1"), 3, "", Began{Kind: "explorer"})
	f.see(r.childOf("k3"), 3, "", Began{Kind: "writer"})
	f.see(r.childOf("k2"), 3, "", Began{Kind: "explorer"})
	f.want("agent-1#1 working", "agent-2#1 working", "agent-3#1 working", "agent-4#1 working")
	for id, about := range map[agent.ID]string{"agent-2": "Map it", "agent-3": "Write it", "agent-4": "Count it"} {
		if got := f.l.Details(id).About; got != about {
			t.Errorf("%s is about %q, want %q", id, got, about)
		}
	}
	// Those waited for are interrupted with the turn, and the other goes on.
	f.see(r, 4, "t1", TurnEnded{How: agent.Interrupted})
	f.want("agent-1#1 idle", "agent-2#1 working", "agent-3#1 exited", "agent-4#1 exited")
	f.see(r.childOf("k1"), 5, "", Ended{agent.Finished})
	f.want("agent-1#1 idle", "agent-2#1 exited", "agent-3#1 exited", "agent-4#1 exited")
	if got := f.l.Agents()[1].Execution.Turn.State; got != agent.Completed {
		t.Errorf("the finished child's turn = %v, want completed", got)
	}
}

func TestACallThatFailedLeavesNoAnnouncement(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", ChildAnnounced{Details{Call: "x", Kind: "explorer", About: "Never ran"}})
	f.refuse(ErrLate, r, 2, "t1", ToolEnded{"x"})
	f.see(r, 3, "t1", ChildAnnounced{Details{Call: "y", Kind: "explorer", About: "Ran"}})
	f.see(r.childOf("k"), 4, "", Began{Kind: "explorer"})
	if got := f.l.Details("agent-2").About; got != "Ran" {
		t.Errorf("about %q, want the one that ran", got)
	}
}

func TestEachTurnCanCountItsCallsAnew(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", ToolBegan{Call: "1"})
	f.see(r, 2, "t1", ToolEnded{"1"})
	f.see(r, 3, "t1", TurnEnded{How: agent.Completed})
	f.see(r, 4, "t2", ToolBegan{Call: "1"})
	f.refuse(ErrLate, r, 2, "t1", ToolEnded{"1"})
	if got := f.l.Agents()[0].Execution.Turn.Tools; len(got) != 1 {
		t.Fatalf("tools = %v, want the call of the second turn", got)
	}
}

func TestAnUnknownChildAtWorkIsTakenIn(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", PromptTaken{})
	f.refuse(ErrLate, r.childOf("k"), 2, "", ToolEnded{"x"})
	f.see(r.childOf("k"), 3, "", ToolBegan{Call: "y"})
	f.want("agent-1#1 working", "agent-2#1 working")
}

func TestAChildEndedTooEarlyComesBackAsItself(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", PromptTaken{})
	f.see(r, 1, "t1", ChildAnnounced{Details{Kind: "explorer", About: "Map it"}})
	f.see(r.childOf("k"), 2, "", Began{Kind: "explorer"})
	f.see(r, 3, "t1", TurnEnded{How: agent.Interrupted})
	f.want("agent-1#1 idle", "agent-2#1 exited")
	f.refuse(ErrLate, r.childOf("k"), 2.5, "", ToolBegan{Call: "x"})
	f.see(r.childOf("k"), 4, "", ToolBegan{Call: "y"})
	f.want("agent-1#1 idle", "agent-2#2 working")
	if got := f.l.Details("agent-2").About; got != "Map it" {
		t.Errorf("about %q once back, want what it was", got)
	}
}

// Its end still counts once it looks to be over, or an earlier sign of life
// that comes late would bring it back for good.
func TestAnEndCountsForWhatWasAlreadyEnded(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	inner := robot(2, "c2")
	inner.Outer = []Process{pid(1)}
	f.see(r, 1, "t1", PromptTaken{})
	f.see(r.childOf("k"), 2, "", Began{})
	f.see(inner, 2, "u1", PromptTaken{})
	f.see(r, 3, "", Ended{agent.Finished})
	f.refuse(ErrLate, inner, 6, "", Ended{agent.Finished})
	f.refuse(ErrLate, inner, 5, "u1", ToolBegan{Call: "x"})

	f = start(t)
	f.see(r, 1, "t1", PromptTaken{})
	f.see(r.childOf("k"), 2, "", Began{})
	f.see(r, 3, "t2", PromptTaken{})
	f.refuse(ErrLate, r.childOf("k"), 6, "", Ended{agent.Finished})
	f.refuse(ErrLate, r.childOf("k"), 5, "", ToolBegan{Call: "x"})
	f.want("agent-1#1 working", "agent-2#1 exited")
}

func TestAChildFoundToBeInTheBackgroundOutlivesTheTurn(t *testing.T) {
	bg := ChildDescribed{Child: "k", Details: Details{Call: "x", Kind: "explorer", About: "Map it", Background: true}}
	for _, first := range []string{"began", "described"} {
		f := start(t)
		r := robot(1, "c1")
		f.see(r, 1, "t1", PromptTaken{})
		f.see(r, 1, "t1", ChildAnnounced{Details{Call: "x", Kind: "explorer", About: "Map it"}})
		if first == "began" {
			f.see(r.childOf("k"), 2, "", Began{Kind: "explorer"})
			f.see(r, 2, "t1", bg)
		} else {
			f.see(r, 2, "t1", bg)
			f.see(r.childOf("k"), 2, "", Began{Kind: "explorer"})
		}
		f.see(r, 3, "t1", TurnEnded{How: agent.Completed})
		if got := f.l.TeamStatus("agent-1").State; got != agent.TeamWorking {
			t.Errorf("%s first: team = %v, want working", first, got)
		}
		if got := f.l.Details("agent-2").About; got != "Map it" {
			t.Errorf("%s first: about %q", first, got)
		}
	}
}

func TestARetiredAgentIsForgotten(t *testing.T) {
	f := start(t)
	f.see(robot(1, "c1"), 1, "", Began{})
	if err := f.l.Retire("agent-1"); !errors.Is(err, agent.ErrRunning) {
		t.Fatalf("retiring a live agent: %v", err)
	}
	f.see(robot(1, "c1"), 2, "", Ended{agent.Finished})
	if err := f.l.Retire("agent-1"); err != nil {
		t.Fatal(err)
	}
	f.want()
	f.refuse(ErrLate, robot(1, "c1"), 3, "t1", PromptTaken{})
	f.see(robot(2, "c1"), 4, "", Began{})
	f.want("agent-2#1 idle")
}

func TestTheAgentsInAWindow(t *testing.T) {
	f := start(t)
	in := func(when string, window string, want ...agent.ID) {
		t.Helper()
		if got := f.l.In(window); !slices.Equal(got, want) {
			t.Fatalf("%s: in %s are %v, want %v", when, window, got, want)
		}
	}
	first, second, elsewhere := robot(1, "c1"), robot(2, "c2"), robot(3, "c3")
	elsewhere.Window = "w2"
	f.see(first, 1, "", Began{})
	f.see(second, 2, "", Began{})
	f.see(elsewhere, 3, "", Began{})
	f.see(first.childOf("a"), 4, "", Began{})
	f.see(first.childOf("b"), 5, "", Began{})
	inner := robot(4, "c4")
	inner.Outer = []Process{pid(1)}
	f.see(inner, 6, "", Began{})
	in("all there", "w1", "agent-1", "agent-2")
	in("all there", "w2", "agent-3")
	in("all there", "w3")
	if got, want := f.l.Children("agent-1"), []agent.ID{"agent-4", "agent-5"}; !slices.Equal(got, want) {
		t.Errorf("children are %v, want %v without the one in a process of its own", got, want)
	}
	f.see(first.childOf("a"), 7, "", Ended{agent.Finished})
	if got, want := f.l.Children("agent-1"), []agent.ID{"agent-5"}; !slices.Equal(got, want) {
		t.Errorf("children are %v, want %v once one ended", got, want)
	}
	f.see(first, 8, "", Ended{agent.Finished})
	in("one ended", "w1", "agent-2")
}

func TestOnlyAgentsLongGoneAreRetired(t *testing.T) {
	f := start(t)
	f.see(robot(1, "c1"), 1, "", Began{})
	f.see(robot(2, "c2"), 2, "", Began{})
	f.see(robot(3, "c3"), 3, "", Began{})
	f.see(robot(1, "c1"), 4, "", Ended{agent.Finished})
	f.see(robot(2, "c2"), 6, "", Ended{agent.Finished})
	f.l.RetireBefore(at(5))
	f.want("agent-2#1 exited", "agent-3#1 idle")
	// Late news of it brings nothing back.
	f.refuse(ErrLate, robot(1, "c1"), 3.5, "t1", PromptTaken{})
}
