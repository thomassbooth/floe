package service

import (
	"fmt"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
)

// toolCalls returns what takes in one tool call of an agent and works out what
// its window shows, where so many of its subagents have ended.
func toolCalls(past int) func() {
	clk := &clock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	life := newLifeService(nil, clk.Now)
	loop := newReconcileService(life, newPlaceService().lost, clk.Now, clk.After)
	show := newAgentShow(1, func() heard.Sandbox { return heard.Nowhere }, life.life, loop)
	who := robot(10)
	say := func(who observed.Origin, what observed.Claim) {
		clk.advance(time.Millisecond)
		life.take(observed.Observation{Who: who, At: clk.Now(), What: what})
		life.takeHappened()
	}
	say(who, observed.PromptTaken{})
	for i := range past {
		child := who
		child.Child = fmt.Sprint("k", i)
		say(child, observed.Began{})
		say(child, observed.Ended{Reason: agent.Finished})
	}
	loop.sighted(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: domain.AgentWorking, Sure: true})
	return func() {
		say(who, observed.ToolBegan{Call: "c", Tool: "Bash"})
		say(who, observed.ToolEnded{Call: "c"})
		loop.check()
		show.agent(clk.Now())
	}
}

func BenchmarkAToolCall(b *testing.B) {
	for _, past := range []int{0, 500, 5000} {
		b.Run(fmt.Sprintf("%d-ended", past), func(b *testing.B) {
			b.ReportAllocs()
			call := toolCalls(past)
			for b.Loop() {
				call()
			}
		})
	}
}

// What has ended is kept for a day, and a busy agent has hundreds of subagents
// in that time.
func TestWhatHasEndedMakesNothingSlower(t *testing.T) {
	const runs = 200
	none, many := testing.AllocsPerRun(runs, toolCalls(0)), testing.AllocsPerRun(runs, toolCalls(1000))
	if many > none+2 {
		t.Errorf("a tool call takes %.0f allocations after 1000 subagents, and %.0f after none", many, none)
	}
}
