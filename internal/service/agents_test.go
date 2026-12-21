package service

import (
	"errors"
	"slices"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// agents waits for the client to be sent a list of agents matching ok.
func (c *testClient) agentsUntil(ok func([]domain.WindowInfo) bool) []domain.WindowInfo {
	c.t.Helper()
	for {
		if ev, is := c.next().(domain.AgentsChanged); is && ok(ev.Agents) {
			return ev.Agents
		}
	}
}

func agentState(pane domain.PaneID, st domain.AgentState) func(domain.Snapshot) bool {
	return func(s domain.Snapshot) bool {
		for _, w := range s.Windows {
			if w.Pane == pane {
				return w.Agent.State == st
			}
		}
		return false
	}
}

func TestReportedAgentStateShowsOnItsWindowAndReachesEveryClient(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	other := h.connect() // not attached to anything

	r := result(t, other.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentBlocked, Message: "Allow?", Seq: 1}))
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	snap := viewer.layoutUntil(agentState(1, domain.AgentBlocked))
	if a := view(t, snap, 1).Agent; a.Kind != "claude" || a.Message != "Allow?" {
		t.Fatalf("agent = %+v", a)
	}
	list := other.agentsUntil(func(l []domain.WindowInfo) bool { return len(l) == 1 })
	if list[0].Window != 1 || list[0].Agent.State != domain.AgentBlocked {
		t.Fatalf("agents = %+v", list)
	}

	// A client that connects later hears about it at once.
	late := h.connect()
	late.agentsUntil(func(l []domain.WindowInfo) bool { return len(l) == 1 })
}

func TestOlderAgentReportsAreDropped(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()
	for _, r := range []domain.ReportAgent{
		{Pane: 1, Kind: "claude", State: domain.AgentWorking, Seq: 5},
		{Pane: 1, Kind: "claude", State: domain.AgentIdle, Seq: 3},
	} {
		if res := result(t, script.c.Request(r)); res.Err != nil {
			t.Fatal(res.Err)
		}
	}
	h.host.retitle(1, "marker") // something after the reports, to wait for
	snap := viewer.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 1).Title == "marker" })
	if got := view(t, snap, 1).Agent.State; got != domain.AgentWorking {
		t.Fatalf("state = %v, want working: the idle report was older", got)
	}
}

func TestReportsWinOverTheScreenUntilTheShellIsBack(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)

	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentIdle})
	viewer.layoutUntil(agentState(1, domain.AgentIdle))

	script := h.connect()
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, State: domain.AgentWorking, Seq: 1}))
	snap := viewer.layoutUntil(agentState(1, domain.AgentWorking))
	if k := view(t, snap, 1).Agent.Kind; k != "claude" {
		t.Fatalf("a report without a kind should take the one seen: %q", k)
	}

	// The screen says blocked, but the agent's own word stands.
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentBlocked})
	h.host.retitle(1, "marker")
	snap = viewer.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 1).Title == "marker" })
	if got := view(t, snap, 1).Agent.State; got != domain.AgentWorking {
		t.Fatalf("state = %v, want the reported working", got)
	}

	// Back at the prompt: the agent exited without saying so.
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, AtPrompt: true})
	viewer.layoutUntil(agentState(1, domain.AgentNone))
}

func TestReportFromAClosedWindowIsRefused(t *testing.T) {
	h := start(t, newFakeHost())
	twoWindows(h)
	script := h.connect()
	r := result(t, script.c.Request(domain.ReportAgent{Pane: 99, State: domain.AgentIdle}))
	if !errors.Is(r.Err, errWindowGone) {
		t.Fatalf("got %v", r.Err)
	}
}

func TestFocusAgentGoesToTheBlockedAgentInAnotherSession(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := h.open() // session 1, pane 1
	viewer.apply(domain.CreateSession{Name: "other"})
	viewer.layoutUntil(named("other")) // pane 2
	viewer.apply(domain.SplitWindow{Dir: domain.Right})
	viewer.layoutUntil(windows(2)) // pane 3, focused

	script := h.connect()
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentBlocked, Seq: 1}))
	r := result(t, viewer.c.Request(domain.FocusAgent{}))
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	snap := viewer.layoutUntil(named("1"))
	if w, _ := snap.FocusedWindow(); w.Pane != 1 {
		t.Fatalf("focused %+v", w)
	}

	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentWorking, Seq: 2}))
	r = result(t, viewer.c.Request(domain.FocusAgent{}))
	if !errors.Is(r.Err, errNoAgentWaiting) {
		t.Fatalf("no agent waits now, got %v", r.Err)
	}
}

