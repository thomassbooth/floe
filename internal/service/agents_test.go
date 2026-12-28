package service

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
	"github.com/thomassbooth/floe/internal/queue"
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
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	other := h.connect() // not attached to anything

	h.agentIs(1, domain.AgentBlocked, "Allow?")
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

// A claim can be missing from what a client sends, or say nothing that can be.
// The server and every window's program outlive that, and the agent is as it was.
func TestAnObservationWithoutAValidClaimChangesNothing(t *testing.T) {
	t.Parallel()
	for name, what := range map[string]observed.Claim{"none": nil, "an end without a reason": observed.Ended{}} {
		t.Run(name, func(t *testing.T) {
			processes := &fakeProcesses{over: queue.New[observed.Process]()}
			h := startWatched(t, processes)
			viewer := twoWindows(h)
			a := h.agentIn(1, "c1")
			a.says(observed.PromptTaken{})
			stray := observed.Process{PID: 4242, Started: 1}
			for _, who := range []observed.Origin{
				a.who, a.child("s1").who, {Harness: "claude", Conversation: "c1"}, {Harness: "claude", Process: stray},
			} {
				o := observed.Observation{Who: who, At: h.clock.Now(), What: what}
				if r := a.send(domain.ObserveAgent{Observations: []observed.Observation{o}}); r.Err != nil {
					t.Fatal(r.Err)
				}
			}
			if got := viewer.stateAfter(h, 1, "marker"); got != domain.AgentWorking {
				t.Fatalf("state = %v, want working", got)
			}
			if slices.Contains(processes.watches(), stray) {
				t.Fatal("a process is watched that nothing valid was said of")
			}
			a.says(observed.Ended{Reason: agent.Finished})
			if got := viewer.stateAfter(h, 1, "over"); got != domain.AgentNone {
				t.Fatalf("state = %v, want none: the agent ended", got)
			}
		})
	}
}

// Hooks run side by side, so one can reach floe after one that began later.
func TestNewsThatComesLateChangesNothing(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	a := h.agentIn(1, "c1")
	a.says(observed.PromptTaken{}, observed.TurnEnded{How: agent.Completed}, observed.PromptTaken{})
	late := observed.Observation{Who: a.who, At: h.clock.Now().Add(-time.Millisecond), What: observed.TurnEnded{How: agent.Completed}}
	if r := a.send(domain.ObserveAgent{Observations: []observed.Observation{late}}); r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := viewer.stateAfter(h, 1, "marker"); got != domain.AgentWorking {
		t.Fatalf("state = %v, want working: the turn that ended was the one before", got)
	}
}

func TestReportsWinOverTheScreenUntilTheShellIsBack(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)

	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentIdle})
	viewer.layoutUntil(agentState(1, domain.AgentIdle))

	h.agentIs(1, domain.AgentWorking, "")
	viewer.layoutUntil(agentState(1, domain.AgentWorking))

	// The screen takes it for blocked without a sure sign, so the agent's
	// own word stands.
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentBlocked})
	h.host.retitle(1, "marker")
	snap := viewer.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 1).Title == "marker" })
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

// A harness may say nothing when escape cuts a turn short or declines a question.
func TestTheScreenPutsRightWhatNoOneReports(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	a := h.agentIn(1, "c1")
	a.says(observed.PromptTaken{})
	h.seeAgent(1, domain.AgentWorking, true)
	h.seeAgent(1, domain.AgentIdle, true)
	if got := viewer.stateAfter(h, 1, "a look"); got != domain.AgentWorking {
		t.Fatalf("state = %v, want working: a report may be on its way", got)
	}
	h.clock.advance(screenGrace)
	viewer.layoutUntil(agentState(1, domain.AgentIdle))

	a.says(observed.PromptTaken{}, observed.Asked{Kind: agent.Permission, Text: "Allow rm?"})
	viewer.layoutUntil(agentState(1, domain.AgentBlocked))
	h.seeAgent(1, domain.AgentBlocked, true)
	h.clock.advance(time.Millisecond)
	h.seeAgent(1, domain.AgentWorking, true)
	snap := viewer.layoutUntil(agentState(1, domain.AgentWorking)) // at once
	if m := view(t, snap, 1).Agent.Message; m != "" {
		t.Fatalf("message = %q, want none", m)
	}
}

func TestReportFromAClosedWindowIsRefused(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	twoWindows(h)
	r := h.agentIn(99, "c1").send(domain.ObserveAgent{}, observed.Began{})
	if !errors.Is(r.Err, errWindowGone) {
		t.Fatalf("got %v", r.Err)
	}
}

