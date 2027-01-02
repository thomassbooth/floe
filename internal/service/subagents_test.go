package service

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
	"github.com/thomassbooth/floe/internal/queue"
)

// agentOf waits for a layout in which the agent of the window with pane,
// which twoWindows gives the same number, matches ok.
func agentOf(t *testing.T, c *testClient, pane domain.PaneID, ok func(domain.Agent) bool) domain.Agent {
	t.Helper()
	id := domain.WindowID(pane)
	return view(t, c.layoutUntil(func(s domain.Snapshot) bool { return ok(view(t, s, id).Agent) }), id).Agent
}

func subagentStates(tasks []domain.Subagent) []string {
	var out []string
	for _, t := range tasks {
		out = append(out, t.ID+":"+t.State.String())
	}
	return out
}

func (a *paneAgent) starts(child, kind, about string, background bool) *paneAgent {
	a.h.t.Helper()
	a.says(observed.ChildDescribed{Child: child, Details: observed.Details{Kind: kind, About: about, Background: background}})
	k := a.child(child)
	k.says(observed.Began{})
	return k
}

func TestAForegroundRunShowsTheAgentsSubagents(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h) // window 2 focused
	a := h.agentIn(1, "c1")
	a.says(observed.PromptTaken{})
	first := a.starts("a1", "Explore", "List text files", false)
	second := a.starts("a2", "Explore", "Read the notes", false)

	got := agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Subagents) == 2 })
	if got.State != domain.AgentWorking ||
		got.Subagents[0].ID != "a1" || got.Subagents[0].Kind != "Explore" || got.Subagents[0].Description.ForUser() != "List text files" ||
		got.Subagents[1].ID != "a2" || got.Subagents[1].Description.ForUser() != "Read the notes" {
		t.Fatalf("agent = %+v", got)
	}

	first.says(observed.Ended{Reason: agent.Finished})
	second.says(observed.Ended{Reason: agent.Finished})
	a.says(observed.TurnEnded{How: agent.Completed})
	got = agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State == domain.AgentIdle })
	if !got.Done() || !slices.Equal(subagentStates(got.Subagents), []string{"a1:idle", "a2:idle"}) {
		t.Fatalf("agent = %+v", got)
	}
	list := viewer.agentsUntil(func(l []domain.WindowInfo) bool { return len(l) == 1 && l[0].Agent.Done() })
	if len(list[0].Agent.Subagents) != 2 {
		t.Fatalf("listed %+v", list[0].Agent)
	}

	// A new conversation leaves them behind.
	a.who.Conversation = "c2"
	a.says(observed.Began{})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Active() && a.Subagents == nil })
}

func TestAnAgentIsNotDoneWhileASubagentWorksInTheBackground(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h) // window 2 focused, so pane 1 is unwatched
	a := h.agentIn(1, "c1")
	a.says(observed.PromptTaken{})
	bg := a.starts("bg1", "general-purpose", "Survey the tests", true)
	a.says(observed.TurnEnded{How: agent.Completed})
	if got := viewer.stateAfter(h, 1, "alone"); got != domain.AgentWorking {
		t.Fatalf("with a subagent still working the window is %v", got)
	}

	// Its end wakes the agent to read what it found, so it is still not done.
	bg.says(observed.Ended{Reason: agent.Finished})
	got := agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Subagents) == 1 && a.Subagents[0].Finished() })
	if got.State != domain.AgentWorking || got.Done() {
		t.Fatalf("the agent has yet to take in the result: %+v", got)
	}
	a.says(observed.PromptTaken{})
	h.clock.advance(wakeGrace)
	if got := viewer.stateAfter(h, 1, "awake"); got != domain.AgentWorking {
		t.Fatalf("awake, it is %v", got)
	}
	a.says(observed.TurnEnded{How: agent.Completed}) // which needs no grace
	h.agentIs(2, domain.AgentWorking, "")
	evs := viewer.eventsUntil(listed(2, domain.AgentWorking))
	if n := countNeedsYou(evs); n != 1 {
		t.Fatalf("asked to notify %d times; want once, when it was really done", n)
	}
}

