package service

import (
	"slices"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// reporter sends reports the way a Claude Code agent's hooks in one pane
// do, each hook later than the one before.
type reporter struct {
	t    *testing.T
	c    *testClient
	pane domain.PaneID
	seq  int64
}

// send reports under one order number, as one hook does.
func (r *reporter) send(reports ...domain.ReportAgent) {
	r.t.Helper()
	r.seq++
	for _, rep := range reports {
		rep.Pane, rep.Kind, rep.Seq = r.pane, "claude", r.seq
		if res := result(r.t, r.c.c.Request(rep)); res.Err != nil {
			r.t.Fatal(res.Err)
		}
	}
}

func main(state domain.AgentState) domain.ReportAgent {
	return domain.ReportAgent{State: state}
}

func task(t domain.TaskReport) domain.ReportAgent { return domain.ReportAgent{Task: &t} }

// agentOf waits for a layout in which the agent of the window with pane,
// which twoWindows gives the same number, matches ok.
func agentOf(t *testing.T, c *testClient, pane domain.PaneID, ok func(domain.Agent) bool) domain.Agent {
	t.Helper()
	id := domain.WindowID(pane)
	return view(t, c.layoutUntil(func(s domain.Snapshot) bool { return ok(view(t, s, id).Agent) }), id).Agent
}

func taskStates(tasks []domain.Task) []string {
	var out []string
	for _, t := range tasks {
		out = append(out, t.ID+":"+t.State.String())
	}
	return out
}

func TestAForegroundRunShowsTheAgentsSubagents(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h) // window 2 focused
	r := &reporter{t: t, c: h.connect(), pane: 1}

	r.send(main(domain.AgentWorking))
	r.send(main(domain.AgentWorking),
		task(domain.TaskReport{Kind: "Explore", Description: "List text files", State: domain.AgentWorking}))
	r.send(main(domain.AgentWorking),
		task(domain.TaskReport{Kind: "Explore", Description: "Read the notes", State: domain.AgentWorking}))
	r.send(task(domain.TaskReport{ID: "a1", Kind: "Explore", State: domain.AgentWorking}))
	r.send(task(domain.TaskReport{ID: "a2", Kind: "Explore", State: domain.AgentWorking}))

	a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Tasks) == 2 && a.Tasks[1].ID == "a2" })
	if a.State != domain.AgentWorking ||
		a.Tasks[0].Description != "List text files" || a.Tasks[0].ID != "a1" ||
		a.Tasks[1].Description != "Read the notes" {
		t.Fatalf("agent = %+v", a)
	}

	r.send(task(domain.TaskReport{ID: "a1", Kind: "Explore", State: domain.AgentIdle}))
	r.send(task(domain.TaskReport{ID: "a1", Kind: "Explore", Description: "List text files", State: domain.AgentIdle}))
	r.send(task(domain.TaskReport{ID: "a2", Kind: "Explore", State: domain.AgentIdle}))
	r.send(domain.ReportAgent{State: domain.AgentIdle, Settled: true})

	a = agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State == domain.AgentIdle })
	if !a.Done() || !slices.Equal(taskStates(a.Tasks), []string{"a1:idle", "a2:idle"}) {
		t.Fatalf("agent = %+v", a)
	}
	list := viewer.agentsUntil(func(l []domain.WindowInfo) bool {
		return len(l) == 1 && l[0].Agent.Done()
	})
	if len(list[0].Agent.Tasks) != 2 {
		t.Fatalf("listed %+v", list[0].Agent)
	}

	// A new conversation leaves them behind.
	r.send(domain.ReportAgent{State: domain.AgentIdle, NewConversation: true})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Tasks == nil })
}

