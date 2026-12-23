package service

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/queue"
)

type fakeProcesses struct {
	mu      sync.Mutex
	watched []lifecycle.Process
	over    *queue.Unbounded[lifecycle.Process]
}

func (f *fakeProcesses) Watch(p lifecycle.Process) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.watched = append(f.watched, p)
}
func (f *fakeProcesses) Ended() <-chan struct{}         { return f.over.Ready() }
func (f *fakeProcesses) TakeEnded() []lifecycle.Process { return f.over.Drain() }

func (f *fakeProcesses) watches() []lifecycle.Process {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.watched)
}

// paneAgent is an agent in a pane that says what happens to it, as one does by
// its hooks.
type paneAgent struct {
	h    *harness
	c    *testClient
	pane domain.PaneID
	who  lifecycle.Origin
}

// agentIn returns a new agent, which has said nothing yet.
func (h *harness) agentIn(pane domain.PaneID, conversation string) *paneAgent {
	h.pids++
	return &paneAgent{h: h, c: h.connect(), pane: pane, who: lifecycle.Origin{
		Harness: "claude", Window: paneWindow(pane), Conversation: conversation,
		Process: lifecycle.Process{PID: h.pids, Started: 1},
	}}
}

// child is a subagent in the agent's process.
func (a *paneAgent) child(id string) *paneAgent {
	c := *a
	c.who.Child = id
	return &c
}

// runs returns another agent that this one runs, in a process of its own.
func (a *paneAgent) runs(conversation string) *paneAgent {
	inner := a.h.agentIn(a.pane, conversation)
	inner.who.Outer = []lifecycle.Process{a.who.Process}
	return inner
}

// send passes claims on as one hook does, each a moment after the last, along
// with what else c has.
func (a *paneAgent) send(c domain.ObserveAgent, what ...lifecycle.Claim) domain.Result {
	a.h.t.Helper()
	c.Pane = a.pane
	for _, w := range what {
		a.h.clock.advance(time.Millisecond)
		c.Observations = append(c.Observations, lifecycle.Observation{Who: a.who, At: a.h.clock.Now(), What: w})
	}
	return result(a.h.t, a.c.c.Request(c))
}

func (a *paneAgent) says(what ...lifecycle.Claim) {
	a.h.t.Helper()
	if r := a.send(domain.ObserveAgent{}, what...); r.Err != nil {
		a.h.t.Fatal(r.Err)
	}
}

// calls begins a tool call that floe may be able to answer for.
func (a *paneAgent) calls(c *domain.ToolCall) {
	a.h.t.Helper()
	if r := a.send(domain.ObserveAgent{Call: c}, lifecycle.ToolBegan{Call: agent.ToolCallID(c.ID), Tool: "Bash"}); r.Err != nil {
		a.h.t.Fatal(r.Err)
	}
}

// is has happen what takes the agent to a state.
func (a *paneAgent) is(st domain.AgentState, asks string) {
	a.h.t.Helper()
	switch st {
	case domain.AgentNone:
		a.says(lifecycle.Ended{Reason: agent.Finished})
	case domain.AgentIdle:
		a.says(lifecycle.Began{}, lifecycle.TurnEnded{How: agent.Completed})
	case domain.AgentWorking:
		a.says(lifecycle.PromptTaken{}, lifecycle.NobodyWaits{})
	case domain.AgentBlocked:
		a.says(lifecycle.PromptTaken{}, lifecycle.Asked{Kind: agent.Permission, Text: asks})
	}
}

// agentIs is for a test that cares only what state the agent in a pane is in.
func (h *harness) agentIs(pane domain.PaneID, st domain.AgentState, asks string) {
	h.t.Helper()
	if h.agents[pane] == nil {
		h.agents[pane] = h.agentIn(pane, "")
	}
	h.agents[pane].is(st, asks)
	if st == domain.AgentNone {
		delete(h.agents, pane)
	}
}

// startWatched is start with a watcher of processes.
func startWatched(t *testing.T, p ProcessWatcher) *harness {
	t.Helper()
	return startWith(t, newFakeHost(), Options{Processes: p})
}