func TestAgentFinishingInAnUnfocusedWindowIsDoneUntilShown(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h) // window 2 focused
	script := h.connect()
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentWorking, Seq: 1}))
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentIdle, Seq: 2}))
	viewer.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 1).Agent.Done() })

	result(t, viewer.c.Request(domain.ShowWindow{Session: 1, Window: 1}))
	snap := viewer.layoutUntil(func(s domain.Snapshot) bool { return s.Focused == 1 })
	if view(t, snap, 1).Agent.Done() {
		t.Fatal("showing the window should clear done")
	}
}

func TestPromptAgentPastesAndPressesEnterUnlessBlocked(t *testing.T) {
	h := start(t, newFakeHost())
	twoWindows(h)
	script := h.connect()
	if r := result(t, script.c.Request(domain.PromptAgent{Pane: 1, Text: "fix the tests"})); r.Err != nil {
		t.Fatal(r.Err)
	}
	h.host.mu.Lock()
	pastes, keys := h.host.pastes[1], h.host.keys[1]
	h.host.mu.Unlock()
	if len(pastes) != 1 || pastes[0] != "fix the tests" || len(keys) != 1 || keys[0].Code != domain.KeyEnter {
		t.Fatalf("pastes %q, keys %+v", pastes, keys)
	}

	result(t, script.c.Request(domain.ReportAgent{Pane: 1, State: domain.AgentBlocked, Seq: 1}))
	if r := result(t, script.c.Request(domain.PromptAgent{Pane: 1, Text: "y"})); !errors.Is(r.Err, domain.ErrAgentBlocked) {
		t.Fatalf("got %v", r.Err)
	}
}

func TestStartAgentOpensAWindowRunningTheProgram(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()
	prog := domain.Program{Args: []string{"/usr/bin/claude", "--resume"}, Env: []string{"PATH=/x"}}
	r := result(t, script.c.Request(domain.StartAgent{From: 1, Dir: "/src", Program: prog, Name: "reviewer"}))
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if len(r.Windows) != 1 || r.Windows[0].Target() != "1:3" || r.Windows[0].Label != "reviewer" {
		t.Fatalf("result = %+v", r.Windows)
	}
	viewer.layoutUntil(windows(3))
	h.host.mu.Lock()
	got, dir := h.host.programs[3], h.host.spawnDirs[3]
	h.host.mu.Unlock()
	if got.Args[0] != "/usr/bin/claude" || got.Env[0] != "PATH=/x" || dir != "/src" {
		t.Fatalf("spawned %+v in %q", got, dir)
	}

	r = result(t, script.c.Request(domain.StartAgent{Program: domain.Program{Args: []string{"claude"}}}))
	if !errors.Is(r.Err, errNoProgram) {
		t.Fatalf("a relative program should be refused, got %v", r.Err)
	}
	r = result(t, script.c.Request(domain.StartAgent{Session: "nope", Program: prog}))
	if !errors.Is(r.Err, domain.ErrUnknownSession) {
		t.Fatalf("got %v", r.Err)
	}
}

func TestListWindowsDescribesEveryWindow(t *testing.T) {
	h := start(t, newFakeHost())
	twoWindows(h)
	script := h.connect()
	r := result(t, script.c.Request(domain.ListWindows{}))
	if r.Err != nil || len(r.Windows) != 2 || r.Windows[1].Pane != 2 || r.Windows[1].SessionName != "1" {
		t.Fatalf("got %+v, %v", r.Windows, r.Err)
	}
}

func TestListWindowsNamesTheMostRecentlyUsedSession(t *testing.T) {
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.CreateSession{Name: "work"})
	c.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) > 0 && s.Session != 1 })
	script := h.connect()
	r := result(t, script.c.Request(domain.ListWindows{}))
	if r.Err != nil || r.Session != 2 {
		t.Fatalf("most recent session = %d, %v; want 2, the one just made", r.Session, r.Err)
	}

	c.apply(domain.AttachSession{Name: "1"})
	c.layoutUntil(func(s domain.Snapshot) bool { return s.Session == 1 })
	if r := result(t, script.c.Request(domain.ListWindows{})); r.Session != 1 {
		t.Fatalf("most recent session = %d; want 1, the one switched to", r.Session)
	}
}

func TestScriptsCannotMoveSomeonesScreenToAnAgent(t *testing.T) {
	for _, cmd := range []domain.Command{domain.FocusAgent{}, domain.ShowWindow{Session: 1, Window: 1}} {
		if _, err := aim(cmd, 1); err == nil {
			t.Errorf("%T should be refused from a script", cmd)
		}
	}
}

// eventsUntil waits for an event matching ok and returns every event up to
// and including it.
func (c *testClient) eventsUntil(ok func(domain.Event) bool) []domain.Event {
	c.t.Helper()
	var out []domain.Event
	for {
		ev := c.next()
		out = append(out, ev)
		if ok(ev) {
			return out
		}
	}
}

