package service

import (
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// caller counts how often the user, who looks at another session, is called for an agent.
type caller struct {
	*testClient
	pane domain.PaneID
}

func (h *harness) callsFor(pane domain.PaneID) caller {
	v := h.open()
	v.apply(domain.CreateSession{Name: "elsewhere"})
	v.apply(domain.TerminalFocus{Focused: true})
	c := caller{v, pane}
	c.n()
	return c
}

// n is the number of calls since it was last asked for.
func (c caller) n() int {
	n := 0
	for quiet := time.After(200 * time.Millisecond); ; {
		select {
		case ev := <-c.c.Events():
			if e, ok := ev.(domain.AgentNeedsYou); ok && e.Agent.Pane == c.pane {
				n++
			}
		case <-quiet:
			return n
		}
	}
}

func (h *harness) told(pane domain.PaneID, want int) {
	h.t.Helper()
	if p, _ := h.pasted(pane); len(p) != want {
		h.t.Fatalf("%d was typed into %d times, want %d: %q", pane, len(p), want, p)
	}
}

// toldLeader is atWork with a question that the leader has just been told of.
func toldLeader(t *testing.T) (*harness, *testClient, caller) {
	t.Helper()
	h, c := atWork(t)
	calls := h.callsFor(2)
	h.asks(2, "r1", agent.Input, pickOne("Which format?"))
	h.types(1, 1, "Which format?")
	c.agentUntil(2, asksLeader)
	return h, c, calls
}

func TestAQuestionLeftUnansweredShowsAsAsking(t *testing.T) {
	for name, how := range map[string]agent.TurnState{"its turn over": agent.Completed, "interrupted": agent.Interrupted} {
		t.Run(name, func(t *testing.T) {
			h, c, calls := toldLeader(t)
			for range 2 {
				h.works(1)
				h.pass(c, time.Minute)
				c.agentUntil(2, asksLeader)
				h.agents[1].says(observed.TurnEnded{How: how})
				c.agentUntil(2, asksUser)
				c.statusIs("needs you")
				h.pass(c, time.Minute)
			}
			h.pass(c, time.Hour)
			h.told(1, 1)
			if n := calls.n(); n != 0 {
				t.Errorf("the user was called %d times", n)
			}
		})
	}
}

func TestALeaderThatNeverBeginsIsToldOnceMore(t *testing.T) {
	h, c, calls := toldLeader(t)
	h.pass(c, taskGrace+time.Second)
	h.types(1, 2, "Which format?")
	c.agentUntil(2, asksLeader)
	h.pass(c, taskGrace+time.Second)
	c.agentUntil(2, asksUser)
	h.works(1)
	c.agentUntil(2, asksLeader)
	h.rests(1)
	c.agentUntil(2, asksUser)
	h.pass(c, time.Hour)
	h.told(1, 2)
	// Once, when it had not begun after the second time.
	if n := calls.n(); n != 1 {
		t.Errorf("the user was called %d times", n)
	}
}

func TestWhatIsAskedInTheTurnThatEndedATaskIsTheLeaders(t *testing.T) {
	for _, state := range []domain.TaskState{domain.TaskDone, domain.TaskStuck} {
		t.Run(state.String(), func(t *testing.T) {
			h, c := atWork(t)
			calls := h.callsFor(2)
			h.works(1)
			c.must(domain.EndTask{From: 2, State: state, Report: "but which format?"})
			h.asks(2, "r1", agent.Input, pickOne("Which format?"))
			c.agentUntil(2, asksLeader)
			h.rests(1)
			h.types(1, 1, "Which format?")
			if p, _ := h.pasted(1); !strings.Contains(p[0], "> but which format?") {
				t.Errorf("the report is not in %q", p[0])
			}
			if n := calls.n(); n != 0 {
				t.Errorf("the user was called %d times", n)
			}
			h.agents[2].says(observed.Settled{Request: "r1"})
			h.rests(2)
			if state == domain.TaskDone {
				h.works(2)
				h.asks(2, "r2", agent.Input, pickOne("Which next?"))
				c.agentUntil(2, asksUser)
			}
		})
	}
}

func TestAQuestionWaitsTenMinutesForABusyLeader(t *testing.T) {
	h, c := atWork(t)
	calls := h.callsFor(2)
	h.works(1)
	h.asks(2, "r1", agent.Input, pickOne("Which format?"))
	h.pass(c, 9*time.Minute)
	c.agentUntil(2, asksLeader)
	h.pass(c, 2*time.Minute)
	c.agentUntil(2, asksUser)
	c.statusIs("needs you")
	h.told(1, 0)
	h.rests(1)
	h.types(1, 1, "Which format?")
	if n := calls.n(); n != 1 {
		t.Errorf("the user was called %d times", n)
	}
}

func TestAQuestionWaitsTenMinutesForALeaderThatKnowsOfIt(t *testing.T) {
	h, c, calls := toldLeader(t)
	h.works(1)
	h.pass(c, 9*time.Minute)
	c.agentUntil(2, asksLeader)
	h.pass(c, 2*time.Minute)
	c.agentUntil(2, asksUser)
	c.statusIs("needs you")
	h.told(1, 1)
	if n := calls.n(); n != 1 {
		t.Errorf("the user was called %d times", n)
	}
}

func TestAnOldAbsenceOfALeaderDoesNotCount(t *testing.T) {
	h, c, calls := toldLeader(t)
	leaves := func() {
		h.agentIs(1, domain.AgentNone, "")
		h.host.setBusy(1, false)
		h.pass(c, time.Second)
	}
	leaves()
	h.agents[2].says(observed.Settled{Request: "r1"})
	h.host.setBusy(1, true)
	h.agentIs(1, domain.AgentIdle, "")
	h.pass(c, time.Hour)
	leaves()
	h.asks(2, "r2", agent.Input, pickOne("Which header?"))
	h.pass(c, time.Second)
	c.agentUntil(2, asksLeader)
	if n := calls.n(); n != 0 {
		t.Errorf("the user was called %d times", n)
	}
}

func TestALeaderWhoseFailureIsHiddenCountsAsFailed(t *testing.T) {
	h, c, checks, pane := checkedJob(t, nil)
	calls := h.callsFor(pane)
	h.host.setBusy(2, true)
	h.agentIs(2, domain.AgentIdle, "")
	c.must(domain.GiveTask{Pane: pane, Name: "css", Prompt: "style it", From: 2})
	c.must(domain.GiveTask{Pane: 2, Name: "extra", Prompt: "this too", From: 1})
	h.types(2, 1, "this too")
	c.done(pane, "x")
	h.rests(pane)
	check, _ := checks.nth(t, 1)
	checks.end(check.ID, domain.CheckFailure{})
	eventually(t, func() bool { return c.task("css").State == domain.TaskWorking })
	h.works(pane)
	calls.n()

	h.fails(2, observed.TurnEnded{How: agent.Failed, Why: "limit", Kind: agent.Limited, Resets: h.clock.Now().Add(5 * time.Hour)})
	eventually(t, func() bool { return c.task("extra").Status() == "retrying" })
	h.asks(pane, "r1", agent.Input, pickOne("Which color?"))
	c.agentUntil(pane, asksUser)
	if n := calls.n(); n != 1 {
		t.Errorf("the user was called %d times", n)
	}
}

func TestATaskDroppedWhileItIsHandedOverIsNotTyped(t *testing.T) {
	h, c := crew(t)
	h.host.setDeaf(2, true)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	c.must(domain.GiveTask{Pane: 2, Name: "css", Prompt: "style it", From: 1})
	h.pass(c, time.Second)
	c.must(domain.DropTask{Name: "api", From: 1})
	h.host.setDeaf(2, false)
	h.pass(c, time.Second)
	h.types(2, 1, "style it")
	if p, _ := h.pasted(2); strings.Contains(p[0], "build it") {
		t.Errorf("typed %q", p[0])
	}
}

func TestOnlyWhatIsStillAskedIsTyped(t *testing.T) {
	setup := func(t *testing.T) (*harness, *testClient) {
		h, c := atWork(t)
		h.works(1)
		c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "GET /x"})
		h.asks(2, "r1", agent.Input, pickOne("Which format?"))
		c.agentUntil(2, asksLeader)
		h.host.setDeaf(1, true)
		h.rests(1)
		h.pass(c, time.Second)
		h.agents[2].says(observed.Settled{Request: "r1"})
		return h, c
	}
	t.Run("answered", func(t *testing.T) {
		h, c := setup(t)
		h.pass(c, time.Second)
		h.host.setDeaf(1, false)
		h.pass(c, time.Second)
		h.types(1, 1, "> GET /x")
		if p, _ := h.pasted(1); strings.Contains(p[0], "Which format?") {
			t.Errorf("typed %q", p[0])
		}
	})
	t.Run("changed", func(t *testing.T) {
		h, c := setup(t)
		h.asks(2, "r2", agent.Input, pickOne("Which header?"))
		h.pass(c, time.Second)
		h.host.setDeaf(1, false)
		h.pass(c, time.Second)
		h.types(1, 1, "Which header?")
		if p, _ := h.pasted(1); strings.Contains(p[0], "Which format?") || !strings.Contains(p[0], "> GET /x") {
			t.Errorf("typed %q", p[0])
		}
	})
}

