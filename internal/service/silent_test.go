package service

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestAnAgentFinishingWhileTheClientIsSilentIsUnseen(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	v := h.open()
	h.agentIs(1, domain.AgentWorking, "")
	v.c.SetSilent(true)
	h.agentIs(1, domain.AgentIdle, "")
	v.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 1).Agent.Done() })
	v.eventsUntil(needsYou(1, domain.AgentIdle))

	// Back again, it stays done until someone does something there.
	v.c.SetSilent(false)
	if got := result(t, v.c.Request(domain.ListWindows{})); !got.Windows[0].Agent.Done() {
		t.Error("the agent was taken for seen as soon as the client was back")
	}
	v.apply(domain.SendKey{Key: domain.Key{Code: 'x', Text: "x"}})
	v.layoutUntil(func(s domain.Snapshot) bool { return !view(t, s, 1).Agent.Done() })

	// And someone counts as watching once more.
	h.agentIs(1, domain.AgentWorking, "")
	h.agentIs(1, domain.AgentIdle, "")
	if snap := v.layoutUntil(agentState(1, domain.AgentIdle)); view(t, snap, 1).Agent.Done() {
		t.Error("an agent that finishes in front of the user is unseen")
	}
}

func TestAClientBackFromSilenceIsStillInTheBackground(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	v := h.open()
	result(t, v.c.Request(domain.TerminalFocus{Focused: false}))
	v.c.SetSilent(true)
	v.c.SetSilent(false)
	h.agentIs(1, domain.AgentWorking, "")
	h.agentIs(1, domain.AgentIdle, "")
	v.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 1).Agent.Done() })
}

func TestATerminalThatAnswersIsNotifiedBeforeOneThatDoesNot(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	here := twoWindows(h) // window 2 focused
	gone := h.open()      // and used last
	gone.c.SetSilent(true)
	h.agentIs(1, domain.AgentBlocked, "")
	here.eventsUntil(needsYou(1, domain.AgentBlocked))
}
