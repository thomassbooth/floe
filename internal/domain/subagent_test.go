package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

func withSubagents(t *testing.T, tasks ...Subagent) []Subagent {
	t.Helper()
	s := newSession(t, Right)
	if !s.SetAgent(1, Agent{Kind: "claude", State: AgentWorking, Subagents: tasks}, time.Unix(0, 0), false) {
		t.Fatal("nothing changed")
	}
	w, _ := s.WindowForPane(1)
	return w.Agent.Subagents
}

func TestAWindowKeepsTheNewestSubagentsAndThoseStillRunning(t *testing.T) {
	var tasks []Subagent
	for i := range maxSubagents + 3 {
		tasks = append(tasks, Subagent{ID: string(rune('a' + i)), State: AgentIdle})
	}
	tasks[0].State = AgentWorking
	got := withSubagents(t, tasks...)
	if len(got) != maxSubagents || got[0].ID != "a" || got[1].ID != "e" || got[maxSubagents-1].ID != tasks[len(tasks)-1].ID {
		t.Fatalf("kept %+v", got)
	}
}

func TestWhatASubagentSaysIsKeptShortAndOnOneLine(t *testing.T) {
	given := []Subagent{
		{ID: "x", Kind: "Plan", Description: heard.Outside(strings.Repeat("a", 200)), State: AgentBlocked, Message: heard.Outside("Allow\n  rm -rf build?")},
		{ID: "y", State: AgentWorking, Message: heard.Outside("old")},
		{ID: "z", State: AgentIdle, Failed: true, Message: heard.Outside("API\noverloaded")},
	}
	got := withSubagents(t, given...)
	if got[0].Message.ForUser() != "Allow rm -rf build?" || len([]rune(got[0].Description.ForUser())) != maxSubagentDescribed || got[1].Message.ForUser() != "" ||
		!got[2].Failed || got[2].Message.ForUser() != "API overloaded" || got[2].Equal(Subagent{ID: "z", State: AgentIdle, Message: heard.Outside("API overloaded")}) {
		t.Fatalf("kept %+v", got)
	}
	if given[1].Message.ForUser() != "old" {
		t.Fatal("it changed what it was given, which a sent snapshot may share")
	}
}