func TestTheUserIsCalledOnceForAQuestion(t *testing.T) {
	h, c, calls := toldLeader(t)
	for range 4 {
		h.fails(1, overloads)
		c.agentUntil(2, asksUser)
		h.works(1)
		c.agentUntil(2, asksLeader)
	}
	h.agentIs(1, domain.AgentNone, "")
	h.host.setBusy(1, false)
	h.pass(c, taskGrace+time.Second)
	c.agentUntil(2, asksUser)
	if n := calls.n(); n != 1 {
		t.Errorf("the user was called %d times", n)
	}
}

func TestTheUserIsCalledOnceForAQuestionThatItsLeaderLeaves(t *testing.T) {
	h, c, calls := toldLeader(t)
	h.works(1)
	h.saysAndRests(1, "I pass it on.")
	c.agentUntil(2, asksUser)
	if n := calls.n(); n != 1 {
		t.Fatalf("the user was called %d times", n)
	}
	h.works(1)
	h.saysAndRests(1, "I have yet to look.")
	c.agentUntil(2, asksUser)
	c.must(domain.Scripted{Pane: 1, Command: domain.CloseWindow{}})
	if n := calls.n(); n != 0 {
		t.Errorf("the user was called %d times more", n)
	}
}

func TestALeadersOwnCallCountsForAQuestionItLeaves(t *testing.T) {
	h, c, calls := toldLeader(t)
	h.works(1)
	h.saysAndRests(1, "It wants to know the format. Which one?")
	c.agentUntil(2, asksUser)
	h.pass(c, time.Hour)
	if n := calls.n(); n != 0 {
		t.Errorf("the user was called %d times for the question too", n)
	}
}

