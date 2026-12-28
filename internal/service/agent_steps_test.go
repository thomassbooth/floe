package service

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
	"github.com/thomassbooth/floe/internal/queue"
)

func (c *testClient) followSteps() {
	c.t.Helper()
	if r := result(c.t, c.c.Request(domain.FollowSteps{})); r.Err != nil {
		c.t.Fatal(r.Err)
	}
}

// steps returns the next n steps in brief.
func (c *testClient) steps(n int) []string {
	c.t.Helper()
	var out []string
	for len(out) < n {
		s, ok := c.next().(domain.AgentStep)
		if !ok {
			continue
		}
		line := fmt.Sprintf("%s %s", s.Agent, s.What)
		for _, w := range []string{s.Turn, s.Call, s.Tool, s.Asks, s.How, s.Text} {
			if w != "" {
				line += " " + w
			}
		}
		out = append(out, line)
	}
	return out
}

func TestClientsThatAskHearWhatAgentsDo(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	bystander := twoWindows(h)
	follower := h.connect()
	follower.followSteps()

	a := h.agentIn(1, "c1")
	a.says(observed.PromptTaken{})
	a.says(observed.ToolBegan{Call: "t1", Tool: "Agent"}, observed.ChildAnnounced{Details: observed.Details{Kind: "Explore", About: "Survey"}})
	a.child("s1").says(observed.Began{Kind: "Explore"}, observed.Asked{Request: "q1", Kind: agent.Permission, Text: "Run\nit?"})
	a.child("s1").says(observed.Settled{Request: "q1"}, observed.Ended{Reason: agent.Finished})
	a.says(observed.ToolEnded{Call: "t1"}, fails)

	want := []string{
		"agent-1 agent_started", "agent-1 turn_started 1.1", "agent-1 tool_started 1.1 t1 Agent",
		"agent-2 child_started Survey", "agent-2 turn_started 1.1", "agent-2 asked 1.1 permission Run it?",
		"agent-2 settled answered", "agent-2 turn_ended 1.1 completed", "agent-2 child_ended finished",
		"agent-1 tool_ended 1.1 t1 Agent", "agent-1 turn_ended 1.1 failed overloaded",
	}
	if got := follower.steps(len(want)); !slices.Equal(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}

	for {
		s, ok := bystander.nextUnless(t)
		if !ok {
			break
		}
		if _, is := s.(domain.AgentStep); is {
			t.Fatalf("one that did not ask was sent %+v", s)
		}
	}
}

// nextUnless reports false once no event has come for a moment.
func (c *testClient) nextUnless(t *testing.T) (domain.Event, bool) {
	t.Helper()
	select {
	case ev := <-c.c.Events():
		return ev, true
	case <-time.After(100 * time.Millisecond):
		return nil, false
	}
}

func TestAStepSaysWhereAndWhenItWas(t *testing.T) {
	t.Parallel()
	p := &fakeProcesses{over: queue.New[observed.Process]()}
	h := startWatched(t, p)
	viewer := twoWindows(h)
	follower := h.connect()
	follower.followSteps()
	a := h.agentIn(1, "c1")
	at := h.clock.Now().Add(-3 * time.Second)
	a.send(domain.ObserveAgent{Observations: []observed.Observation{{Who: a.child("s1").who, At: at, What: observed.PromptTaken{}}}})
	var step domain.AgentStep
	for step.What != domain.StepChildStarted {
		step, _ = follower.next().(domain.AgentStep)
	}
	want := domain.AgentStep{
		What: domain.StepChildStarted, At: at, SessionName: step.SessionName, Window: 1, Pane: 1,
		Kind: "claude", Agent: "agent-2", Parent: "agent-1", Subagent: "s1",
	}
	if step != want || step.SessionName == "" {
		t.Errorf("got  %+v\nwant %+v", step, want)
	}

	// The end of its process is only heard of once its window has closed.
	h.host.Kill(1)
	viewer.layoutUntil(windows(1))
	p.over.Push(a.who.Process)
	for step.What != domain.StepAgentEnded {
		step, _ = follower.next().(domain.AgentStep)
	}
	if step.Pane != 1 || step.Window != 1 || step.SessionName != want.SessionName || step.How != "unknown" {
		t.Errorf("after its window closed: %+v", step)
	}
}

// Tool calls can be many, so a client that does not read must cost no more than
// so much, and be told that it missed some.
func TestAClientThatDoesNotReadLosesStepsAndIsTold(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	twoWindows(h)
	slow := h.connect()
	slow.followSteps()
	a := h.agentIn(1, "c1")
	a.says(observed.PromptTaken{})
	for i := range domain.MaxStepsQueued {
		call := agent.ToolCallID(fmt.Sprint("t", i))
		a.says(observed.ToolBegan{Call: call, Tool: "Read"}, observed.ToolEnded{Call: call})
	}
	a.says(completes)

	steps, lost := 0, 0
	for {
		ev, ok := slow.nextUnless(t)
		if !ok {
			break
		}
		if s, is := ev.(domain.AgentStep); is {
			steps++
			if s.What == domain.StepsLost {
				lost++
			}
		}
	}
	// One was on its way already, and the gap comes on top.
	if steps > domain.MaxStepsQueued+2 || lost != 1 {
		t.Errorf("it got %d steps and was told %d times that some are lost", steps, lost)
	}
	a.says(observed.PromptTaken{})
	if got := slow.steps(1); got[0] != "agent-1 turn_started 1.2" {
		t.Errorf("after it caught up: %q", got)
	}
}
