package domain

import (
	"testing"
	"time"
)

func TestUpdateTasksMatchesSubagentsToWhatAnnouncedThem(t *testing.T) {
	t0 := time.Unix(1000, 0)
	// Two subagents of one kind are announced before either has an ID,
	// as when Claude Code starts them side by side.
	var tasks []Task
	tasks = UpdateTasks(tasks, TaskReport{Kind: "Explore", Description: "List text files", State: AgentWorking}, t0)
	tasks = UpdateTasks(tasks, TaskReport{Kind: "Explore", Description: "Read the notes", State: AgentWorking}, t0)

	// Their first tool calls name them, oldest first.
	tasks = UpdateTasks(tasks, TaskReport{ID: "a1", Kind: "Explore", State: AgentWorking}, t0)
	tasks = UpdateTasks(tasks, TaskReport{ID: "a2", Kind: "Explore", State: AgentWorking}, t0)
	if len(tasks) != 2 || tasks[0].ID != "a1" || tasks[0].Description != "List text files" ||
		tasks[1].ID != "a2" || tasks[1].Description != "Read the notes" {
		t.Fatalf("tasks = %+v", tasks)
	}

	// Finishing keeps what the report leaves out.
	t1 := t0.Add(time.Minute)
	tasks = UpdateTasks(tasks, TaskReport{ID: "a1", State: AgentIdle}, t1)
	if got := tasks[0]; !got.Finished() || got.Description != "List text files" || !got.Since.Equal(t1) || got.Kind != "Explore" {
		t.Fatalf("finished task = %+v", got)
	}
}

func TestUpdateTasksLeavesAFinishedSubagentFinishedOnTrailingNews(t *testing.T) {
	t0, t1 := time.Unix(1000, 0), time.Unix(1001, 0)
	tasks := UpdateTasks(nil, TaskReport{ID: "a", State: AgentIdle}, t0)
	tasks = UpdateTasks(tasks, TaskReport{ID: "a", Description: "Map it", State: AgentWorking, Trailing: true}, t1)
	if got := tasks[0]; !got.Finished() || !got.Since.Equal(t0) || got.Description != "Map it" {
		t.Fatalf("after trailing news: %+v", got)
	}
	tasks = UpdateTasks(tasks, TaskReport{ID: "a", State: AgentWorking}, t1)
	if tasks[0].Finished() {
		t.Fatal("a subagent that starts something should be running again")
	}
	// The answer to its question lets the tool call go through.
	tasks = UpdateTasks(tasks, TaskReport{ID: "a", State: AgentBlocked, Message: "Allow?"}, t1)
	tasks = UpdateTasks(tasks, TaskReport{ID: "a", State: AgentWorking, Trailing: true}, t1)
	if got := tasks[0]; got.State != AgentWorking || got.Message != "" {
		t.Fatalf("after its tool call: %+v", got)
	}
}

func TestUpdateTasksPrefersTheAnnouncementWithTheSameDescription(t *testing.T) {
	t0 := time.Unix(1000, 0)
	var tasks []Task
	tasks = UpdateTasks(tasks, TaskReport{Kind: "Explore", Description: "first", State: AgentWorking}, t0)
	tasks = UpdateTasks(tasks, TaskReport{Kind: "Explore", Description: "second", State: AgentWorking}, t0)
	// A background launch says both the ID and the description.
	tasks = UpdateTasks(tasks, TaskReport{ID: "b", Kind: "Explore", Description: "second", State: AgentWorking}, t0)
	if tasks[0].ID != "" || tasks[1].ID != "b" {
		t.Fatalf("tasks = %+v", tasks)
	}
}

func TestUpdateTasksAddsSubagentsItNeverHeardAnnounced(t *testing.T) {
	tasks := UpdateTasks(nil, TaskReport{ID: "x", Kind: "Plan", State: AgentBlocked, Message: "Allow\n  rm -rf build?"}, time.Unix(0, 0))
	if len(tasks) != 1 || tasks[0].Kind != "Plan" || tasks[0].Message != "Allow rm -rf build?" {
		t.Fatalf("tasks = %+v", tasks)
	}
	if state, msg, ok := TasksState(tasks); !ok || state != AgentBlocked || msg != "Allow rm -rf build?" {
		t.Fatalf("TasksState = %v %q %v", state, msg, ok)
	}
}

