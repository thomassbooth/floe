package domain

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// twoAgents returns a session with windows 1 and 2 showing panes 1 and 2,
// window 2 focused.
func twoAgents(t *testing.T, s *Server, name string) *Session {
	t.Helper()
	sess := mustCreate(t, s, name)
	sess.SetArea(Rect{W: 80, H: 24})
	for range 2 {
		if _, err := sess.OpenWindow("sh", 0, Right, s.NewPaneID()); err != nil {
			t.Fatal(err)
		}
	}
	return sess
}

func TestAnAgentThatFinishesUnwatchedIsDoneUntilFocused(t *testing.T) {
	s := NewServer()
	sess := twoAgents(t, s, "work")
	pane := PaneID(1)

	if !sess.SetAgent(pane, Agent{Kind: "claude", State: AgentWorking}, t0, false) {
		t.Fatal("starting work should change the window")
	}
	sess.SetAgent(pane, Agent{Kind: "claude", State: AgentIdle}, t0.Add(time.Minute), false)
	w, _ := sess.WindowForPane(pane)
	if !w.Agent.Done() || w.Agent.Status() != "done" || !w.Agent.Since.Equal(t0.Add(time.Minute)) {
		t.Fatalf("agent should be done since it went idle: %+v", w.Agent)
	}

	if !sess.Focus(w.ID) {
		t.Fatal("focusing should change the window")
	}
	w, _ = sess.WindowForPane(pane)
	if w.Agent.Done() || w.Agent.Status() != "idle" {
		t.Fatalf("focusing should clear done: %+v", w.Agent)
	}
}

func TestAnAgentThatFinishesWatchedIsJustIdle(t *testing.T) {
	s := NewServer()
	sess := twoAgents(t, s, "work")
	sess.SetAgent(2, Agent{Kind: "claude", State: AgentWorking}, t0, true)
	sess.SetAgent(2, Agent{Kind: "claude", State: AgentIdle}, t0, true)
	if w, _ := sess.WindowForPane(2); w.Agent.Done() {
		t.Fatalf("a watched agent should not be done: %+v", w.Agent)
	}
}

func TestAgentMessagesAreKeptOnlyWhileBlockedAndCleaned(t *testing.T) {
	s := NewServer()
	sess := twoAgents(t, s, "work")
	sess.SetAgent(1, Agent{Kind: "claude", State: AgentBlocked, Message: heard.Outside("  Allow\n rm -rf build?  ")}, t0, false)
	w, _ := sess.WindowForPane(1)
	if w.Agent.Message.ForUser() != "Allow rm -rf build?" {
		t.Fatalf("message = %q", w.Agent.Message)
	}
	sess.SetAgent(1, Agent{Kind: "claude", State: AgentWorking, Message: heard.Outside("ignored")}, t0, false)
	if w, _ = sess.WindowForPane(1); w.Agent.Message.ForUser() != "" {
		t.Fatalf("a working agent keeps no message: %q", w.Agent.Message)
	}
	sess.SetAgent(1, Agent{Kind: "claude", State: AgentWorking, Checked: true, Message: heard.Outside("ignored")}, t0, false)
	if w, _ = sess.WindowForPane(1); w.Agent.Message.ForUser() != "checking" {
		t.Fatalf("one whose task is checked says %q", w.Agent.Message)
	}
	sess.SetAgent(1, Agent{Kind: "claude", State: AgentIdle, Checked: true}, t0, false)
	if w, _ = sess.WindowForPane(1); w.Agent.Checked || w.Agent.Message.ForUser() != "" {
		t.Fatalf("only one that shows as at work is checked: %+v", w.Agent)
	}
	sess.SetAgent(1, Agent{}, t0, false)
	if w, _ = sess.WindowForPane(1); !w.Agent.Equal(Agent{}) {
		t.Fatalf("an agent that exited should be forgotten: %+v", w.Agent)
	}
}