// Not every harness wakes an agent when its subagents are through.
func TestAnAgentThatDoesNotWakeIsDoneAfterAMoment(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	a := h.agentIn(1, "c1")
	a.says(observed.PromptTaken{})
	bg := a.starts("bg1", "worker", "", true)
	a.says(observed.TurnEnded{How: agent.Completed})
	bg.says(observed.Ended{Reason: agent.Finished})
	if got := viewer.stateAfter(h, 1, "a moment"); got != domain.AgentWorking {
		t.Fatalf("state = %v, want working", got)
	}
	h.clock.advance(wakeGrace)
	viewer.eventsUntil(needsYou(1, domain.AgentIdle))
}

func TestAFinishedSubagentGoesAfterAWhile(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	lead := h.agentIn(1, "c1")
	lead.says(observed.PromptTaken{})
	kids := map[string]*paneAgent{}
	for _, id := range []string{"a", "b", "c"} {
		kids[id] = lead.starts(id, "Explore", "", true)
	}
	kids["a"].says(observed.Ended{Reason: agent.Finished})
	h.clock.advance(taskLinger / 2)
	kids["b"].says(observed.Ended{Reason: agent.Finished})

	// A prompt in the meantime takes none of them away.
	lead.says(observed.TurnEnded{How: agent.Completed}, observed.PromptTaken{})
	a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Subagents) == 3 && a.Subagents[1].Finished() })
	if got := subagentStates(a.Subagents); !slices.Equal(got, []string{"a:idle", "b:idle", "c:working"}) {
		t.Fatalf("tasks = %v", got)
	}

	// Each goes in its own time, and one still at work stays.
	h.clock.advance(taskLinger / 2)
	a = agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Subagents) < 3 })
	if got := subagentStates(a.Subagents); !slices.Equal(got, []string{"b:idle", "c:working"}) {
		t.Fatalf("tasks = %v", got)
	}
	h.clock.advance(taskLinger / 2)
	a = agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Subagents) < 2 })
	if got := subagentStates(a.Subagents); !slices.Equal(got, []string{"c:working"}) {
		t.Fatalf("tasks = %v", got)
	}
}

func TestABlockedSubagentBlocksItsWindow(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	lead := h.agentIn(1, "c1")
	lead.says(observed.PromptTaken{})
	x := lead.starts("x", "Plan", "", true)
	lead.says(observed.TurnEnded{How: agent.Completed})
	x.says(observed.Asked{Kind: agent.Permission, Text: "Allow rm -rf build?"})

	evs := viewer.eventsUntil(needsYou(1, domain.AgentBlocked))
	if n := countNeedsYou(evs); n != 1 {
		t.Fatalf("asked to notify %d times", n)
	}
	a := evs[len(evs)-1].(domain.AgentNeedsYou).Agent.Agent
	if a.Message.ForUser() != "Allow rm -rf build?" || a.Subagents[0].Message.ForUser() != "Allow rm -rf build?" || a.Subagents[0].State != domain.AgentBlocked {
		t.Fatalf("agent = %+v", a)
	}

	// Answered, it works on, and so does the window.
	x.says(observed.Settled{})
	if a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State != domain.AgentBlocked }); a.State != domain.AgentWorking || a.Message.ForUser() != "" {
		t.Fatalf("agent = %+v", a)
	}
}

func TestASubagentStoppedEarlyIsNoLongerRunning(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	lead := h.agentIn(1, "c1")
	lead.says(observed.PromptTaken{})
	lead.starts("fg", "Explore", "", false)
	lead.starts("bg", "Plan", "", true)
	lead.says(observed.TurnEnded{How: agent.Interrupted}, observed.ChildrenLeft{Running: []string{"bg"}})
	a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Subagents) == 2 && a.Subagents[0].Finished() })
	if got := subagentStates(a.Subagents); !slices.Equal(got, []string{"fg:idle", "bg:working"}) {
		t.Fatalf("tasks = %v", got)
	}
}

func TestAnAgentThatExitsTakesItsSubagentsWithIt(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	lead := h.agentIn(1, "c1")
	lead.says(observed.PromptTaken{})
	kid := lead.starts("x", "Explore", "", false)
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Subagents) == 1 })

	lead.says(observed.Ended{Reason: agent.Finished})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return !a.Active() })
	// Late news from one of its subagents brings nothing back.
	kid.says(observed.ToolBegan{Call: "late"})
	if got := viewer.stateAfter(h, 1, "late"); got != domain.AgentNone {
		t.Fatalf("state = %v after late news", got)
	}
	h.agentIn(1, "c2").says(observed.Began{})
	if a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Active() }); a.Subagents != nil {
		t.Fatalf("a new agent should start with no subagents: %+v", a)
	}
}

