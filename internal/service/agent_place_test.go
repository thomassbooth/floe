package service

import (
	"fmt"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// shared is a server that runs the hooks of every window's agent.
type shared struct {
	h *harness
	c *testClient
}

func (s shared) says(conversation, child, turn string, what ...observed.Claim) {
	s.h.t.Helper()
	var c domain.ObserveAgent
	for _, w := range what {
		s.h.clock.advance(time.Millisecond)
		c.Observations = append(c.Observations, observed.Observation{
			Who: observed.Origin{Harness: "mill", Conversation: conversation, Child: child}, Turn: turn, At: s.h.clock.Now(), What: w,
		})
	}
	if r := result(s.h.t, s.c.c.Request(c)); r.Err != nil {
		s.h.t.Fatal(r.Err)
	}
}

// shows has the agent in a pane, a process of its own, show a conversation.
func (s shared) shows(pane domain.PaneID, pid int, st domain.AgentState, conversation string) {
	s.h.host.notify(domain.PaneNotice{
		Pane: pane, Kind: domain.NoticeAgent, Text: "mill", Agent: st, Sure: true,
		Conversation: conversation, Process: observed.Process{PID: pid, Started: 1},
	})
}

func TestWhatIsSaidWithoutAWindowGoesByItsConversation(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	s := shared{h, h.connect()}
	s.shows(1, 10, domain.AgentIdle, "")
	s.shows(2, 20, domain.AgentIdle, "")
	viewer.layoutUntil(agentState(2, domain.AgentIdle))

	s.says("talk-b", "", "t1", observed.PromptTaken{})
	s.says("talk-b", "", "t1", observed.ChildDescribed{Child: "kid", Details: observed.Details{Background: true}})
	s.says("talk-b", "kid", "k1", observed.Began{})
	s.says("talk-b", "", "t1", observed.TurnEnded{How: agent.Completed})
	if got := viewer.stateAfter(h, 2, "held"); got != domain.AgentIdle {
		t.Fatalf("state = %v before the window says which conversation it shows", got)
	}
	s.shows(2, 20, domain.AgentIdle, "talk-b")
	snap := viewer.layoutUntil(agentState(2, domain.AgentWorking))
	if got := view(t, snap, 2).Agent.Subagents; len(got) != 1 {
		t.Errorf("subagents = %+v, want the one that goes on", got)
	}
	if got := view(t, snap, 1).Agent.State; got != domain.AgentIdle {
		t.Errorf("the other window is %v", got)
	}

	// The start of an ID will do.
	s.shows(1, 10, domain.AgentIdle, "talk-a")
	s.says("talk-a-in-full", "", "t1", observed.PromptTaken{}, observed.Asked{Kind: agent.Permission, Text: "Allow rm?"})
	viewer.layoutUntil(agentState(1, domain.AgentBlocked))
}

func TestAnAgentThatGoesOnToAnotherConversationIsKnownByItsScreen(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	s := shared{h, h.connect()}
	s.shows(1, 10, domain.AgentIdle, "old")
	s.says("old", "", "t1", observed.PromptTaken{})
	s.says("old", "", "t1", observed.ChildDescribed{Child: "kid", Details: observed.Details{Background: true}})
	s.says("old", "kid", "k1", observed.Began{})
	s.says("old", "", "t1", observed.TurnEnded{How: agent.Completed})
	viewer.layoutUntil(agentState(1, domain.AgentWorking))

	s.shows(1, 10, domain.AgentIdle, "")
	s.says("old", "kid", "k1", observed.Ended{Reason: agent.Finished})
	viewer.stateAfter(h, 1, "its subagent is over")
	h.clock.advance(wakeGrace)
	viewer.layoutUntil(agentState(1, domain.AgentIdle))

	s.shows(1, 10, domain.AgentWorking, "")
	viewer.stateAfter(h, 1, "maybe a blink")
	h.clock.advance(blinkGrace)
	viewer.layoutUntil(agentState(1, domain.AgentWorking))
	s.says("old", "", "", observed.TurnEnded{How: agent.Interrupted})
	if got := viewer.stateAfter(h, 1, "the old one is over"); got != domain.AgentWorking {
		t.Fatalf("state = %v, want working on the new one", got)
	}
	s.shows(1, 10, domain.AgentIdle, "")
	viewer.layoutUntil(agentState(1, domain.AgentIdle))
}

func TestAQuestionWaitsForTheWindowToSayWhichConversationItShows(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	server := h.connect()
	dialog := &domain.Dialog{Action: domain.CallRun, Title: "Run?", Text: "$ touch a", New: "touch a", Cursor: 1, Rows: []domain.DialogRow{
		{Number: 1, Text: "Yes, proceed"}, {Number: 2, Text: "No, and tell Codex what to do differently"},
	}}
	// Both windows show the same.
	shows := func(pane domain.PaneID, conversation string) {
		h.host.show(pane, dialog)
		h.host.notify(domain.PaneNotice{
			Pane: pane, Kind: domain.NoticeAgent, Text: "codex", Agent: domain.AgentBlocked, Dialog: dialog,
			Conversation: conversation, Process: observed.Process{PID: int(pane), Started: 1},
		})
	}
	shows(1, "")
	shows(2, "")
	who := observed.Origin{Harness: "codex", Conversation: "talk-b"}
	for _, c := range []domain.ObserveAgent{
		{Observations: []observed.Observation{{Who: who, At: h.clock.Now(), What: observed.PromptTaken{}}}},
		{Observations: []observed.Observation{{Who: who, At: h.clock.Now(), What: observed.ToolBegan{Call: "c0", Tool: "Bash"}}}, Call: touchCall("c0")},
		{Observations: []observed.Observation{{Who: who, At: h.clock.Now(), What: observed.ToolEnded{Call: "c0"}}}},
		{Observations: []observed.Observation{{Who: who, At: h.clock.Now(), What: observed.ToolBegan{Call: "c1", Tool: "Bash"}}}, Call: touchCall("c1")},
	} {
		if r := result(t, server.c.Request(c)); r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	for _, w := range result(t, server.c.Request(domain.ListWindows{})).Windows {
		if w.Agent.Question.Any() {
			t.Fatalf("pane %d has a question before its window is known", w.Pane)
		}
	}
	shows(2, "talk-b")
	q := agentOf(t, viewer, 2, func(a domain.Agent) bool { return a.Question.Any() }).Question
	for _, w := range result(t, server.c.Request(domain.ListWindows{})).Windows {
		if w.Pane == 1 && w.Agent.Question.Any() {
			t.Fatalf("the other window has the question %+v", w.Agent.Question)
		}
	}
	h.host.setBusy(2, true)
	reply := server.c.Request(domain.AnswerAgent{Pane: 2, Question: q.ForUser().ID, Answers: []domain.Answer{{Picks: []int{2}}}})
	result(t, server.c.Request(domain.ListWindows{}))
	h.clock.advance(answerSettle)
	eventually(t, func() bool { return h.host.typed(2) == "2" })
	h.host.show(2, nil)
	h.host.notify(domain.PaneNotice{Pane: 2, Kind: domain.NoticeAgent, Text: "codex", Agent: domain.AgentWorking, Conversation: "talk-b", Process: observed.Process{PID: 2, Started: 1}})
	if r := result(t, reply); r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := h.host.typed(1); got != "" {
		t.Errorf("typed %q in the other window", got)
	}
}

func TestWhatNoWindowEverShowsIsNotKeptForGood(t *testing.T) {
	t.Parallel()
	p := newPlaceService()
	for i := range 3 * maxHeldTalks {
		for range 2 * maxHeldEach {
			p.find([]observed.Observation{{Who: observed.Origin{Harness: "mill", Conversation: fmt.Sprint(i)}, What: observed.PromptTaken{}}}, touchCall("c"))
		}
	}
	if len(p.held) != maxHeldTalks || len(p.heldOrder) != maxHeldTalks {
		t.Errorf("holds %d conversations, %d in order", len(p.held), len(p.heldOrder))
	}
	for talk, held := range p.held {
		if len(held.observations) != maxHeldEach || len(held.calls) != maxHeldCalls {
			t.Errorf("holds %d of %v, and %d calls", len(held.observations), talk, len(held.calls))
		}
	}
}

func TestAHooksOwnWindowCountsUntilTheConversationGoesOnElsewhere(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	twoWindows(h)
	s := shared{h, h.connect()}
	window := func() domain.PaneID {
		t.Helper()
		r := result(t, s.c.c.Request(domain.FindConversation{Conversation: domain.Conversation{Kind: "mill", ID: "talk"}}))
		if len(r.Windows) == 0 {
			return 0
		}
		return r.Windows[0].Pane
	}
	says := func(pane domain.PaneID, pid int) {
		t.Helper()
		who := observed.Origin{Harness: "mill", Conversation: "talk", Process: observed.Process{PID: pid, Started: 1}}
		c := domain.ObserveAgent{Pane: pane, Observations: []observed.Observation{{Who: who, At: h.clock.Now(), What: observed.PromptTaken{}}}}
		if r := result(t, s.c.c.Request(c)); r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	if got := window(); got != 0 {
		t.Fatalf("in pane %d before anything is said", got)
	}
	for _, pane := range []domain.PaneID{1, 2} {
		says(pane, 10*int(pane))
		if got := window(); got != pane {
			t.Fatalf("in pane %d, want %d, where it was last", got, pane)
		}
	}
	s.says("talk", "", "t1", observed.PromptTaken{})
	if got := window(); got != 0 {
		t.Fatalf("in pane %d once a shared server has it", got)
	}
}
