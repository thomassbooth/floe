package domain

import (
	"strings"
	"testing"
	"time"
)

func withTasks(t *testing.T, tasks ...Task) []Task {
	t.Helper()
	s := newSession(t, Right)
	if !s.SetAgent(1, Agent{Kind: "claude", State: AgentWorking, Tasks: tasks}, time.Unix(0, 0), false) {
		t.Fatal("nothing changed")
	}
	w, _ := s.WindowForPane(1)
	return w.Agent.Tasks
}

func TestAWindowKeepsTheNewestSubagentsAndThoseStillRunning(t *testing.T) {
	var tasks []Task
	for i := range maxTasks + 3 {
		tasks = append(tasks, Task{ID: string(rune('a' + i)), State: AgentIdle})
	}
	tasks[0].State = AgentWorking
	got := withTasks(t, tasks...)
	if len(got) != maxTasks || got[0].ID != "a" || got[1].ID != "e" || got[maxTasks-1].ID != tasks[len(tasks)-1].ID {
		t.Fatalf("kept %+v", got)
	}
}

func TestWhatASubagentSaysIsKeptShortAndOnOneLine(t *testing.T) {
	given := []Task{
		{ID: "x", Kind: "Plan", Description: strings.Repeat("a", 200), State: AgentBlocked, Message: "Allow\n  rm -rf build?"},
		{ID: "y", State: AgentWorking, Message: "old"},
		{ID: "z", State: AgentIdle, Failed: true, Message: "API\noverloaded"},
	}
	got := withTasks(t, given...)
	if got[0].Message != "Allow rm -rf build?" || len([]rune(got[0].Description)) != maxTaskDescribed || got[1].Message != "" ||
		!got[2].Failed || got[2].Message != "API overloaded" || got[2].Equal(Task{ID: "z", State: AgentIdle, Message: "API overloaded"}) {
		t.Fatalf("kept %+v", got)
	}
	if given[1].Message != "old" {
		t.Fatal("it changed what it was given, which a sent snapshot may share")
	}
}
