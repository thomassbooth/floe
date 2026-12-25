package service

import (
	"fmt"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

var (
	completes = lifecycle.TurnEnded{How: agent.Completed}
	fails     = lifecycle.TurnEnded{How: agent.Failed, Why: "overloaded"}
)

// prompted is an agent in window 1 that reports its turns, and a script that
// prompts it.
type prompted struct {
	*paneAgent
	script *testClient
	// typed is when the prompt was typed.
	typed   time.Time
	told    domain.PromptFollowed
	markers int
}

func promptable(t *testing.T) *prompted {
	t.Helper()
	h := start(t, newFakeHost())
	twoWindows(h)
	h.host.setBusy(1, true)
	p := &prompted{paneAgent: h.agentIn(1, "c1"), script: h.connect()}
	p.says(lifecycle.Began{})
	h.clock.advance(time.Minute)
	return p
}

func (p *prompted) prompt() {
	p.h.t.Helper()
	p.typed = p.h.clock.Now()
	if r := result(p.h.t, p.script.c.Request(domain.PromptAgent{Pane: 1, Text: "fix it", Follow: true})); r.Err != nil || !r.PromptFollowed {
		p.h.t.Fatalf("prompt: %+v", r)
	}
}

// hears has what the agent said some time after the prompt, or before it, come
// in now.
func (p *prompted) hears(after time.Duration, what lifecycle.Claim) {
	p.h.t.Helper()
	o := lifecycle.Observation{Who: p.who, At: p.typed.Add(after), What: what}
	if r := result(p.h.t, p.c.c.Request(domain.ObserveAgent{Pane: p.pane, Observations: []lifecycle.Observation{o}})); r.Err != nil {
		p.h.t.Fatal(r.Err)
	}
}

// followed returns what the script was last told, by now.
func (p *prompted) followed() domain.PromptFollowed {
	p.h.t.Helper()
	p.markers++
	marker := fmt.Sprint("marker", p.markers)
	p.script.apply(domain.CreateSession{Name: marker, Detached: true})
	for {
		switch ev := p.script.next().(type) {
		case domain.PromptFollowed:
			p.told = ev
		case domain.SessionsChanged:
			if s := ev.Sessions; s[len(s)-1].Name == marker {
				return p.told
			}
		}
	}
}

// wantOver also waits for what time alone brings about.
func (p *prompted) wantOver(when string, failed bool) {
	p.h.t.Helper()
	for !p.told.Over {
		if ev, ok := p.script.next().(domain.PromptFollowed); ok {
			p.told = ev
		}
	}
	if a := p.told.Agent; a.State != domain.AgentIdle || a.Failed != failed {
		p.h.t.Fatalf("%s: %+v, want it idle with failed %v", when, a, failed)
	}
}

func (p *prompted) wantStarted(when string, started bool) {
	p.h.t.Helper()
	if got := p.followed(); got.Over || got.Started != started {
		p.h.t.Fatalf("%s: %+v, want only started %v", when, got, started)
	}
}

func TestAPromptIsFollowedToTheEndOfItsTurn(t *testing.T) {
	const s = time.Second
	for name, run := range map[string]func(*prompted){
		"a quick turn": func(p *prompted) {
			p.prompt()
			p.hears(1*s, lifecycle.PromptTaken{})
			p.hears(2*s, completes)
			p.wantOver("at its end", false)
		},
		"a turn that fails": func(p *prompted) {
			p.prompt()
			p.hears(1*s, lifecycle.PromptTaken{})
			p.wantStarted("in its turn", true)
			p.hears(2*s, fails)
			p.wantOver("at its end", true)
		},
		"a turn whose end is heard of first": func(p *prompted) {
			p.prompt()
			p.h.clock.advance(2 * s)
			p.hears(2*s, fails)
			p.wantStarted("before its start is known", false)
			p.hears(1*s, lifecycle.PromptTaken{})
			p.wantOver("once it is", true)
		},
		"typed as the last turn ended": func(p *prompted) {
			p.says(lifecycle.PromptTaken{})
			p.h.clock.advance(time.Minute)
			p.prompt()
			p.hears(-s, fails) // its hook took a while
			p.wantStarted("after the end of the last turn", false)
			p.h.clock.advance(time.Minute)
			p.wantStarted("a while later", false)
			p.hears(30*s, lifecycle.PromptTaken{})
			p.wantStarted("in its turn", true)
			p.hears(31*s, completes)
			p.wantOver("at its end", false)
		},
		"typed in a turn not heard of yet": func(p *prompted) {
			p.prompt()
			p.hears(-2*s, lifecycle.PromptTaken{})
			p.wantStarted("in a turn that may take it in", true)
			p.hears(-s, completes)
			p.wantStarted("after a turn that was over before", false)
			p.hears(1*s, lifecycle.PromptTaken{})
			p.hears(2*s, completes)
			p.wantOver("at the end of its own", false)
		},
		"held until the running turn is over": func(p *prompted) {
			p.says(lifecycle.PromptTaken{})
			p.prompt()
			p.hears(1*s, fails)
			p.h.clock.advance(heldGrace - time.Millisecond)
			p.wantStarted("before it starts", true)
			p.hears(3*s, lifecycle.PromptTaken{})
			p.h.clock.advance(time.Minute)
			p.wantStarted("in its own turn", true)
			p.hears(4*s, completes)
			p.wantOver("at its end", false)
		},
		"taken in by the running turn": func(p *prompted) {
			p.says(lifecycle.PromptTaken{})
			p.prompt()
			p.hears(1*s, lifecycle.PromptTaken{})
			p.hears(2*s, completes)
			p.wantStarted("while it may yet start its own", true)
			p.h.clock.advance(heldGrace)
			p.wantOver("once it did not", false)
		},
		"a subagent goes on": func(p *prompted) {
			p.prompt()
			p.hears(1*s, lifecycle.PromptTaken{})
			p.hears(1*s, lifecycle.ChildDescribed{Child: "a", Details: lifecycle.Details{Background: true}})
			p.h.clock.advance(2 * s)
			p.child("a").says(lifecycle.Began{})
			p.hears(3*s, completes)
			p.wantStarted("while it does", true)
			p.child("a").says(lifecycle.Ended{Reason: agent.Finished})
			p.wantStarted("while the agent may wake", true)
			p.h.clock.advance(wakeGrace)
			p.wantOver("once it did not", false)
		},
	} {
		t.Run(name, func(t *testing.T) { run(promptable(t)) })
	}
}

func TestAPromptIsFollowedNoFurtherThanAQuestionOrTheAgentsEnd(t *testing.T) {
	for name, tc := range map[string]struct {
		what lifecycle.Claim
		want domain.AgentState
	}{
		"asks": {lifecycle.Asked{Kind: agent.Permission, Text: "Allow it?"}, domain.AgentBlocked},
		"ends": {lifecycle.Ended{Reason: agent.Finished}, domain.AgentNone},
	} {
		t.Run(name, func(t *testing.T) {
			p := promptable(t)
			p.prompt()
			p.hears(time.Second, lifecycle.PromptTaken{})
			p.hears(2*time.Second, tc.what)
			if got := p.followed(); !got.Over || got.Agent.State != tc.want {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestAPromptIsNotFollowedWithoutWordOfTurns(t *testing.T) {
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	h.host.setBusy(1, true)
	h.seeAgent(1, domain.AgentIdle, true)
	viewer.layoutUntil(agentState(1, domain.AgentIdle))
	prompt := domain.PromptAgent{Pane: 1, Text: "fix it", Follow: true}
	if r := result(t, viewer.c.Request(prompt)); r.Err != nil || r.PromptFollowed {
		t.Errorf("one known from its screen: %+v", r)
	}
	a := h.agentIn(1, "")
	a.who.Process = lifecycle.Process{}
	a.says(lifecycle.NowIs{Status: agent.StatusIdle})
	if r := result(t, viewer.c.Request(prompt)); r.Err != nil || r.PromptFollowed {
		t.Errorf("one that reports its states: %+v", r)
	}
}

func TestWhoeverPromptsIsToldTheAnswer(t *testing.T) {
	const s = time.Second
	says := func(text string) lifecycle.Claim { return lifecycle.TurnEnded{How: agent.Completed, Said: text} }
	for name, tc := range map[string]struct {
		run  func(*prompted)
		want string
	}{
		"of its turn": {func(p *prompted) {
			p.prompt()
			p.hears(1*s, lifecycle.PromptTaken{})
			p.hears(2*s, says("Two.\n\x1b[31mOr three.\n"))
		}, "Two.\n[31mOr three."},
		"not of the turn before": {func(p *prompted) {
			p.says(lifecycle.PromptTaken{})
			p.prompt()
			p.hears(1*s, says("Done with the other thing."))
			p.h.clock.advance(heldGrace - time.Millisecond)
			p.hears(2*s, lifecycle.PromptTaken{})
			p.h.clock.advance(time.Minute)
			p.hears(3*s, says("Two."))
		}, "Two."},
		"not that of the turn before either if there is none": {func(p *prompted) {
			p.says(lifecycle.PromptTaken{})
			p.prompt()
			p.hears(1*s, says("Done with the other thing."))
			p.h.clock.advance(heldGrace - time.Millisecond)
			p.hears(2*s, lifecycle.PromptTaken{})
			p.h.clock.advance(time.Minute)
			p.hears(3*s, completes)
		}, ""},
		"of the turn that took it in": {func(p *prompted) {
			p.says(lifecycle.PromptTaken{})
			p.prompt()
			p.hears(1*s, lifecycle.PromptTaken{})
			p.hears(2*s, says("Two."))
			p.wantStarted("while it may yet start its own", true)
			p.h.clock.advance(heldGrace)
		}, "Two."},
		"once its subagents have found it": {func(p *prompted) {
			p.prompt()
			p.hears(1*s, lifecycle.PromptTaken{})
			p.hears(1*s, lifecycle.ChildDescribed{Child: "a", Details: lifecycle.Details{Background: true}})
			p.h.clock.advance(2 * s)
			p.child("a").says(lifecycle.Began{})
			p.hears(3*s, says("I sent someone to look."))
			p.child("a").says(lifecycle.Ended{Reason: agent.Finished})
			p.hears(4*s, lifecycle.PromptTaken{})
			p.hears(5*s, says("Two."))
		}, "Two."},
	} {
		t.Run(name, func(t *testing.T) {
			p := promptable(t)
			tc.run(p)
			p.wantOver("at its end", false)
			if p.told.Said != tc.want {
				t.Errorf("told %q, want %q", p.told.Said, tc.want)
			}
		})
	}
}

func TestAnAgentThatAnswersCannotAsk(t *testing.T) {
	h := start(t, newFakeHost())
	twoWindows(h)
	h.host.setBusy(1, true)
	h.host.setBusy(2, true)
	h.agentIn(1, "c1").says(lifecycle.Began{})
	h.agentIn(2, "c2").says(lifecycle.Began{})
	ask := func(c *testClient, from, to domain.PaneID) error {
		return result(t, c.c.Request(domain.PromptAgent{Pane: to, Text: "how many?", Ask: true, Asker: from})).Err
	}
	first, second := h.connect(), h.connect()
	if err := ask(first, 1, 1); err == nil || err.Error() != errAsksItself.Error() {
		t.Errorf("one that asks itself: %v", err)
	}
	if err := ask(first, 1, 2); err != nil {
		t.Fatal(err)
	}
	if err := ask(second, 2, 1); err == nil || err.Error() != errAsksWhileAsked.Error() {
		t.Errorf("one that was asked: %v", err)
	}
	if err := ask(second, 0, 1); err != nil {
		t.Errorf("someone outside floe: %v", err)
	}
	first.c.Close()
	if err := ask(h.connect(), 2, 1); err != nil {
		t.Errorf("once it has answered: %v", err)
	}
}