func TestNextAgentPrefersBlockedThenDoneLongestWaitingFirst(t *testing.T) {
	s := NewServer()
	work := twoAgents(t, s, "work")
	play := twoAgents(t, s, "play")
	// Panes 1 and 2 are in work, 3 and 4 in play.
	work.SetAgent(1, Agent{Kind: "claude", State: AgentWorking}, t0, false)
	work.SetAgent(1, Agent{Kind: "claude", State: AgentIdle}, t0.Add(1*time.Second), false) // done
	work.SetAgent(2, Agent{Kind: "codex", State: AgentBlocked}, t0.Add(3*time.Second), false)
	play.SetAgent(3, Agent{Kind: "claude", State: AgentBlocked}, t0.Add(2*time.Second), false)
	play.SetAgent(4, Agent{Kind: "claude", State: AgentWorking}, t0, false)

	var order []PaneID
	cur := PaneID(0)
	for range 4 {
		next, ok := s.NextAgent(cur)
		if !ok {
			t.Fatal("agents are waiting")
		}
		order = append(order, next.Pane)
		cur = next.Pane
	}
	want := []PaneID{3, 2, 1, 3}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}
	if got := len(s.Agents()); got != 4 {
		t.Fatalf("Agents() lists %d, want 4", got)
	}
	if w := s.Agents()[2]; w.Target() != "play:1" || w.Label.ForUser() != "sh" {
		t.Fatalf("third agent = %+v", w)
	}
}

func TestAFailureIsUnseenUntilFocusedAndLastsUntilTheNextTurn(t *testing.T) {
	s := NewServer()
	sess := twoAgents(t, s, "work")
	agent := func() Agent { w, _ := sess.WindowForPane(1); return w.Agent }
	failed := Agent{Kind: "claude", State: AgentIdle, Failed: true, Message: heard.Outside(" API\n overloaded ")}

	sess.SetAgent(1, Agent{Kind: "claude", State: AgentWorking}, t0, false)
	sess.SetAgent(1, failed, t0.Add(time.Second), false)
	if a := agent(); a.Status() != "failed" || a.Done() || !a.Attention() || a.Message.ForUser() != "API overloaded" {
		t.Fatalf("want it failed and wanting someone: %+v", a)
	}
	w, _ := sess.WindowForPane(1)
	sess.Focus(w.ID)
	if a := agent(); a.Status() != "failed" || a.Attention() || a.Message.ForUser() == "" {
		t.Fatalf("seen, it has still failed but wants no one: %+v", a)
	}

	// Without a word of the turn in between, a failure is news all the same.
	sess.SetAgent(1, Agent{Kind: "claude", State: AgentIdle}, t0.Add(2*time.Second), false)
	if a := agent(); a.Status() != "idle" || a.Message.ForUser() != "" {
		t.Fatalf("want it over: %+v", a)
	}
	sess.SetAgent(1, failed, t0.Add(3*time.Second), false)
	if a := agent(); !a.Attention() || !a.Since.Equal(t0.Add(3*time.Second)) {
		t.Fatalf("want it to have failed since then: %+v", a)
	}
	sess.SetAgent(1, Agent{Kind: "claude", State: AgentIdle}, t0.Add(4*time.Second), false)
	if a := agent(); a.Status() != "idle" {
		t.Fatalf("a failure that is over is not work that is done: %+v", a)
	}

	for _, st := range []AgentState{AgentWorking, AgentBlocked} {
		sess.SetAgent(1, Agent{Kind: "claude", State: st, Failed: true}, t0, false)
		if a := agent(); a.Failed || a.Status() != st.String() {
			t.Fatalf("only an agent at rest has failed: %+v", a)
		}
	}
	if (Agent{State: AgentIdle}).Equal(Agent{State: AgentIdle, Failed: true}) {
		t.Fatal("a failure makes a difference")
	}
}

