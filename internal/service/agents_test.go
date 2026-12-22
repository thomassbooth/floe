package service

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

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

	// The screen takes it for blocked without a sure sign, so the agent's
	// own word stands.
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

func (h *harness) seeAgent(pane domain.PaneID, st domain.AgentState, sure bool) {
	h.host.notify(domain.PaneNotice{Pane: pane, Kind: domain.NoticeAgent, Text: "claude", Agent: st, Sure: sure})
}

// stateAfter waits for something after what came before, and returns the
// state pane's agent is in by then.
func (c *testClient) stateAfter(h *harness, pane domain.PaneID, marker string) domain.AgentState {
	c.t.Helper()
	h.host.retitle(pane, marker)
	snap := c.layoutUntil(func(s domain.Snapshot) bool { return view(c.t, s, domain.WindowID(pane)).Title == marker })
	return view(c.t, snap, domain.WindowID(pane)).Agent.State
}

// Claude Code runs no hook when escape cuts a turn short or declines a
// question.
func TestASureChangeOnTheScreenCorrectsTheLastReport(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()
	report := func(st domain.AgentState, msg string, seq int64) {
		t.Helper()
		if r := result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: st, Message: msg, Seq: seq})); r.Err != nil {
			t.Fatal(r.Err)
		}
	}

	// Escape during a turn.
	h.seeAgent(1, domain.AgentIdle, true)
	viewer.layoutUntil(agentState(1, domain.AgentIdle))
	report(domain.AgentWorking, "", 1)
	viewer.layoutUntil(agentState(1, domain.AgentWorking))
	h.seeAgent(1, domain.AgentWorking, true)
	h.seeAgent(1, domain.AgentIdle, true)
	viewer.layoutUntil(agentState(1, domain.AgentIdle))

	// Escape on a question: it no longer needs anyone, and what it asked
	// is gone.
	report(domain.AgentBlocked, "Allow rm?", 2)
	viewer.layoutUntil(agentState(1, domain.AgentBlocked))
	h.seeAgent(1, domain.AgentBlocked, true)
	h.seeAgent(1, domain.AgentIdle, true)
	snap := viewer.layoutUntil(agentState(1, domain.AgentIdle))
	if m := view(t, snap, 1).Agent.Message; m != "" {
		t.Fatalf("message = %q, want none", m)
	}

	// The agent's next report wins again.
	report(domain.AgentWorking, "", 3)
	viewer.layoutUntil(agentState(1, domain.AgentWorking))
}

// A hook says the agent took a prompt a moment before its screen shows
// it. The screen still at rest, sure or not, is no news then.
func TestTheScreenOnlyCorrectsAReportWhenItChanges(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()

	h.seeAgent(1, domain.AgentIdle, true)
	viewer.layoutUntil(agentState(1, domain.AgentIdle))
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, Kind: "claude", State: domain.AgentWorking, Seq: 1}))
	viewer.layoutUntil(agentState(1, domain.AgentWorking))
	h.seeAgent(1, domain.AgentIdle, false)
	if got := viewer.stateAfter(h, 1, "unsure"); got != domain.AgentWorking {
		t.Fatalf("state = %v, want working: the screen only guessed", got)
	}
	h.seeAgent(1, domain.AgentIdle, true)
	if got := viewer.stateAfter(h, 1, "same"); got != domain.AgentWorking {
		t.Fatalf("state = %v, want working: the screen did not change", got)
	}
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
	h.host.setBusy(1, true)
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

