package service

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

func (h *harness) looks(st domain.AgentState, sure bool) {
	h.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "mystery", Agent: st, Sure: sure})
}

func inState(st domain.AgentState) func(domain.Agent) bool {
	return func(a domain.Agent) bool { return a.State == st }
}

// Nothing but the movement of its screen is known of it.
func TestAnAgentKnownByItsMovementGoesQuietAndIsNotPrompted(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	h.host.setBusy(1, true)
	h.looks(domain.AgentQuiet, false)
	agentOf(t, c, 1, inState(domain.AgentQuiet))
	h.looks(domain.AgentWorking, false)
	agentOf(t, c, 1, inState(domain.AgentWorking))
	h.clock.advance(time.Minute)
	h.looks(domain.AgentQuiet, false)
	if a := agentOf(t, c, 1, inState(domain.AgentQuiet)); a.Done() || a.Status() != "quiet" {
		t.Fatalf("it may be waiting for an answer: %+v", a)
	}

	r := result(t, h.connect().c.Request(domain.PromptAgent{Pane: 1, Text: "go on"}))
	if r.Err == nil || r.Err.Error() != domain.ErrAgentQuiet.Error() {
		t.Fatalf("prompt: %v", r.Err)
	}
	if got := h.host.typed(1); got != "" {
		t.Fatalf("typed %q", got)
	}

	// A rule that knows its prompt settles it.
	h.looks(domain.AgentIdle, true)
	agentOf(t, c, 1, inState(domain.AgentIdle))
	if r := result(t, h.connect().c.Request(domain.PromptAgent{Pane: 1, Text: "go on"})); r.Err != nil {
		t.Fatal(r.Err)
	}
}

func TestAQuestionThatLeavesTheScreenDoesNotStayOpen(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	h.looks(domain.AgentWorking, false)
	h.looks(domain.AgentBlocked, true)
	agentOf(t, c, 1, inState(domain.AgentBlocked))
	h.looks(domain.AgentQuiet, false)
	agentOf(t, c, 1, inState(domain.AgentQuiet))
}

// Quiet is for what no one tells: an agent's own word on whether it rests wins.
func TestQuietGivesWayToWhatTheAgentReports(t *testing.T) {
	t.Parallel()
	who := robot(10)
	at := func(st agent.Status) observed.Claim { return observed.NowIs{Status: st} }
	for _, c := range []struct {
		name string
		says []observed.Claim
		want bool
	}{
		{"it says that it rests", []observed.Claim{at(agent.StatusIdle)}, false},
		{"it works, and says when it rests", []observed.Claim{at(agent.StatusIdle), at(agent.StatusWorking)}, false},
		{"it only ever said that it works", []observed.Claim{at(agent.StatusWorking)}, true},
		{"it asks", []observed.Claim{at(agent.StatusNeedsSomeone)}, false},
		{"it tells everything", []observed.Claim{observed.Began{}, observed.PromptTaken{}}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := startReconciled(t)
			r.see(domain.AgentWorking, false)
			r.hear(who, "", c.says...)
			r.see(domain.AgentQuiet, false)
			lead := r.life.life.In("1")[0]
			if got := r.loop.quiet(1, lead); got != c.want {
				t.Fatalf("quiet = %v, want %v", got, c.want)
			}
		})
	}
}