func TestOnlyAFailureHasAKindAndOnlyALimitATimeToReset(t *testing.T) {
	s := NewServer()
	sess := twoAgents(t, s, "work")
	resets := t0.Add(time.Hour)
	set := func(state AgentState, failed bool, kind FailureKind) (Agent, bool) {
		changed := sess.SetAgent(1, Agent{Kind: "claude", State: state, Failed: failed, Failure: kind, Resets: resets}, t0, true)
		w, _ := sess.WindowForPane(1)
		return w.Agent, changed
	}
	if a, _ := set(AgentIdle, true, FailureLimited); a.Failure != FailureLimited || !a.Resets.Equal(resets) {
		t.Errorf("a limit: %+v", a)
	}
	if a, changed := set(AgentIdle, true, FailurePassing); !changed || a.Failure != FailurePassing || !a.Resets.IsZero() {
		t.Errorf("one that passes: %+v, changed %v", a, changed)
	}
	if a, _ := set(AgentIdle, false, FailureLimited); a.Failure != FailureUnknown || !a.Resets.IsZero() {
		t.Errorf("none: %+v", a)
	}
}

func TestAFailedAgentComesAfterBlockedAndBeforeDone(t *testing.T) {
	s := NewServer()
	work := twoAgents(t, s, "work")
	play := twoAgents(t, s, "play")
	work.SetAgent(1, Agent{Kind: "claude", State: AgentWorking}, t0, false)
	work.SetAgent(1, Agent{Kind: "claude", State: AgentIdle}, t0.Add(time.Second), false)
	work.SetAgent(2, Agent{Kind: "claude", State: AgentIdle, Failed: true}, t0.Add(2*time.Second), false)
	play.SetAgent(3, Agent{Kind: "claude", State: AgentBlocked}, t0.Add(3*time.Second), false)
	play.SetAgent(4, Agent{Kind: "claude", State: AgentIdle, Failed: true}, t0, true) // seen
	cur := PaneID(0)
	for _, want := range []PaneID{3, 2, 1, 3} {
		next, ok := s.NextAgent(cur)
		if !ok || next.Pane != want {
			t.Fatalf("after %d comes %d, want %d", cur, next.Pane, want)
		}
		cur = next.Pane
	}
}

func TestNoAgentWaitingMeansNoNextAgent(t *testing.T) {
	s := NewServer()
	sess := twoAgents(t, s, "work")
	sess.SetAgent(1, Agent{Kind: "claude", State: AgentWorking}, t0, false)
	if _, ok := s.NextAgent(0); ok {
		t.Fatal("a working agent does not need anyone")
	}
}

func TestAgentStatesParseByName(t *testing.T) {
	for _, st := range []AgentState{AgentIdle, AgentWorking, AgentBlocked} {
		got, err := ParseAgentState(st.String())
		if err != nil || got != st {
			t.Fatalf("%v: got %v, %v", st, got, err)
		}
	}
	if _, err := ParseAgentState("asleep"); err == nil {
		t.Fatal("unknown states should be refused")
	}
}

func TestAnAgentThatGoesQuietIsNeverDone(t *testing.T) {
	for _, c := range []struct {
		name      string
		worked    time.Duration
		watched   bool
		attention bool
	}{
		{"after real work", time.Minute, false, true},
		{"after a moment, as when it starts", 2 * time.Second, false, false},
		{"in front of someone", time.Minute, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			sess := twoAgents(t, NewServer(), "work")
			sess.SetAgent(1, Agent{Kind: "mystery", State: AgentWorking}, t0, c.watched)
			sess.SetAgent(1, Agent{Kind: "mystery", State: AgentQuiet}, t0.Add(c.worked), c.watched)
			w, _ := sess.WindowForPane(1)
			if w.Agent.Status() != "quiet" || w.Agent.Done() || w.Agent.Attention() != c.attention {
				t.Fatalf("status %q, done %v, attention %v", w.Agent.Status(), w.Agent.Done(), w.Agent.Attention())
			}
			sess.MarkSeen(w.ID)
			if w, _ = sess.WindowForPane(1); w.Agent.Attention() {
				t.Fatal("looking at it should end the call for attention")
			}
		})
	}
}

func TestNoAgentReportsThatItIsQuiet(t *testing.T) {
	if _, err := ParseAgentState("quiet"); err == nil {
		t.Fatal("quiet is what floe makes of silence")
	}
}