func TestPromptAgentRefusesOnlyAShellKnownToBeAtItsPrompt(t *testing.T) {
	h := start(t, newFakeHost())
	twoWindows(h)
	script := h.connect()
	prompt := func(pane domain.PaneID) error {
		t.Helper()
		return result(t, script.c.Request(domain.PromptAgent{Pane: pane, Text: "fix the tests"})).Err
	}
	typed := func(pane domain.PaneID) int {
		h.host.mu.Lock()
		defer h.host.mu.Unlock()
		return len(h.host.pastes[pane]) + len(h.host.keys[pane])
	}

	if err := prompt(1); !errors.Is(err, errNoAgentRunning) {
		t.Fatalf("a shell at its prompt should refuse, got %v", err)
	}
	// An agent can exit without a word, so what it last said does not count.
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, State: domain.AgentWorking, Seq: 1}))
	if err := prompt(1); !errors.Is(err, errNoAgentRunning) {
		t.Fatalf("an agent that has exited should refuse, got %v", err)
	}
	if n := typed(1); n != 0 {
		t.Fatalf("nothing should reach the shell, got %d pastes and keys", n)
	}

	// No agent is recognised in these, but one may be there.
	h.host.setBusy(1, true)
	if err := prompt(1); err != nil || typed(1) != 2 {
		t.Fatalf("a program in front of the shell should get the prompt: %v", err)
	}
	r := result(t, script.c.Request(domain.Scripted{Pane: 1, Command: domain.CreateWindow{Program: domain.Program{Args: []string{"/bin/agent"}}}}))
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	pane := r.Windows[0].Pane
	if err := prompt(pane); err != nil || typed(pane) != 2 {
		t.Fatalf("a window's own program should get the prompt: %v", err)
	}
	h.host.setUnknown(2)
	if err := prompt(2); err != nil || typed(2) != 2 {
		t.Fatalf("a pane the system says nothing about should get the prompt: %v", err)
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

// The screen's watcher finds the branch an agent works on; it stays on the
// window, even while hooks report the agent's state, until the agent goes.
func TestAnAgentsBranchShowsOnItsWindow(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentIdle, Branch: "fix-login"})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Branch == "fix-login" })

	script := h.connect()
	result(t, script.c.Request(domain.ReportAgent{Pane: 1, State: domain.AgentWorking, Seq: 1}))
	if a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State == domain.AgentWorking }); a.Branch != "fix-login" {
		t.Fatalf("a report should keep the branch: %+v", a)
	}

	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, AtPrompt: true})
	if a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return !a.Active() }); a.Branch != "" {
		t.Fatalf("an agent that left should take its branch: %+v", a)
	}
}

func TestAnAgentsDirectoryGivesWayToItsBranch(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	seen := domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentIdle, Dir: "notes", Path: "/me/notes"}
	h.host.notify(seen)
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Dir == "notes" && a.Branch == "" && a.Path == "/me/notes" })

	seen.Dir, seen.Branch = "", "main"
	h.host.notify(seen)
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Dir == "" && a.Branch == "main" && a.Path == "/me/notes" })

	// Moving within the repository changes the path alone. It is never
	// shortened or tidied, unlike a name.
	seen.Path = "/me/notes/two  spaces/" + strings.Repeat("deep/", 40) + "end"
	h.host.notify(seen)
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Path == seen.Path && a.Branch == "main" })

	seen.Dir, seen.Branch = "notes", ""
	h.host.notify(seen)
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Dir == "notes" && a.Branch == "" })
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, AtPrompt: true})
	if a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return !a.Active() }); a.Dir != "" || a.Path != "" {
		t.Fatalf("an agent that left should take its directory: %+v", a)
	}
}

func TestAnAgentsDescriptionLastsAsLongAsItsConversation(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	r := &reporter{t: t, c: h.connect(), pane: 1}
	describe := func(pane domain.PaneID, text string) error {
		return result(t, r.c.c.Request(domain.DescribeAgent{Pane: pane, Text: text})).Err
	}
	if err := describe(1, "Too early"); !errors.Is(err, errNoAgentHere) {
		t.Fatalf("with no agent: %v", err)
	}
	if err := describe(99, "Nowhere"); !errors.Is(err, errWindowGone) {
		t.Fatalf("with no window: %v", err)
	}

	r.send(main(domain.AgentWorking))
	if err := describe(1, "Fixing\nthe  login"); err != nil {
		t.Fatal(err)
	}
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.About == "Fixing the login" })
	r.send(main(domain.AgentIdle))
	agentOf(t, viewer, 1, func(a domain.Agent) bool {
		return a.State == domain.AgentIdle && a.About == "Fixing the login"
	})
	r.send(domain.ReportAgent{State: domain.AgentIdle, NewConversation: true})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Active() && a.About == "" })

	// Another agent can take the window before the watcher sees none there.
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentWorking})
	if err := describe(1, "Old work"); err != nil {
		t.Fatal(err)
	}
	r.send(main(domain.AgentNone))
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "codex", Agent: domain.AgentWorking})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Kind == "codex" && a.About == "" })
}

func TestTheHostHearsWhereAnAgentWorks(t *testing.T) {
	h := start(t, newFakeHost())
	twoWindows(h)
	r := &reporter{t: t, c: h.connect(), pane: 1}
	r.send(domain.ReportAgent{State: domain.AgentWorking, Dir: "/src/side"})
	r.send(main(domain.AgentIdle))
	h.host.mu.Lock()
	defer h.host.mu.Unlock()
	if got := h.host.agentDirs[1]; got != "/src/side" {
		t.Fatalf("the host was told %q", got)
	}
}