func TestUpdateTasksNeverChangesTheTasksItWasGiven(t *testing.T) {
	before := []Task{{ID: "a", State: AgentWorking}}
	UpdateTasks(before, TaskReport{ID: "a", State: AgentIdle}, time.Unix(0, 0))
	if before[0].State != AgentWorking {
		t.Fatal("UpdateTasks changed its input, which a sent snapshot may share")
	}
}

func TestUpdateTasksKeepsTheNewestAndThoseStillRunning(t *testing.T) {
	var tasks []Task
	for i := range maxTasks + 3 {
		state := AgentIdle
		if i == 0 {
			state = AgentWorking
		}
		tasks = UpdateTasks(tasks, TaskReport{ID: string(rune('a' + i)), State: state}, time.Unix(0, 0))
	}
	if len(tasks) != maxTasks || tasks[0].ID != "a" || tasks[len(tasks)-1].ID != string(rune('a'+maxTasks+2)) {
		t.Fatalf("kept %d tasks: %+v", len(tasks), tasks)
	}
	if got := ForgetFinished(tasks, time.Unix(0, 0)); len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("ForgetFinished = %+v", got)
	}
	if _, _, ok := TasksState(ForgetFinished(tasks[1:], time.Unix(0, 0))); ok {
		t.Fatal("no task is running, so they should say nothing about the window")
	}
}

func TestSettleTasksFinishesWhatIsNoLongerRunning(t *testing.T) {
	t0, t1 := time.Unix(1000, 0), time.Unix(2000, 0)
	var tasks []Task
	// An interrupted foreground subagent, one never named, one blocked in
	// the background and one in the background floe has not heard of.
	tasks = UpdateTasks(tasks, TaskReport{ID: "fg", Kind: "Explore", State: AgentWorking}, t0)
	tasks = UpdateTasks(tasks, TaskReport{Kind: "Plan", Description: "plan it", State: AgentWorking}, t0)
	tasks = UpdateTasks(tasks, TaskReport{ID: "bg", Kind: "general-purpose", State: AgentBlocked, Message: "Allow?"}, t0)
	tasks = SettleTasks(tasks, []TaskReport{
		{ID: "bg", Kind: "general-purpose"},
		{ID: "new", Kind: "Explore", Description: "look around"},
	}, t1)

	want := []struct {
		id    string
		state AgentState
	}{{"fg", AgentIdle}, {"", AgentIdle}, {"bg", AgentBlocked}, {"new", AgentWorking}}
	if len(tasks) != len(want) {
		t.Fatalf("tasks = %+v", tasks)
	}
	for i, w := range want {
		if tasks[i].ID != w.id || tasks[i].State != w.state {
			t.Errorf("task %d = %+v, want %s %v", i, tasks[i], w.id, w.state)
		}
	}
	if tasks[2].Message != "Allow?" || !tasks[2].Since.Equal(t0) || !tasks[0].Since.Equal(t1) {
		t.Errorf("tasks = %+v", tasks)
	}
	if _, _, ok := TasksState(SettleTasks(tasks, nil, t1)); ok {
		t.Fatal("with nothing running, no task should be busy")
	}
}

func TestForgetFinishedKeepsWhatFinishedLater(t *testing.T) {
	t0 := time.Unix(1000, 0)
	tasks := []Task{
		{ID: "old", State: AgentIdle, Since: t0},
		{ID: "new", State: AgentIdle, Since: t0.Add(time.Second)},
		{ID: "busy", State: AgentWorking, Since: t0},
	}
	if got := ForgetFinished(tasks, t0); len(got) != 2 || got[0].ID != "new" || got[1].ID != "busy" {
		t.Fatalf("ForgetFinished = %+v", got)
	}
}

func TestUpdateTasksDoesNotNameAFinishedSubagent(t *testing.T) {
	t0 := time.Unix(1000, 0)
	// An interrupted subagent never got its ID, and stays listed for a while.
	tasks := SettleTasks([]Task{{Kind: "Explore", Description: "interrupted", State: AgentWorking}}, nil, t0)
	tasks = UpdateTasks(tasks, TaskReport{Kind: "Explore", Description: "next", State: AgentWorking}, t0)
	tasks = UpdateTasks(tasks, TaskReport{ID: "b", Kind: "Explore", State: AgentWorking}, t0)
	if len(tasks) != 2 || !tasks[0].Finished() || tasks[0].ID != "" || tasks[1].ID != "b" {
		t.Fatalf("tasks = %+v", tasks)
	}
}