// What an agent runs in a process of its own is not the window's agent.
func TestAnAgentThatAnotherRunsDoesNotTakeItsWindow(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	outer := h.agentIn(1, "c1")
	outer.says(observed.PromptTaken{}, observed.ToolBegan{Call: "t"})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State == domain.AgentWorking })
	inner := outer.runs("c2")
	inner.says(observed.Began{}, observed.PromptTaken{}, observed.TurnEnded{How: agent.Completed})
	if got := viewer.stateAfter(h, 1, "inner done"); got != domain.AgentWorking {
		t.Fatalf("state = %v, want the outer agent's", got)
	}
	inner.says(observed.Ended{Reason: agent.Finished})
	if got := viewer.stateAfter(h, 1, "inner gone"); got != domain.AgentWorking {
		t.Fatalf("state = %v, want the outer agent's", got)
	}
	h.clock.advance(time.Minute)
	outer.says(observed.TurnEnded{How: agent.Completed})
	viewer.eventsUntil(needsYou(1, domain.AgentIdle))
}

var overloaded = observed.TurnEnded{How: agent.Failed, Why: "API overloaded"}

func hasFailed(a domain.Agent) bool { return a.Failed && a.State == domain.AgentIdle }

func TestAFailedTurnShowsUntilTheNext(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h) // window 2 focused, so pane 1 is unwatched
	a := h.agentIn(1, "c1")
	a.says(observed.PromptTaken{}, overloaded)
	if got := agentOf(t, viewer, 1, hasFailed); got.Message.ForUser() != "API overloaded" || !got.Unseen {
		t.Fatalf("shown %+v", got)
	}
	viewer.eventsUntil(needsYou(1, domain.AgentIdle))
	a.says(observed.PromptTaken{})
	agentOf(t, viewer, 1, func(a domain.Agent) bool {
		return a.State == domain.AgentWorking && !a.Failed && a.Message.ForUser() == ""
	})

	a.says(overloaded)
	agentOf(t, viewer, 1, hasFailed)
	a.who.Conversation = "c2"
	a.says(observed.Began{})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State == domain.AgentIdle && !a.Failed && !a.Unseen })
}

func TestAFailuresKindIsKnownUntilTheNextTurn(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	a := h.agentIn(1, "c1")
	resets := time.Date(2026, 1, 31, 9, 30, 0, 0, time.UTC)
	for kind, want := range map[agent.FailureKind]domain.FailureKind{
		agent.FailureUnknown: domain.FailureUnknown, agent.Passing: domain.FailurePassing,
		agent.Limited: domain.FailureLimited, agent.NeedsPerson: domain.FailureNeedsPerson,
	} {
		a.says(observed.PromptTaken{}, observed.TurnEnded{How: agent.Failed, Kind: kind, Resets: resets})
		got := agentOf(t, viewer, 1, hasFailed)
		if got.Failure != want || got.Resets.Equal(resets) != (want == domain.FailureLimited) {
			t.Errorf("%v shows as %v, resets %v", kind, got.Failure, got.Resets)
		}
		a.says(observed.PromptTaken{})
		agentOf(t, viewer, 1, func(a domain.Agent) bool {
			return a.State == domain.AgentWorking && a.Failure == domain.FailureUnknown && a.Resets.IsZero()
		})
	}
}

func TestAFailedAgentsSubagentsComeFirst(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	a := h.agentIn(1, "c1")
	a.says(observed.PromptTaken{})
	bg := a.starts("bg1", "worker", "", true)
	a.says(overloaded)
	if got := viewer.stateAfter(h, 1, "alone"); got != domain.AgentWorking {
		t.Fatalf("with a subagent still working the window is %v", got)
	}
	bg.says(observed.Asked{Kind: agent.Permission, Text: "Allow rm?"})
	agentOf(t, viewer, 1, func(a domain.Agent) bool {
		return a.State == domain.AgentBlocked && !a.Failed && a.Message.ForUser() == "Allow rm?"
	})
	bg.says(observed.NobodyWaits{}, observed.Ended{Reason: agent.Finished})
	if got := viewer.stateAfter(h, 1, "a moment"); got != domain.AgentWorking {
		t.Fatalf("its subagent's end may yet wake it, but it is %v", got)
	}
	h.clock.advance(wakeGrace)
	if got := agentOf(t, viewer, 1, hasFailed); got.Message.ForUser() != "API overloaded" || !got.Unseen {
		t.Fatalf("shown %+v", got)
	}
}

