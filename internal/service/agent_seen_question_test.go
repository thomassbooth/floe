package service

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// Some harnesses tell of their turns but not of what they ask, and few have
// rules for their screens that are sure.
func TestAQuestionThatOnlyAnUnsureScreenShowsIsShown(t *testing.T) {
	t.Parallel()
	for name, tell := range map[string]func(a *paneAgent, h *harness){
		"by its events": func(a *paneAgent, _ *harness) { a.says(observed.PromptTaken{}) },
		"by its states": func(_ *paneAgent, h *harness) { h.agentIs(1, domain.AgentWorking, "") },
	} {
		t.Run(name, func(t *testing.T) {
			h := start(t, newFakeHost())
			viewer := twoWindows(h)
			tell(h.agentIn(1, "c1"), h)
			h.seeAgent(1, domain.AgentWorking, false)
			viewer.layoutUntil(agentState(1, domain.AgentWorking))

			h.seeAgent(1, domain.AgentBlocked, false)
			if got := viewer.stateAfter(h, 1, "a look"); got != domain.AgentWorking {
				t.Fatalf("state = %v, want working: a report may be on its way", got)
			}
			h.clock.advance(screenGrace)
			viewer.layoutUntil(agentState(1, domain.AgentBlocked))

			h.clock.advance(time.Second)
			h.seeAgent(1, domain.AgentWorking, false)
			viewer.layoutUntil(agentState(1, domain.AgentWorking))
		})
	}
}

// open counts the requests that are open in pane 1.
func (r *reconciled) open() int {
	n := 0
	for _, lead := range r.life.life.In("1") {
		a, _ := r.life.life.Agent(lead)
		n += len(a.Execution.Requests)
	}
	return n
}

func TestAnUnsureScreenAddsNoQuestionToOneThatIsReported(t *testing.T) {
	t.Parallel()
	const working, blocked = domain.AgentWorking, domain.AgentBlocked
	r := startReconciled(t)
	a := robot(10)
	r.see(working, false)
	r.hear(a, "", observed.Began{}, observed.PromptTaken{}, observed.Asked{Request: "r1", Kind: agent.Permission})
	r.see(blocked, false)
	r.pass(time.Minute)
	if n := r.open(); n != 1 {
		t.Fatalf("%d requests are open, want its own alone", n)
	}
	r.hear(a, "", observed.Settled{Request: "r1"})
	r.see(working, false)
	r.pass(long)
	r.want("once it is answered", working, 0)

	// The screen is first, by more than its grace.
	r.see(blocked, false)
	r.pass(long)
	r.want("not reported yet", blocked, 0)
	r.hear(a, "", observed.Asked{Request: "r2", Kind: agent.Permission}, observed.Settled{Request: "r2"})
	r.see(working, false)
	r.pass(long)
	r.want("reported late, and answered", working, 0)

	// One that has said by its state that it asks will say so again.
	r = startReconciled(t)
	says := func(st agent.Status) {
		r.hear(observed.Origin{Window: "1", Harness: "claude"}, "", observed.NowIs{Status: st})
	}
	says(agent.StatusNeedsSomeone)
	says(agent.StatusWorking)
	r.see(working, false)
	r.see(blocked, false)
	r.pass(time.Minute)
	r.want("its own word stands", working, 0)
}