func TestALeadersQuestionThatWasOnlySeenDoesNotCountForItsAgents(t *testing.T) {
	h, c, calls := toldLeader(t)
	c.must(domain.Scripted{Pane: 1, Command: domain.FocusWindow{}})
	h.works(1)
	h.saysAndRests(1, "Shall I tidy up as well?")
	c.agentUntil(2, asksUser)
	h.pass(c, time.Hour)
	if n := calls.n(); n != 1 {
		t.Errorf("the user was called %d times", n)
	}
}

func TestAQuestionReadTooLateStaysWithTheUser(t *testing.T) {
	h, c := atWork(t)
	calls := h.callsFor(2)
	h.agents[2].says(observed.Asked{Request: "r1", Kind: agent.Input, Text: "Which format?"})
	c.agentUntil(2, func(a domain.Agent) bool { return a.State == domain.AgentBlocked })
	h.pass(c, questionGrace+time.Second)
	c.agentUntil(2, asksUser)
	h.asks(2, "r1", agent.Input, pickOne("Which format?"))
	h.pass(c, time.Minute)
	c.agentUntil(2, func(a domain.Agent) bool { return a.Question != nil && a.AsksUser() })
	h.told(1, 0)
	if n := calls.n(); n != 1 {
		t.Errorf("the user was called %d times", n)
	}
	// The next is nobody's fault.
	h.agents[2].says(observed.Settled{Request: "r1"})
	h.asks(2, "r2", agent.Input, pickOne("Which header?"))
	c.agentUntil(2, asksLeader)
}

func TestAPermissionTakesNoTimeFromTheNextQuestion(t *testing.T) {
	h, c := atWork(t)
	h.agents[2].says(observed.Asked{Request: "r0", Kind: agent.Input, Text: "One?"})
	c.agentUntil(2, func(a domain.Agent) bool { return a.AsksLeader })
	h.agents[2].says(observed.Asked{Request: "p", Kind: agent.Permission, Text: "rm?"})
	c.agentUntil(2, asksUser)
	h.pass(c, time.Minute)
	h.agents[2].says(observed.Settled{Request: "r0"}, observed.Settled{Request: "p"}, observed.Asked{Request: "r2", Kind: agent.Input, Text: "Two?"})
	c.agentUntil(2, func(a domain.Agent) bool { return a.AsksLeader })
	h.pass(c, questionGrace+time.Second)
	c.agentUntil(2, asksUser)
}
