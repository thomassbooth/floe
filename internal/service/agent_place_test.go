package service

import (
	"fmt"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// shared is a server that runs the hooks of every window's agent.
type shared struct {
	h *harness
	c *testClient
}

func (s shared) says(conversation, child, turn string, what ...lifecycle.Claim) {
	s.h.t.Helper()
	var c domain.ObserveAgent
	for _, w := range what {
		s.h.clock.advance(time.Millisecond)
		c.Observations = append(c.Observations, lifecycle.Observation{
			Who: lifecycle.Origin{Harness: "mill", Conversation: conversation, Child: child}, Turn: turn, At: s.h.clock.Now(), What: w,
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
		Conversation: conversation, Process: lifecycle.Process{PID: pid, Started: 1},
	})
}

func TestWhatIsSaidWithoutAWindowGoesByItsConversation(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	s := shared{h, h.connect()}
	s.shows(1, 10, domain.AgentIdle, "")
	s.shows(2, 20, domain.AgentIdle, "")
	viewer.layoutUntil(agentState(2, domain.AgentIdle))

	s.says("talk-b", "", "t1", lifecycle.PromptTaken{})
	s.says("talk-b", "", "t1", lifecycle.ChildDescribed{Child: "kid", Details: lifecycle.Details{Background: true}})
	s.says("talk-b", "kid", "k1", lifecycle.Began{})
	s.says("talk-b", "", "t1", lifecycle.TurnEnded{How: agent.Completed})
	if got := viewer.stateAfter(h, 2, "held"); got != domain.AgentIdle {
		t.Fatalf("state = %v before the window says which conversation it shows", got)
	}
	s.shows(2, 20, domain.AgentIdle, "talk-b")
	snap := viewer.layoutUntil(agentState(2, domain.AgentWorking))
	if got := view(t, snap, 2).Agent.Tasks; len(got) != 1 {
		t.Errorf("subagents = %+v, want the one that goes on", got)
	}
	if got := view(t, snap, 1).Agent.State; got != domain.AgentIdle {
		t.Errorf("the other window is %v", got)
	}

	// The start of an ID will do.
	s.shows(1, 10, domain.AgentIdle, "talk-a")
	s.says("talk-a-in-full", "", "t1", lifecycle.PromptTaken{}, lifecycle.Asked{Kind: agent.Permission, Text: "Allow rm?"})
	viewer.layoutUntil(agentState(1, domain.AgentBlocked))
}

func TestAnAgentThatGoesOnToAnotherConversationIsKnownByItsScreen(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	s := shared{h, h.connect()}
	s.shows(1, 10, domain.AgentIdle, "old")
	s.says("old", "", "t1", lifecycle.PromptTaken{})
	s.says("old", "", "t1", lifecycle.ChildDescribed{Child: "kid", Details: lifecycle.Details{Background: true}})
	s.says("old", "kid", "k1", lifecycle.Began{})
	s.says("old", "", "t1", lifecycle.TurnEnded{How: agent.Completed})
	viewer.layoutUntil(agentState(1, domain.AgentWorking))

	s.shows(1, 10, domain.AgentIdle, "")
	s.says("old", "kid", "k1", lifecycle.Ended{Reason: agent.Finished})
	viewer.stateAfter(h, 1, "its subagent is over")
	h.clock.advance(wakeGrace)
	viewer.layoutUntil(agentState(1, domain.AgentIdle))

	s.shows(1, 10, domain.AgentWorking, "")
	viewer.stateAfter(h, 1, "maybe a blink")
	h.clock.advance(blinkGrace)
	viewer.layoutUntil(agentState(1, domain.AgentWorking))
	s.says("old", "", "", lifecycle.TurnEnded{How: agent.Interrupted})
	if got := viewer.stateAfter(h, 1, "the old one is over"); got != domain.AgentWorking {
		t.Fatalf("state = %v, want working on the new one", got)
	}
	s.shows(1, 10, domain.AgentIdle, "")
	viewer.layoutUntil(agentState(1, domain.AgentIdle))
}

func TestWhatNoWindowEverShowsIsNotKeptForGood(t *testing.T) {
	p := newPlaceService()
	for i := range 3 * maxHeldTalks {
		for range 2 * maxHeldEach {
			p.find([]lifecycle.Observation{{Who: lifecycle.Origin{Harness: "mill", Conversation: fmt.Sprint(i)}, What: lifecycle.PromptTaken{}}})
		}
	}
	if len(p.held) != maxHeldTalks || len(p.heldOrder) != maxHeldTalks {
		t.Errorf("holds %d conversations, %d in order", len(p.held), len(p.heldOrder))
	}
	for talk, held := range p.held {
		if len(held) != maxHeldEach {
			t.Errorf("holds %d of %v", len(held), talk)
		}
	}
}
