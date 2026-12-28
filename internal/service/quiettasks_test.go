package service

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestAnAgentThatIsDoneForItsLeaderCallsNobody(t *testing.T) {
	ends := func(h *harness, c *testClient, state domain.TaskState) {
		c.must(domain.EndTask{From: 2, State: state, Report: "GET /x"})
		h.rests(2)
		h.pass(c, time.Second)
	}
	for name, tc := range map[string]struct {
		from domain.PaneID
		do   func(h *harness, c *testClient)
		want int
	}{
		"done": {1, func(h *harness, c *testClient) { ends(h, c, domain.TaskDone) }, 0},
		"done, and later at work again": {1, func(h *harness, c *testClient) {
			ends(h, c, domain.TaskDone)
			h.works(2)
			h.rests(2)
		}, 1},
		"stuck":                  {1, func(h *harness, c *testClient) { ends(h, c, domain.TaskStuck) }, 1},
		"at rest without a word": {1, func(h *harness, c *testClient) { h.rests(2) }, 1},
		"done for the user":      {0, func(h *harness, c *testClient) { ends(h, c, domain.TaskDone) }, 1},
		"done with its leader gone": {1, func(h *harness, c *testClient) {
			h.agentIs(1, domain.AgentNone, "")
			ends(h, c, domain.TaskDone)
		}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			h, c := crew(t)
			h.works(1)
			c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: tc.from})
			h.types(2, 1, "build it")
			h.works(2)
			c.must(domain.Scripted{Pane: 1, Command: domain.FocusWindow{}}) // or someone looks at the agent
			calls := h.callsFor(2)
			tc.do(h, c)
			if n := calls.n(); n != tc.want {
				t.Errorf("the user was called %d times, want %d", n, tc.want)
			}
			c.agentUntil(2, func(a domain.Agent) bool { return a.Done() })
		})
	}
}

func TestALeaderStillCallsAsItRests(t *testing.T) {
	h, c := crew(t)
	h.works(1)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(2)
	c.must(domain.Scripted{Pane: 2, Command: domain.FocusWindow{}}) // or someone looks at the leader
	calls := h.callsFor(1)
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "GET /x"})
	h.rests(2)
	h.rests(1)
	h.types(1, 1, "> GET /x")
	h.works(1)
	h.rests(1)
	h.pass(c, time.Second)
	if n := calls.n(); n == 0 {
		t.Error("the user was not called for the leader")
	}
}