func TestASubagentsFailureIsItsOwn(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	a := h.agentIn(1, "c1")
	a.says(observed.PromptTaken{})
	kid := a.starts("k", "worker", "", true)
	kid.says(overloaded, observed.Ended{Reason: agent.Finished})
	got := agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Subagents) == 1 && a.Subagents[0].Finished() })
	if task := got.Subagents[0]; !task.Failed || task.Message.ForUser() != "API overloaded" || got.State != domain.AgentWorking {
		t.Fatalf("shown %+v", got)
	}
	a.says(observed.TurnEnded{How: agent.Completed})
	if got := agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State == domain.AgentIdle }); got.Failed {
		t.Fatalf("the agent itself did not fail: %+v", got)
	}
}

func TestASubagentsOwnSubagentShowsAndBlocksTheWindow(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	lead := h.agentIn(1, "c1")
	lead.says(observed.PromptTaken{})
	x := lead.starts("x", "Plan", "Plan it", true)
	y := x.starts("y", "Explore", "Map it", false)
	lead.says(observed.TurnEnded{How: agent.Completed})
	y.says(observed.Asked{Kind: agent.Permission, Text: "Allow make?"})

	evs := viewer.eventsUntil(needsYou(1, domain.AgentBlocked))
	a := evs[len(evs)-1].(domain.AgentNeedsYou).Agent.Agent
	if got := subagentStates(a.Subagents); a.Message.ForUser() != "Allow make?" || !slices.Equal(got, []string{"x:working", "y:blocked"}) || a.Subagents[1].Description.ForUser() != "Map it" {
		t.Fatalf("agent = %+v", a)
	}
	x.says(observed.Ended{Reason: agent.Stopped})
	a = agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State != domain.AgentBlocked })
	if got := subagentStates(a.Subagents); !slices.Equal(got, []string{"x:idle", "y:idle"}) {
		t.Fatalf("tasks = %v", got)
	}
}

// Its screen alone tells of most agents, so that must be enough to forget by.
func TestAgentsLongGoneAreForgottenWhateverIsHeard(t *testing.T) {
	t.Parallel()
	clock := &clock{now: time.Unix(1_000_000, 0)}
	p := &fakeProcesses{over: queue.New[observed.Process]()}
	l := newLifeService(p, clock.Now)
	for i := range 200 {
		who := observed.Origin{Harness: "claude", Window: "1", Process: observed.Process{PID: 100 + i, Started: 1}}
		l.observe([]observed.Observation{{Who: who, At: clock.Now(), What: observed.Began{}}})
		p.over.Push(who.Process)
		l.takeEnded()
		// News that comes once it is gone has it watched again, until that is
		// told as well.
		l.observe([]observed.Observation{{Who: who, At: clock.Now(), What: observed.PromptTaken{}}})
		p.over.Push(who.Process)
		l.takeEnded()
		clock.advance(time.Hour)
	}
	if len(l.watched) != 0 {
		t.Errorf("%d processes are still taken to be watched", len(l.watched))
	}
	clock.advance(2 * agentMemory)
	l.take(observed.Observation{Who: observed.Origin{Harness: "aider", Window: "2"}, At: clock.Now(), What: observed.Began{}})
	if n := len(l.life.Agents()); n != 1 {
		t.Errorf("%d agents are kept, want the one that runs", n)
	}
}

// A sandbox can say nonsense through its gate without end, which is not to fill the disk.
func TestTheLogGetsAFewLinesAMinuteAboutOneWindow(t *testing.T) {
	t.Parallel()
	clock := &clock{now: time.Unix(1_000_000, 0)}
	l := newLifeService(nil, clock.Now)
	var lines []string
	l.logf = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	nonsense := func(window string) {
		l.take(observed.Observation{Who: observed.Origin{Harness: "claude", Window: window}, At: clock.Now(), What: observed.TurnEnded{}})
	}
	for range 1000 {
		nonsense("1")
	}
	nonsense("2")
	if len(lines) != maxLogged+1 || !strings.HasPrefix(lines[maxLogged], "agent in pane 2: ") {
		t.Fatalf("the log got %d lines: %q", len(lines), lines)
	}
	lines = nil
	clock.advance(sweepEvery)
	nonsense("1")
	if len(lines) != 2 || lines[0] != fmt.Sprintf("agent in pane 1: left out %d more lines like these", 1000-maxLogged) {
		t.Errorf("a minute later the log got %q", lines)
	}
}
