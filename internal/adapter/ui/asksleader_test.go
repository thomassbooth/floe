package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestAnAgentThatAsksItsLeaderShowsAsAtWork(t *testing.T) {
	c, _ := taskDay(t, 160, 40)
	before := c.sidebarText()
	list := slices.Clone(c.m.agents)
	asks := choice("q1", "Which format?", "CSV", "JSON")
	asks.AsksLeader, asks.Since, asks.Subagents = true, list[2].Agent.Since, list[2].Agent.Subagents
	list[2].Agent = asks
	c.event(domain.AgentsChanged{Agents: list})
	c.change(func(s *domain.Snapshot) { s.Windows[2].Agent = asks })
	if after := c.sidebarText(); !slices.Equal(before, after) {
		t.Errorf("the sidebar changed to:\n%s\nfrom:\n%s", strings.Join(after, "\n"), strings.Join(before, "\n"))
	}
	if text := c.text(); strings.Contains(text, "need") || strings.Contains(text, "waiting for you") || strings.Contains(text, "Which format?") {
		t.Errorf("it calls the user:\n%s", text)
	}
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	c.wants("asks leader", "web asks its leader", "Which format?", "1-2 answer")
}

func TestTheSheetHasWhatLeadersAreAskedOnceTheUserIsAskedNothing(t *testing.T) {
	led := choice("a", "Which first?", "The test", "The docs")
	led.AsksLeader = true
	c, _ := sheet(t, 120, 30, led, choice("b", "Which limit?", "Per key"))
	c.wants("Which limit?")
	if text := c.text(); strings.Contains(text, "Which first?") {
		t.Errorf("a leader's question is among the user's:\n%s", text)
	}

	c, now := sheet(t, 120, 30, led)
	c.wants("Which first?", "asks its leader, waiting 1m")
	*now = now.Add(time.Second)
	c.typed("2")
	if got := c.answers(); len(got) != 1 || got[0].Question != "a" {
		t.Errorf("answered %+v", got)
	}
}