func TestFocusAgentGoesToTheBlockedAgentInAnotherSession(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := h.open() // session 1, pane 1
	viewer.apply(domain.CreateSession{Name: "other"})
	viewer.layoutUntil(named("other")) // pane 2
	viewer.apply(domain.SplitWindow{Dir: domain.Right})
	viewer.layoutUntil(windows(2)) // pane 3, focused

	h.agentIs(1, domain.AgentBlocked, "")
	r := result(t, viewer.c.Request(domain.FocusAgent{}))
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	snap := viewer.layoutUntil(named("1"))
	if w, _ := snap.FocusedWindow(); w.Pane != 1 {
		t.Fatalf("focused %+v", w)
	}

	h.agentIs(1, domain.AgentWorking, "")
	r = result(t, viewer.c.Request(domain.FocusAgent{}))
	if !errors.Is(r.Err, errNoAgentWaiting) {
		t.Fatalf("no agent waits now, got %v", r.Err)
	}
}

func TestAgentFinishingInAnUnfocusedWindowIsDoneUntilShown(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h) // window 2 focused
	h.agentIs(1, domain.AgentWorking, "")
	h.agentIs(1, domain.AgentIdle, "")
	viewer.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 1).Agent.Done() })

	result(t, viewer.c.Request(domain.ShowWindow{Session: 1, Window: 1}))
	snap := viewer.layoutUntil(func(s domain.Snapshot) bool { return s.Focused == 1 })
	if view(t, snap, 1).Agent.Done() {
		t.Fatal("showing the window should clear done")
	}
}

func TestPromptAgentPastesAndPressesEnterUnlessBlocked(t *testing.T) {
	t.Parallel()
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

	h.agentIs(1, domain.AgentBlocked, "")
	if r := result(t, script.c.Request(domain.PromptAgent{Pane: 1, Text: "y"})); !errors.Is(r.Err, domain.ErrAgentBlocked) {
		t.Fatalf("got %v", r.Err)
	}
}

func TestPromptAgentRefusesOnlyAShellKnownToBeAtItsPrompt(t *testing.T) {
	t.Parallel()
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
	h.agentIs(1, domain.AgentWorking, "")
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
	t.Parallel()
	h := start(t, newFakeHost())
	twoWindows(h)
	script := h.connect()
	r := result(t, script.c.Request(domain.ListWindows{}))
	if r.Err != nil || len(r.Windows) != 2 || r.Windows[1].Pane != 2 || r.Windows[1].SessionName != "1" {
		t.Fatalf("got %+v, %v", r.Windows, r.Err)
	}
}

func TestListWindowsNamesTheMostRecentlyUsedSession(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	h := start(t, newFakeHost())
	a := twoWindows(h) // window 2 focused
	b := h.open()      // the same session, and active last

	h.agentIs(1, domain.AgentBlocked, "")
	b.eventsUntil(needsYou(1, domain.AgentBlocked))

	// Now a is used, and is the one told when the agent is done.
	result(t, a.c.Request(domain.SetArea{Size: domain.Size{W: 80, H: 24}}))
	h.agentIs(1, domain.AgentWorking, "")
	h.agentIs(1, domain.AgentIdle, "")
	if n := countNeedsYou(a.eventsUntil(needsYou(1, domain.AgentIdle))); n != 1 {
		t.Fatalf("a should be asked once, about done, but was asked %d times", n)
	}

	// Anything b was asked would come before this list.
	h.agentIs(1, domain.AgentWorking, "")
	if n := countNeedsYou(b.eventsUntil(listed(1, domain.AgentWorking))); n != 0 {
		t.Fatalf("b was no longer the active client, yet was asked %d more times", n)
	}
}

func TestNoNotificationForTheWindowOnScreen(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	v := twoWindows(h) // window 2 focused

	h.agentIs(2, domain.AgentBlocked, "")
	h.agentIs(2, domain.AgentWorking, "")
	if n := countNeedsYou(v.eventsUntil(listed(2, domain.AgentWorking))); n != 0 {
		t.Fatalf("the agent is on screen, yet the client was asked %d times", n)
	}

	// With the terminal in the background, no one sees the screen.
	result(t, v.c.Request(domain.TerminalFocus{Focused: false}))
	h.agentIs(2, domain.AgentBlocked, "")
	v.eventsUntil(needsYou(2, domain.AgentBlocked))
}

