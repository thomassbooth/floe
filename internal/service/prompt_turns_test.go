package service

import (
	"cmp"
	"fmt"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

var (
	completes = observed.TurnEnded{How: agent.Completed}
	fails     = observed.TurnEnded{How: agent.Failed, Why: "overloaded"}
)

// prompted is an agent in window 1 that reports its turns, and a script that
// prompts it.
type prompted struct {
	*paneAgent
	script *testClient
	// text is what it asks, if not to fix it.
	text string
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
	p.says(observed.Began{})
	h.clock.advance(time.Minute)
	return p
}

func (p *prompted) prompt() {
	p.h.t.Helper()
	p.typed = p.h.clock.Now()
	if r := result(p.h.t, p.script.c.Request(domain.PromptAgent{Pane: 1, Text: cmp.Or(p.text, "fix it"), Follow: true})); r.Err != nil || !r.PromptFollowed {
		p.h.t.Fatalf("prompt: %+v", r)
	}
}

// hears has what the agent said some time after the prompt, or before it, come
// in now.
func (p *prompted) hears(after time.Duration, what observed.Claim) {
	p.h.t.Helper()
	o := observed.Observation{Who: p.who, At: p.typed.Add(after), What: what}
	if r := result(p.h.t, p.c.c.Request(domain.ObserveAgent{Pane: p.pane, Observations: []observed.Observation{o}})); r.Err != nil {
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
	t.Parallel()
	const s = time.Second
	for name, run := range map[string]func(*prompted){
		"a quick turn": func(p *prompted) {
			p.prompt()
			p.hears(1*s, observed.PromptTaken{})
			p.hears(2*s, completes)
			p.wantOver("at its end", false)
		},
		"a turn that fails": func(p *prompted) {
			p.prompt()
			p.hears(1*s, observed.PromptTaken{})
			p.wantStarted("in its turn", true)
			p.hears(2*s, fails)
			p.wantOver("at its end", true)
		},
		"a turn whose end is heard of first": func(p *prompted) {
			p.prompt()
			p.h.clock.advance(2 * s)
			p.hears(2*s, fails)
			p.wantStarted("before its start is known", false)
			p.hears(1*s, observed.PromptTaken{})
			p.wantOver("once it is", true)
		},
		"typed as the last turn ended": func(p *prompted) {
			p.says(observed.PromptTaken{})
			p.h.clock.advance(time.Minute)
			p.prompt()
			p.hears(-s, fails) // its hook took a while
			p.wantStarted("after the end of the last turn", false)
			p.h.clock.advance(time.Minute)
			p.wantStarted("a while later", false)
			p.hears(30*s, observed.PromptTaken{})
			p.wantStarted("in its turn", true)
			p.hears(31*s, completes)
			p.wantOver("at its end", false)
		},
		"typed in a turn not heard of yet": func(p *prompted) {
			p.prompt()
			p.hears(-2*s, observed.PromptTaken{})
			p.wantStarted("in a turn that may take it in", true)
			p.hears(-s, completes)
			p.wantStarted("after a turn that was over before", false)
			p.hears(1*s, observed.PromptTaken{})
			p.hears(2*s, completes)
			p.wantOver("at the end of its own", false)
		},
		"held until the running turn is over": func(p *prompted) {
			p.says(observed.PromptTaken{})
			p.prompt()
			p.hears(1*s, fails)
			p.h.clock.advance(heldGrace - time.Millisecond)
			p.wantStarted("before it starts", true)
			p.hears(3*s, observed.PromptTaken{})
			p.h.clock.advance(time.Minute)
			p.wantStarted("in its own turn", true)
			p.hears(4*s, completes)
			p.wantOver("at its end", false)
		},
		"taken in by the running turn": func(p *prompted) {
			p.says(observed.PromptTaken{})
			p.prompt()
			p.hears(1*s, observed.PromptTaken{})
			p.hears(2*s, completes)
			p.wantStarted("while it may yet start its own", true)
			p.h.clock.advance(heldGrace)
			p.wantOver("once it did not", false)
		},
		"a subagent goes on": func(p *prompted) {
			p.prompt()
			p.hears(1*s, observed.PromptTaken{})
			p.hears(1*s, observed.ChildDescribed{Child: "a", Details: observed.Details{Background: true}})
			p.h.clock.advance(2 * s)
			p.child("a").says(observed.Began{})
			p.hears(3*s, completes)
			p.wantStarted("while it does", true)
			p.child("a").says(observed.Ended{Reason: agent.Finished})
			p.wantStarted("while the agent may wake", true)
			p.h.clock.advance(wakeGrace)
			p.wantOver("once it did not", false)
		},
	} {
		t.Run(name, func(t *testing.T) { run(promptable(t)) })
	}
}

func TestAPromptIsFollowedNoFurtherThanAQuestionOrTheAgentsEnd(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		what observed.Claim
		want domain.AgentState
	}{
		"asks": {observed.Asked{Kind: agent.Permission, Text: "Allow it?"}, domain.AgentBlocked},
		"ends": {observed.Ended{Reason: agent.Finished}, domain.AgentNone},
	} {
		t.Run(name, func(t *testing.T) {
			p := promptable(t)
			p.prompt()
			p.hears(time.Second, observed.PromptTaken{})
			p.hears(2*time.Second, tc.what)
			if got := p.followed(); !got.Over || got.Agent.State != tc.want {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestAPromptIsNotFollowedWithoutWordOfTurns(t *testing.T) {
	t.Parallel()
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
	a.who.Process = observed.Process{}
	a.says(observed.NowIs{Status: agent.StatusIdle})
	if r := result(t, viewer.c.Request(prompt)); r.Err != nil || r.PromptFollowed {
		t.Errorf("one that reports its states: %+v", r)
	}
}

func TestWhoeverPromptsIsToldTheAnswer(t *testing.T) {
	t.Parallel()
	const s = time.Second
	says := func(text string) observed.Claim { return observed.TurnEnded{How: agent.Completed, Said: text} }
	for name, tc := range map[string]struct {
		run  func(*prompted)
		want string
	}{
		"of its turn": {func(p *prompted) {
			p.prompt()
			p.hears(1*s, observed.PromptTaken{})
			p.hears(2*s, says("Two.\n\x1b[31mOr three.\n"))
		}, "Two.\n[31mOr three."},
		"not of the turn before": {func(p *prompted) {
			p.says(observed.PromptTaken{})
			p.prompt()
			p.hears(1*s, says("Done with the other thing."))
			p.h.clock.advance(heldGrace - time.Millisecond)
			p.hears(2*s, observed.PromptTaken{})
			p.h.clock.advance(time.Minute)
			p.hears(3*s, says("Two."))
		}, "Two."},
		"not that of the turn before either if there is none": {func(p *prompted) {
			p.says(observed.PromptTaken{})
			p.prompt()
			p.hears(1*s, says("Done with the other thing."))
			p.h.clock.advance(heldGrace - time.Millisecond)
			p.hears(2*s, observed.PromptTaken{})
			p.h.clock.advance(time.Minute)
			p.hears(3*s, completes)
		}, ""},
		"of the turn that took it in": {func(p *prompted) {
			p.says(observed.PromptTaken{})
			p.prompt()
			p.hears(1*s, observed.PromptTaken{})
			p.hears(2*s, says("Two."))
			p.wantStarted("while it may yet start its own", true)
			p.h.clock.advance(heldGrace)
		}, "Two."},
		"once its subagents have found it": {func(p *prompted) {
			p.prompt()
			p.hears(1*s, observed.PromptTaken{})
			p.hears(1*s, observed.ChildDescribed{Child: "a", Details: observed.Details{Background: true}})
			p.h.clock.advance(2 * s)
			p.child("a").says(observed.Began{})
			p.hears(3*s, says("I sent someone to look."))
			p.child("a").says(observed.Ended{Reason: agent.Finished})
			p.hears(4*s, observed.PromptTaken{})
			p.hears(5*s, says("Two."))
		}, "Two."},
	} {
		t.Run(name, func(t *testing.T) {
			p := promptable(t)
			tc.run(p)
			p.wantOver("at its end", false)
			if p.told.Said.ForUser() != tc.want {
				t.Errorf("told %q, want %q", p.told.Said, tc.want)
			}
		})
	}
}

func TestAnAgentThatAnswersCannotAsk(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	twoWindows(h)
	h.host.setBusy(1, true)
	h.host.setBusy(2, true)
	h.agentIn(1, "c1").says(observed.Began{})
	h.agentIn(2, "c2").says(observed.Began{})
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

// another is another script that prompts the same agent.
func (p *prompted) another() *prompted {
	p.markers += 1000
	return &prompted{paneAgent: p.paneAgent, script: p.h.connect(), markers: p.markers + 1000}
}

// turn has the agent begin a turn, of which it hands on what it was asked, if anything.
func (p *prompted) turn(said string, asked ...string) {
	p.h.t.Helper()
	what := []observed.Claim{observed.PromptTaken{}}
	for _, text := range asked {
		what = append(what, observed.Prompted{Text: text})
	}
	p.says(what...)
	p.says(observed.TurnEnded{How: agent.Completed, Said: said})
}

func (p *prompted) wantAnswer(want string) {
	p.h.t.Helper()
	if got := p.followed(); !got.Over || got.Unsure || got.Said.ForUser() != want || got.Agent.State != domain.AgentIdle || got.Agent.Failed {
		p.h.t.Fatalf("told %+v, want the answer %q", got, want)
	}
}

// Prompts for an agent that is still starting are typed together once it reads them,
// however far apart they came.
func TestTwoWhoPromptAStartingAgentAreEachToldTheirAnswer(t *testing.T) {
	t.Parallel()
	first := promptable(t)
	second := first.another()
	first.h.host.setDeaf(1, true)
	ask := func(p *prompted, text string) <-chan domain.Result {
		return p.script.c.Request(domain.PromptAgent{Pane: 1, Text: text, Follow: true})
	}
	a := ask(first, "one")
	first.h.clock.advance(5 * time.Second)
	b := ask(second, "two")
	first.h.host.setDeaf(1, false)
	for _, reply := range []<-chan domain.Result{a, b} {
		if r := result(t, reply); r.Err != nil || !r.PromptFollowed {
			t.Fatalf("prompt: %+v", r)
		}
	}
	first.turn("the first answer")
	if got := second.followed(); got.Over {
		t.Errorf("the second script was told %q before the agent began on its prompt", got.Said)
	}
	first.turn("the second answer")
	first.wantAnswer("the first answer")
	second.wantAnswer("the second answer")
}

func TestAnAnswerIsToTheQuestion(t *testing.T) {
	t.Parallel()
	for name, run := range map[string]func(*prompted){
		"not what a subagent from before found": func(p *prompted) {
			p.says(observed.PromptTaken{}, observed.ChildDescribed{Child: "a", Details: observed.Details{Background: true}})
			p.child("a").says(observed.Began{})
			p.says(completes)
			p.h.clock.advance(time.Minute)
			p.prompt()
			p.turn("On port 8080.")
			p.child("a").says(observed.Ended{Reason: agent.Finished})
			p.turn("Two tests fail.")
			p.wantAnswer("On port 8080.")
		},
		"not to what the user typed just before": func(p *prompted) {
			p.prompt()
			p.turn("Hello.", "hi there")
			p.wantStarted("while its own is to come", true)
			p.turn("On port 8080.", "fix it")
			p.wantAnswer("On port 8080.")
		},
		"not to what was typed for nobody that waits": func(p *prompted) {
			if r := result(p.h.t, p.script.c.Request(domain.PromptAgent{Pane: 1, Text: "tidy up"})); r.Err != nil {
				p.h.t.Fatal(r.Err)
			}
			p.prompt()
			p.turn("All tidy.")
			p.wantStarted("while its own is to come", true)
			p.turn("On port 8080.")
			p.wantAnswer("On port 8080.")
		},
		"whatever goes wrong with the next": func(p *prompted) {
			second := p.another()
			p.prompt()
			second.prompt()
			p.says(observed.PromptTaken{})
			p.send(domain.ObserveAgent{}, observed.TurnEnded{How: agent.Completed, Said: "On port 8080."}, observed.PromptTaken{}, fails)
			p.wantAnswer("On port 8080.")
			if got := second.followed(); !got.Over || !got.Agent.Failed {
				p.h.t.Fatalf("whoever asked next was told %+v", got)
			}
		},
		"put together with another": func(p *prompted) {
			second := p.another()
			second.text = "which user?"
			p.prompt()
			second.prompt()
			p.turn("Port 8080, user floe.", "fix it\nwhich user?")
			p.wantAnswer("Port 8080, user floe.")
			second.wantAnswer("Port 8080, user floe.")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run(promptable(t))
		})
	}
}

// What wakes an agent can have a text of its own, which looks like a prompt.
func TestAWakeWithATextOfItsOwnLeavesNoSureAnswer(t *testing.T) {
	t.Parallel()
	p := promptable(t)
	p.prompt()
	p.says(observed.PromptTaken{}, observed.Prompted{Text: "fix it"}, observed.ChildDescribed{Child: "a", Details: observed.Details{Background: true}})
	p.child("a").says(observed.Began{})
	p.says(observed.TurnEnded{How: agent.Completed, Said: "A subagent looks into it."})
	p.child("a").says(observed.Ended{Reason: agent.Finished})
	p.turn("On port 8080.", "Subagent a is done.")
	p.h.clock.advance(heldGrace)
	p.wantOver("once it rests", false)
	if !p.told.Unsure || p.told.Said.ForUser() != "" {
		t.Errorf("told %+v, want that there is no telling", p.told)
	}
}

func TestAnAnswerThatMayBeAnothersIsNotGiven(t *testing.T) {
	t.Parallel()
	p := promptable(t)
	second := p.another()
	second.text = "which user?"
	p.prompt()
	second.prompt()
	p.turn("On port 8080.", "fix it")
	p.h.clock.advance(heldGrace)
	second.wantStarted("while its turn may be late", true)
	p.h.clock.advance(startGrace)
	second.wantOver("once it is not", false)
	if !second.told.Unsure || second.told.Said.ForUser() != "" {
		t.Errorf("told %+v, want that there is no telling", second.told)
	}
}