func TestAnAgentIsNotDoneWhileASubagentWorksInTheBackground(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h) // window 2 focused, so pane 1 is unwatched
	r := &reporter{t: t, c: h.connect(), pane: 1}
	bg := domain.TaskReport{ID: "bg1", Kind: "general-purpose", Description: "Survey the tests", State: domain.AgentWorking}

	r.send(main(domain.AgentWorking))
	r.send(main(domain.AgentWorking),
		task(domain.TaskReport{Kind: bg.Kind, Description: bg.Description, State: domain.AgentWorking}))
	r.send(task(bg)) // launched in the background, which names it
	r.send(domain.ReportAgent{State: domain.AgentIdle, Settled: true, Running: []domain.TaskReport{bg}})
	r.send(task(domain.TaskReport{ID: "bg1", Kind: bg.Kind, State: domain.AgentWorking}))

	a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Tasks) == 1 && a.Tasks[0].ID == "bg1" })
	if a.State != domain.AgentWorking || a.Done() {
		t.Fatalf("with a subagent still working the window is working: %+v", a)
	}

	// The subagent finishing wakes the agent to read what it found, so it
	// is still not done.
	r.send(task(domain.TaskReport{ID: "bg1", Kind: bg.Kind, State: domain.AgentIdle}))
	a = agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Tasks) == 1 && a.Tasks[0].Finished() })
	if a.State != domain.AgentWorking || a.Done() {
		t.Fatalf("the agent has yet to take in the result: %+v", a)
	}

	r.send(main(domain.AgentWorking))
	evs := viewer.eventsUntil(listed(1, domain.AgentWorking))
	r.send(domain.ReportAgent{State: domain.AgentIdle, Settled: true})
	evs = append(evs, viewer.eventsUntil(needsYou(1, domain.AgentIdle))...)
	if n := countNeedsYou(evs); n != 1 {
		t.Fatalf("asked to notify %d times; want once, when it was really done", n)
	}
	a = evs[len(evs)-1].(domain.AgentNeedsYou).Agent.Agent
	if !a.Done() || len(a.Tasks) != 1 {
		t.Fatalf("agent = %+v", a)
	}
}

func TestAFinishedSubagentGoesAfterAWhile(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	r := &reporter{t: t, c: h.connect(), pane: 1}
	finish := func(id string) {
		t.Helper()
		r.send(task(domain.TaskReport{ID: id, Kind: "Explore", State: domain.AgentIdle}))
	}
	r.send(main(domain.AgentWorking),
		task(domain.TaskReport{ID: "a", Kind: "Explore", State: domain.AgentWorking}),
		task(domain.TaskReport{ID: "b", Kind: "Explore", State: domain.AgentWorking}),
		task(domain.TaskReport{ID: "c", Kind: "Explore", State: domain.AgentWorking}))
	finish("a")
	h.clock.advance(taskLinger / 2)
	finish("b")

	// A prompt in the meantime takes none of them away.
	r.send(main(domain.AgentIdle))
	r.send(main(domain.AgentWorking))
	a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Tasks) == 3 && a.Tasks[1].Finished() })
	if got := taskStates(a.Tasks); !slices.Equal(got, []string{"a:idle", "b:idle", "c:working"}) {
		t.Fatalf("tasks = %v", got)
	}

	// Each goes in its own time, and one still at work stays.
	h.clock.advance(taskLinger / 2)
	a = agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Tasks) < 3 })
	if got := taskStates(a.Tasks); !slices.Equal(got, []string{"b:idle", "c:working"}) {
		t.Fatalf("tasks = %v", got)
	}
	h.clock.advance(taskLinger / 2)
	a = agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Tasks) < 2 })
	if got := taskStates(a.Tasks); !slices.Equal(got, []string{"c:working"}) {
		t.Fatalf("tasks = %v", got)
	}
}