func TestAnAgentFinishingOnTheScreenOfABackgroundTerminalIsDone(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	v := h.open()

	result(t, v.c.Request(domain.TerminalFocus{Focused: false}))
	h.agentIs(1, domain.AgentWorking, "")
	h.agentIs(1, domain.AgentIdle, "")
	v.layoutUntil(func(s domain.Snapshot) bool { return view(t, s, 1).Agent.Done() })
	v.eventsUntil(needsYou(1, domain.AgentIdle))

	// Back in the terminal, the window on screen is seen.
	result(t, v.c.Request(domain.TerminalFocus{Focused: true}))
	v.layoutUntil(func(s domain.Snapshot) bool { return !view(t, s, 1).Agent.Done() })

	// And with it in front, finishing on screen is not done.
	h.agentIs(1, domain.AgentWorking, "")
	h.agentIs(1, domain.AgentIdle, "")
	snap := v.layoutUntil(agentState(1, domain.AgentIdle))
	if view(t, snap, 1).Agent.Done() {
		t.Fatal("an agent that finishes on screen in front of the user is seen")
	}
}

func TestATerminalGoingToTheBackgroundIsNotAskedToNotify(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	a := twoWindows(h) // window 2 focused
	b := h.open()

	// a is used last; b going to the background must not take that over.
	result(t, a.c.Request(domain.SetArea{Size: domain.Size{W: 80, H: 24}}))
	result(t, b.c.Request(domain.TerminalFocus{Focused: false}))
	h.agentIs(1, domain.AgentBlocked, "")
	a.eventsUntil(needsYou(1, domain.AgentBlocked))
	h.agentIs(1, domain.AgentWorking, "")
	if n := countNeedsYou(b.eventsUntil(listed(1, domain.AgentWorking))); n != 0 {
		t.Fatalf("b went to the background, yet was asked %d times", n)
	}
}

// The screen's watcher finds the branch an agent works on; it stays on the
// window, even while hooks report the agent's state, until the agent goes.
func TestAnAgentsBranchShowsOnItsWindow(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentIdle, Branch: "fix-login"})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Branch == "fix-login" })

	h.agentIs(1, domain.AgentWorking, "")
	if a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State == domain.AgentWorking }); a.Branch != "fix-login" {
		t.Fatalf("a report should keep the branch: %+v", a)
	}

	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, AtPrompt: true})
	if a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return !a.Active() }); a.Branch != "" {
		t.Fatalf("an agent that left should take its branch: %+v", a)
	}
}

func TestAnAgentsDirectoryGivesWayToItsBranch(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	script := h.connect()
	describe := func(pane domain.PaneID, text string) error {
		return result(t, script.c.Request(domain.DescribeAgent{Pane: pane, Text: text})).Err
	}
	if err := describe(1, "Too early"); !errors.Is(err, errNoAgentHere) {
		t.Fatalf("with no agent: %v", err)
	}
	if err := describe(99, "Nowhere"); !errors.Is(err, errWindowGone) {
		t.Fatalf("with no window: %v", err)
	}

	a := h.agentIn(1, "c1")
	a.says(observed.PromptTaken{})
	if err := describe(1, "Fixing\nthe  login"); err != nil {
		t.Fatal(err)
	}
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.About == "Fixing the login" })
	a.says(observed.TurnEnded{How: agent.Completed})
	agentOf(t, viewer, 1, func(a domain.Agent) bool {
		return a.State == domain.AgentIdle && a.About == "Fixing the login"
	})
	a.who.Conversation = "c2"
	a.says(observed.Began{})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Active() && a.About == "" })

	// Another agent can take the window before the watcher sees none there.
	if err := describe(1, "Old work"); err != nil {
		t.Fatal(err)
	}
	a.says(observed.Ended{Reason: agent.Finished})
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "codex", Agent: domain.AgentWorking})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.Kind == "codex" && a.About == "" })
}

func TestTheHostHearsWhereAnAgentWorks(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	twoWindows(h)
	outer := h.agentIn(1, "c1")
	outer.send(domain.ObserveAgent{Dir: "/src/side"}, observed.PromptTaken{})
	outer.says(observed.ToolBegan{Call: "t"})
	// One it runs has no say in where the window's agent works.
	if r := outer.runs("c2").send(domain.ObserveAgent{Dir: "/tmp"}, observed.Began{}); !r.RunByAnother {
		t.Error("the inner agent should hear that the window is another's")
	}
	h.host.mu.Lock()
	defer h.host.mu.Unlock()
	if got := h.host.agentDirs[1]; got != "/src/side" {
		t.Fatalf("the host was told %q", got)
	}
}

