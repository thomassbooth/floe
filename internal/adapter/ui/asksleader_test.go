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
	t.Parallel()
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

func TestTheSheetHasWhatShowsAsAsking(t *testing.T) {
	t.Parallel()
	led, left := choice("a", "Which first?", "The test", "The docs"), choice("b", "Which limit?", "Per key")
	led.AsksLeader, left.Hushed = true, true
	c, now := sheet(t, 120, 30, led, left, choice("c", "Which name?", "floe"))
	c.wants("Which limit?", "1 of 2")
	if text := c.text(); strings.Contains(text, "Which first?") {
		t.Errorf("a question that is with a leader is there:\n%s", text)
	}
	*now = now.Add(time.Second)
	c.typed("1")
	if got := c.answers(); len(got) != 1 || got[0].Question != "b" {
		t.Errorf("answered %+v", got)
	}
}

func TestAHushedQuestionShowsWithoutAnAlert(t *testing.T) {
	t.Parallel()
	c, _ := taskDay(t, 160, 40)
	list := slices.Clone(c.m.agents)
	show := func(a domain.Agent) {
		a.Since = list[2].Agent.Since
		list = slices.Clone(list)
		list[2].Agent = a
		c.event(domain.AgentsChanged{Agents: list})
		c.change(func(s *domain.Snapshot) { s.Windows[2].Agent = a })
	}
	asks := choice("q1", "Which format?", "CSV", "JSON")
	asks.Hushed = true
	show(asks)
	if c.m.alert != nil {
		t.Errorf("the user was called: %q", c.m.alert.text)
	}
	c.wants("├ ? button", "1 needs you")
	asks.Hushed = false
	show(asks)
	if c.m.alert == nil {
		t.Error("the user was not called once it was theirs")
	}
}
