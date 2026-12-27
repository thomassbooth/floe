package domain

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

// TaskID numbers tasks in the order they were given, for as long as they are kept.
type TaskID int

// TaskState is how far a task has come.
type TaskState int

const (
	// TaskWaiting is a task its agent has not been given yet.
	TaskWaiting TaskState = iota
	// TaskWorking is a task its agent has been given.
	TaskWorking
	// TaskStuck is one whose agent says it cannot go on.
	TaskStuck
	// TaskStopped is one that ended without its agent saying it is done. Floe
	// does not know that it is, so nothing that waits for it goes on.
	TaskStopped
	// TaskDone is one whose agent says it is done.
	TaskDone
)

var taskStates = map[TaskState]string{
	TaskWaiting: "waiting", TaskWorking: "working", TaskStuck: "stuck", TaskStopped: "stopped", TaskDone: "done",
}

func (s TaskState) String() string { return taskStates[s] }

// ParseTaskState is the inverse of String.
func ParseTaskState(s string) (TaskState, error) {
	for state, name := range taskStates {
		if name == s {
			return state, nil
		}
	}
	return 0, fmt.Errorf("unknown task state %q", s)
}

// Task is one agent's part of a job. The agent says itself when it is done.
type Task struct {
	ID   TaskID
	Name string
	// Job is the one that the task is part of.
	Job JobID
	// Prompt is what the agent is told to do.
	Prompt string
	// Filed is what a job file told it to do, if it was given again since in other words.
	Filed string
	Agent Party
	// After has the tasks that have to be done first. It is never changed in place, as
	// copies of a task share it.
	After []TaskID
	// Command, Worktree and Dir are how and where Agent was started, if a job file
	// said so: the program and its arguments, the branch or "", and the folder.
	Command  []string
	Worktree string
	Dir      string
	// Check is a shell command that has to pass before the task is done, or "", and
	// Retry is how often to try again. Nothing acts on either yet.
	Check string
	Retry Retry
	State TaskState
	// Since is when the task came to its State.
	Since time.Time
	// Given is when the task was given.
	Given time.Time
	// Begun is when the agent was given the task, or zero.
	Begun time.Time
	// Report is what the agent said once it was done or stuck, or why the task
	// stopped.
	Report string
	// Reminded is set once the agent was told that the task is still open.
	Reminded bool
	// Heard is set once the job's leader knows of its State.
	Heard bool
	// NeedsYou is set while the task's agent waits for an answer. It is worked out
	// for whoever lists tasks, and not kept.
	NeedsYou bool
	// Quiet is set like NeedsYou, while floe cannot tell whether the agent is done or
	// waits for an answer.
	Quiet bool
}

// Over reports whether the agent has nothing more to do for the task.
func (t Task) Over() bool { return t.State == TaskDone || t.State == TaskStopped }

// Settled reports whether there is nothing left for anyone to do or decide: the
// task is done, or it stopped and the job's leader knows or is gone. The user never
// is, but has nothing to decide once the task's window has closed as well.
func (t Task) Settled(leader Party) bool {
	switch {
	case t.State != TaskStopped:
		return t.State == TaskDone
	case leader.IsUser():
		return t.Heard || t.Agent.Pane == 0
	}
	return t.Heard || leader.Pane == 0
}

// WaitsFor returns those of all that have to be done first and are not.
func (t Task) WaitsFor(all []Task) []Task {
	var out []Task
	for _, id := range t.After {
		i := slices.IndexFunc(all, func(o Task) bool { return o.ID == id })
		if i >= 0 && all[i].State != TaskDone {
			out = append(out, all[i])
		}
	}
	return out
}

// Status is State for people, or "needs you" or "quiet".
func (t Task) Status() string {
	switch {
	case t.NeedsYou:
		return "needs you"
	case t.Quiet:
		return "quiet"
	}
	return t.State.String()
}

// ErrTaskDropped ends a wait for a task that is no more.
var ErrTaskDropped = errors.New("the task was dropped")
