package service

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

func (c *testClient) past() *domain.AgentPast {
	c.t.Helper()
	return result(c.t, c.c.Request(domain.PastAgents{})).Past
}

// types returns once the server has the key.
func (c *testClient) types() {
	c.t.Helper()
	result(c.t, c.c.Request(domain.SendKey{Key: domain.Key{Code: 'x', Text: "x"}}))
}

func spans(a domain.PastAgent) string {
	var out []string
	for _, s := range a.Spans {
		word := s.State.String()
		if s.Failed {
			word = "failed"
		}
		if s.State == domain.AgentNone {
			word = "gone"
		}
		out = append(out, strings.TrimSpace(word+" "+s.Message.ForUser()))
	}
	return strings.Join(out, ", ")
}

func cameBack(ev domain.Event) bool { _, ok := ev.(domain.CameBack); return ok }

func TestThePastIsOfWhenTheUserWasAway(t *testing.T) {
	h := start(t, newFakeHost())
	v := h.open()
	h.agentIs(1, domain.AgentWorking, "")
	v.types()
	left := h.clock.Now()
	h.clock.advance(20 * time.Minute)
	h.agentIs(1, domain.AgentBlocked, "Run it?")
	h.clock.advance(20 * time.Minute)

	p := v.past()
	if p.From.Sub(left).Abs() > time.Second || !p.To.IsZero() {
		t.Fatalf("away from %v to %v, want from %v on", p.From, p.To, left)
	}
	if len(p.Agents) != 1 || !strings.HasSuffix(spans(p.Agents[0]), "working, blocked Run it?") {
		t.Fatalf("agents %+v", p.Agents)
	}

	// Whoever asks is back.
	back := h.clock.Now()
	h.clock.advance(5 * time.Minute)
	v.types()
	if p := v.past(); p.From.Sub(left).Abs() > time.Second || !p.To.Equal(back) {
		t.Fatalf("away from %v to %v, want %v to %v", p.From, p.To, left, back)
	}
}

func TestOnlyAUserComesBack(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	v := h.open()
	v.types()
	result(t, v.c.Request(domain.TerminalFocus{Focused: false}))
	h.clock.advance(time.Hour)
	h.agentIs(1, domain.AgentWorking, "")

	// A client that lost its connection attaches again by itself.
	again := h.connect()
	for _, cmd := range []domain.Command{
		domain.TerminalFocus{Focused: true}, domain.AttachSession{}, domain.SetArea{Size: domain.Size{W: 100, H: 30}},
		domain.TerminalFocus{Focused: false},
	} {
		result(t, again.c.Request(cmd))
	}
	// It comes only if nothing before ended the time away.
	v.apply(domain.TerminalFocus{Focused: true})
	v.eventsUntil(cameBack)
}

func TestThePastKeepsAnAgentWhoseWindowClosed(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	v := twoWindows(h)
	h.clock.advance(time.Hour)
	h.agentIs(1, domain.AgentWorking, "")
	h.agentIs(1, domain.AgentNone, "")
	v.agentsUntil(func(l []domain.WindowInfo) bool { return len(l) == 0 })
	if p := v.past(); len(p.Agents) != 1 || !strings.HasSuffix(spans(p.Agents[0]), "working, gone") {
		t.Fatalf("agents %+v", p.Agents)
	}
}

func TestThePastIsBounded(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	p := newPastService(func() time.Time { return now })
	list := func(message string) []domain.WindowInfo {
		return []domain.WindowInfo{{Pane: 1, Agent: domain.Agent{Kind: "claude", State: domain.AgentBlocked, Message: heard.Outside(message)}}}
	}
	for i := range 3 * maxSpans {
		now = now.Add(time.Second)
		p.changed(list(fmt.Sprint(i)))
	}
	if n := len(p.agents[1].Spans); n > maxSpans {
		t.Errorf("%d spans", n)
	}
	p.changed(nil)
	p.did()
	for range 13 * 12 {
		now = now.Add(5 * time.Minute)
		p.did()
	}
	if p.changed(nil); len(p.agents) != 0 {
		t.Errorf("an agent that is long gone is kept: %+v", p.agents)
	}
}
