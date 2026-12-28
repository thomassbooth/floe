package service

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// Someone sets the clock an hour back, or the network does.
func TestAnAgentIsFollowedOnAfterTheClockWentBack(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	follower := h.connect()
	follower.apply(domain.FollowSteps{})
	hooked, seen := h.agentIn(1, "c1"), func(st domain.AgentState) { h.seeAgent(2, st, true) }
	hooked.says(observed.PromptTaken{})
	seen(domain.AgentIdle)
	viewer.layoutUntil(agentState(2, domain.AgentIdle))

	h.clock.advance(-time.Hour)
	hooked.says(observed.TurnEnded{How: agent.Completed})
	viewer.layoutUntil(agentState(1, domain.AgentIdle))
	hooked.says(observed.PromptTaken{})
	viewer.layoutUntil(agentState(1, domain.AgentWorking))
	seen(domain.AgentBlocked)
	viewer.layoutUntil(agentState(2, domain.AgentBlocked))
	h.seeAgent(1, domain.AgentIdle, true)
	viewer.stateAfter(h, 1, "a look")
	h.clock.advance(screenGrace)
	viewer.layoutUntil(agentState(1, domain.AgentIdle))

	// Those who are told go by the clock on the wall.
	for {
		if step, ok := follower.next().(domain.AgentStep); ok && step.What == domain.StepAsked {
			if now := h.clock.Now(); step.At.After(now) || now.Sub(step.At) > time.Minute {
				t.Fatalf("it is said to have asked at %v, and it is %v", step.At, now)
			}
			return
		}
	}
}

func TestTheAgentClockNeverGoesBack(t *testing.T) {
	t.Parallel()
	wall := &clock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	c := &agentClock{wall: wall.Now}
	began := c.Now()
	wall.advance(-time.Hour)
	if got := c.Now(); !got.Equal(began) {
		t.Fatalf("it went from %v to %v", began, got)
	}
	wall.advance(time.Second)
	if got := c.heard(wall.Now()); !got.Equal(began.Add(time.Second)) {
		t.Errorf("what happens now counts as of %v, not a second after %v", got, began)
	}
	if got := c.heard(wall.Now().Add(time.Hour)); got.After(c.Now()) {
		t.Errorf("what was said to happen before the clock went back is yet to come, at %v", got)
	}
	if got := c.told(c.Now()); !got.Equal(wall.Now()) {
		t.Errorf("it tells %v at %v", got, wall.Now())
	}
}