func TestABlockedSubagentBlocksItsWindow(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	r := &reporter{t: t, c: h.connect(), pane: 1}
	r.send(domain.ReportAgent{State: domain.AgentIdle, Settled: true, Running: []domain.TaskReport{{ID: "x", Kind: "Plan"}}})
	r.send(task(domain.TaskReport{ID: "x", Kind: "Plan", State: domain.AgentBlocked, Message: "Allow rm -rf build?"}))

	evs := viewer.eventsUntil(needsYou(1, domain.AgentBlocked))
	a := evs[len(evs)-1].(domain.AgentNeedsYou).Agent.Agent
	if a.Message != "Allow rm -rf build?" || a.Tasks[0].Message != "Allow rm -rf build?" {
		t.Fatalf("agent = %+v", a)
	}

	// Answered, it works on, and so does the window.
	r.send(task(domain.TaskReport{ID: "x", Kind: "Plan", State: domain.AgentWorking}))
	if a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State != domain.AgentBlocked }); a.State != domain.AgentWorking || a.Message != "" {
		t.Fatalf("agent = %+v", a)
	}
}

func TestReportsAboutDifferentSubagentsAreNeverDroppedForEachOther(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()
	send := func(r domain.ReportAgent) {
		t.Helper()
		r.Pane = 1
		if res := result(t, script.c.Request(r)); res.Err != nil {
			t.Fatal(res.Err)
		}
	}
	// Hooks started in the order of their Seq, but reached floe backwards.
	// Each latest report asks something, so the questions show which
	// report won.
	send(domain.ReportAgent{State: domain.AgentWorking, Seq: 1})
	send(task(domain.TaskReport{ID: "b", Kind: "Explore", State: domain.AgentWorking}))
	send(domain.ReportAgent{Seq: 5, Task: &domain.TaskReport{ID: "a", Kind: "Explore", State: domain.AgentBlocked, Message: "a's latest"}})
	send(domain.ReportAgent{Seq: 4, State: domain.AgentBlocked, Message: "main's latest"})
	send(domain.ReportAgent{Seq: 3, Task: &domain.TaskReport{ID: "b", Kind: "Explore", State: domain.AgentBlocked, Message: "b's"}})
	// An announcement has no ID and is never dropped, however late.
	send(domain.ReportAgent{Seq: 2, Task: &domain.TaskReport{Kind: "Plan", Description: "plan", State: domain.AgentWorking}})
	// And this one really is older than a's latest.
	send(domain.ReportAgent{Seq: 4, Task: &domain.TaskReport{ID: "a", Kind: "Explore", State: domain.AgentWorking}})

	a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Tasks) == 3 })
	if a.Message != "main's latest" || a.Tasks[0].Message != "b's" || a.Tasks[1].Message != "a's latest" || a.Tasks[2].Description != "plan" {
		t.Fatalf("agent = %+v", a)
	}
}

func TestAnAgentThatExitsTakesItsSubagentsWithIt(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	r := &reporter{t: t, c: h.connect(), pane: 1}
	r.send(main(domain.AgentWorking), task(domain.TaskReport{ID: "x", Kind: "Explore", State: domain.AgentWorking}))
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Tasks) == 1 })

	r.send(domain.ReportAgent{State: domain.AgentNone})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return !a.Active() })
	// A late report from one of its subagents brings nothing back.
	r.send(task(domain.TaskReport{ID: "y", Kind: "Explore", State: domain.AgentWorking}))
	r.send(main(domain.AgentIdle))
	if a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Active() }); a.Tasks != nil {
		t.Fatalf("a new agent should start with no subagents: %+v", a)
	}

	// Back at the prompt, the same.
	r.send(main(domain.AgentWorking), task(domain.TaskReport{ID: "z", Kind: "Explore", State: domain.AgentWorking}))
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Tasks) == 1 })
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, AtPrompt: true})
	if a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return !a.Active() }); a.Tasks != nil {
		t.Fatalf("agent = %+v", a)
	}

	// An agent only seen on the screen has no subagents.
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "codex", Agent: domain.AgentWorking})
	if a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Active() }); a.Tasks != nil {
		t.Fatalf("agent = %+v", a)
	}
}
