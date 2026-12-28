package service

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestATerminalThatShowsAnotherMachineStillHearsOfAgents(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	a := h.connect() // never attached
	result(t, a.c.Request(domain.TerminalFocus{Focused: true, Aside: true}))
	b := twoWindows(h) // window 2 focused

	// Someone is at b, so a hears nothing.
	h.agentIs(1, domain.AgentBlocked, "")
	b.eventsUntil(needsYou(1, domain.AgentBlocked))
	h.agentIs(1, domain.AgentWorking, "")
	if n := countNeedsYou(a.eventsUntil(listed(1, domain.AgentWorking))); n != 0 {
		t.Fatalf("a was asked %d times", n)
	}

	result(t, b.c.Request(domain.TerminalFocus{Focused: false}))
	h.agentIs(1, domain.AgentBlocked, "")
	a.eventsUntil(needsYou(1, domain.AgentBlocked))
	h.agentIs(1, domain.AgentWorking, "")
	if n := countNeedsYou(b.eventsUntil(listed(1, domain.AgentWorking))); n != 0 {
		t.Fatalf("b was asked %d times too", n)
	}
}

func TestLeavingForAnotherMachineIsNoActivityAndSeesNothing(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	v := h.open()
	result(t, v.c.Request(domain.TerminalFocus{Focused: true, Aside: true}))
	h.agentIs(1, domain.AgentWorking, "")
	h.agentIs(1, domain.AgentIdle, "")
	v.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 1).Agent.Done() })
	v.eventsUntil(needsYou(1, domain.AgentIdle))

	result(t, v.c.Request(domain.TerminalFocus{Focused: false, Aside: true}))
	result(t, v.c.Request(domain.TerminalFocus{Focused: true, Aside: true}))
	// Any change sends the layout again.
	v.apply(domain.RenameWindow{Name: "logs"})
	if s := v.layoutUntil(func(s domain.Snapshot) bool { return s.Windows[0].Name == "logs" }); !view(t, s, 1).Agent.Done() {
		t.Fatal("it counts as seen")
	}
	v.apply(domain.TerminalFocus{Focused: true})
	v.layoutUntil(func(s domain.Snapshot) bool { return !view(t, s, 1).Agent.Done() })
}

// The first window of a session that a client goes to is not one it sees on the
// way to the second.
func TestShowingAWindowSeesOnlyThatOne(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	a := twoWindows(h) // window 2 focused
	result(t, a.c.Request(domain.TerminalFocus{Focused: false}))
	h.agentIs(2, domain.AgentWorking, "")
	h.agentIs(2, domain.AgentIdle, "")
	a.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 2).Agent.Done() })

	b := h.connect()
	if r := result(t, b.c.Request(domain.ShowWindow{Session: 1, Window: 1})); r.Err != nil {
		t.Fatal(r.Err)
	}
	s := b.layout()
	if s.Focused != 1 || !view(t, s, 2).Agent.Done() {
		t.Fatalf("focused %d, and window 2 counts as seen", s.Focused)
	}
}