// An agent put in the background is out of sight, but not gone.
func TestAnAgentPutInTheBackgroundShowsAgainOnceItIsBack(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	a := h.agentIn(1, "c1")
	a.says(observed.PromptTaken{})
	h.seeAgent(1, domain.AgentWorking, true)
	a.child("k").says(observed.Began{})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return len(a.Subagents) == 1 })
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, AtPrompt: true})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return !a.Active() })
	h.seeAgent(1, domain.AgentWorking, true)
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State == domain.AgentWorking && len(a.Subagents) == 1 })
}

func TestTheMostPressingOfTheAgentsInAWindowShows(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	first, second := h.agentIn(1, "c1"), h.agentIn(1, "c2")
	second.who.Harness = "codex"
	first.says(observed.PromptTaken{})
	second.says(observed.Began{})
	if got := viewer.stateAfter(h, 1, "one works"); got != domain.AgentWorking {
		t.Fatalf("state = %v, want working", got)
	}
	second.says(observed.PromptTaken{}, observed.Asked{Kind: agent.Permission, Text: "Allow?"})
	a := agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State == domain.AgentBlocked })
	if a.Kind != "codex" || a.Message != "Allow?" {
		t.Fatalf("agent = %+v", a)
	}
	second.says(observed.Ended{Reason: agent.Finished})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State == domain.AgentWorking && a.Kind == "claude" })
}

func TestAnAgentWhoseProcessEndsIsGone(t *testing.T) {
	t.Parallel()
	p := &fakeProcesses{over: queue.New[observed.Process]()}
	h := startWatched(t, p)
	viewer := h.open()
	a := h.agentIn(1, "c1")
	a.says(observed.PromptTaken{})
	a.says(observed.ToolBegan{Call: "t"})
	if got := p.watches(); len(got) != 1 || got[0] != a.who.Process {
		t.Fatalf("watches %v, want its process once", got)
	}
	viewer.layoutUntil(agentState(1, domain.AgentWorking))
	p.over.Push(a.who.Process)
	viewer.layoutUntil(agentState(1, domain.AgentNone))
}

func TestAnAgentThatReportsItsStateAloneShowsIt(t *testing.T) {
	t.Parallel()
	p := &fakeProcesses{over: queue.New[observed.Process]()}
	h := startWatched(t, p)
	viewer := h.open()
	a := h.agentIn(1, "")
	a.who = observed.Origin{Harness: "robot", Window: "1"}
	for _, says := range []struct {
		claim observed.Claim
		want  domain.AgentState
	}{
		{observed.NowIs{Status: agent.StatusWorking}, domain.AgentWorking},
		{observed.NowIs{Status: agent.StatusNeedsInput, Text: "Allow it?"}, domain.AgentBlocked},
		{observed.NowIs{Status: agent.StatusIdle}, domain.AgentIdle},
		{observed.Ended{Reason: agent.Finished}, domain.AgentNone},
		{observed.NowIs{Status: agent.StatusWorking}, domain.AgentWorking},
	} {
		a.says(says.claim)
		got := agentOf(t, viewer, 1, func(a domain.Agent) bool { return a.State == says.want })
		if got.Active() && got.Kind != "robot" || (got.Message == "Allow it?") != (says.want == domain.AgentBlocked) {
			t.Fatalf("after %+v: %+v", says.claim, got)
		}
		h.clock.advance(time.Minute)
	}
	if got := p.watches(); len(got) > 0 {
		t.Errorf("watches %v, which may not be the agent", got)
	}
	// It never says that it exits.
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, AtPrompt: true})
	agentOf(t, viewer, 1, func(a domain.Agent) bool { return !a.Active() })
}

func TestAnObservationCountsForTheWindowItWasSentFor(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	h.agentIs(1, domain.AgentIdle, "")
	viewer.layoutUntil(agentState(1, domain.AgentIdle))

	astray := h.agentIn(2, "")
	astray.who = observed.Origin{Harness: "claude", Window: paneWindow(1)}
	astray.says(observed.NowIs{Status: agent.StatusWorking})
	snap := viewer.layoutUntil(agentState(2, domain.AgentWorking))
	if got := view(t, snap, 1).Agent.State; got != domain.AgentIdle {
		t.Fatalf("the agent in the other window is %v", got)
	}
}