// needsYou matches the request to notify the desktop that pane's agent is
// in state st.
func needsYou(pane domain.PaneID, st domain.AgentState) func(domain.Event) bool {
	return func(ev domain.Event) bool {
		n, ok := ev.(domain.AgentNeedsYou)
		return ok && n.Agent.Pane == pane && n.Agent.Agent.State == st
	}
}

// listed matches a list of agents with pane's in state st.
func listed(pane domain.PaneID, st domain.AgentState) func(domain.Event) bool {
	return func(ev domain.Event) bool {
		l, ok := ev.(domain.AgentsChanged)
		return ok && slices.ContainsFunc(l.Agents, func(w domain.WindowInfo) bool {
			return w.Pane == pane && w.Agent.State == st
		})
	}
}

func countNeedsYou(evs []domain.Event) int {
	n := 0
	for _, ev := range evs {
		if _, ok := ev.(domain.AgentNeedsYou); ok {
			n++
		}
	}
	return n
}

func TestOnlyTheMostRecentlyActiveClientIsAskedToNotify(t *testing.T) {
	h := start(t, newFakeHost())
	a := twoWindows(h) // window 2 focused
	b := h.open()      // the same session, and active last
	script := h.connect()

	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentBlocked, Seq: 1}))
	b.eventsUntil(needsYou(1, domain.AgentBlocked))

	// Now a is used, and is the one told when the agent is done.
	result(t, a.c.Request(domain.SetArea{Size: domain.Size{W: 80, H: 24}}))
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentWorking, Seq: 2}))
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentIdle, Seq: 3}))
	if n := countNeedsYou(a.eventsUntil(needsYou(1, domain.AgentIdle))); n != 1 {
		t.Fatalf("a should be asked once, about done, but was asked %d times", n)
	}

	// Anything b was asked would come before this list.
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentWorking, Seq: 4}))
	if n := countNeedsYou(b.eventsUntil(listed(1, domain.AgentWorking))); n != 0 {
		t.Fatalf("b was no longer the active client, yet was asked %d more times", n)
	}
}

func TestNoNotificationForTheWindowOnScreen(t *testing.T) {
	h := start(t, newFakeHost())
	v := twoWindows(h) // window 2 focused
	script := h.connect()

	result(t, script.c.Request(domain.ReportAgent{Pane: 2, Kind: "claude", State: domain.AgentBlocked, Seq: 1}))
	result(t, script.c.Request(domain.ReportAgent{Pane: 2, Kind: "claude", State: domain.AgentWorking, Seq: 2}))
	if n := countNeedsYou(v.eventsUntil(listed(2, domain.AgentWorking))); n != 0 {
		t.Fatalf("the agent is on screen, yet the client was asked %d times", n)
	}

	// With the terminal in the background, no one sees the screen.
	result(t, v.c.Request(domain.TerminalFocus{Focused: false}))
	result(t, script.c.Request(domain.ReportAgent{Pane: 2, Kind: "claude", State: domain.AgentBlocked, Seq: 3}))
	v.eventsUntil(needsYou(2, domain.AgentBlocked))
}

func TestAnAgentFinishingOnTheScreenOfABackgroundTerminalIsDone(t *testing.T) {
	h := start(t, newFakeHost())
	v := h.open()
	script := h.connect()

	result(t, v.c.Request(domain.TerminalFocus{Focused: false}))
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentWorking, Seq: 1}))
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentIdle, Seq: 2}))
	v.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 1).Agent.Done() })
	v.eventsUntil(needsYou(1, domain.AgentIdle))

	// Back in the terminal, the window on screen is seen.
	result(t, v.c.Request(domain.TerminalFocus{Focused: true}))
	v.layoutUntil(func(s domain.Snapshot) bool { return !view(t, s, 1).Agent.Done() })

	// And with it in front, finishing on screen is not done.
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentWorking, Seq: 3}))
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentIdle, Seq: 4}))
	snap := v.layoutUntil(agentState(1, domain.AgentIdle))
	if view(t, snap, 1).Agent.Done() {
		t.Fatal("an agent that finishes on screen in front of the user is seen")
	}
}

func TestATerminalGoingToTheBackgroundIsNotAskedToNotify(t *testing.T) {
	h := start(t, newFakeHost())
	a := twoWindows(h) // window 2 focused
	b := h.open()
	script := h.connect()

	// a is used last; b going to the background must not take that over.
	result(t, a.c.Request(domain.SetArea{Size: domain.Size{W: 80, H: 24}}))
	result(t, b.c.Request(domain.TerminalFocus{Focused: false}))
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentBlocked, Seq: 1}))
	a.eventsUntil(needsYou(1, domain.AgentBlocked))
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentWorking, Seq: 2}))
	if n := countNeedsYou(b.eventsUntil(listed(1, domain.AgentWorking))); n != 0 {
		t.Fatalf("b went to the background, yet was asked %d times", n)
	}
}
