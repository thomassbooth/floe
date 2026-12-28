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
	// TaskChecking is one whose agent says it is done, while its check runs.
	TaskChecking
	// TaskReviewing is one whose check has passed, while another agent reviews it.
	TaskReviewing
	// TaskStuck is one whose agent says it cannot go on.
	TaskStuck
	// TaskStopped is one that ended without its agent saying it is done. Floe
	// does not know that it is, so nothing that waits for it goes on.
	TaskStopped
	// TaskDone is one whose agent says it is done, and whose check passed if it has one.
	// If it was to be reviewed, Reviews says what came of that.
	TaskDone
)

var taskStates = map[TaskState]string{
	TaskWaiting: "waiting", TaskWorking: "working", TaskChecking: "checking", TaskReviewing: "reviewing", TaskStuck: "stuck", TaskStopped: "stopped", TaskDone: "done",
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

// Task is one agent's part of a job. The agent says itself when it is done, and a check
// can have to agree.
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
	// Command and Worktree are how Agent was started, if a job file said so: the program
	// and its arguments, and the branch or "".
	Command  []string
	Worktree string
	// Dir is the folder that the agent works in, or "" if that is not known.
	Dir string
	// Check is a shell command that has to pass before the task is done, or "", and
	// Retry is how often to try again.
	Check string
	Retry Retry
	// Touches are globs for all that the task may change in its worktree, or none.
	Touches []string
	// Review is the command that starts the agent which reviews the task once its check
	// has passed, as a job file has it, or none. ReviewArgs is that with its program found.
	Review, ReviewArgs []string
	// Round is the review that goes on, while the task is TaskReviewing, and Reviews what
	// floe keeps of those that ended.
	Round   ReviewRound
	Reviews Reviews
	// Finder is the reviewer whose finding last counted, while it waits in its window to
	// confirm what comes of that. FinderDir is the folder that it was opened in, which its
	// program runs in, FinderLast the checkout of the round of that finding, and
	// FinderRead the task's text as it was told it.
	Finder     Party
	FinderDir  string
	FinderLast string
	FinderRead string
	// Base is the commit that its worktree was at when the agent was given the task, or
	// "" if it has none or that is not known. What the task changed is told against it.
	Base string
	// First is the commit that the work in its worktree began from, if another task worked
	// there before it, or "". What is frozen is told against that, so that no change to it
	// is gone with a new task, and what the task touches only against Base, so that it is
	// not charged with the work of the task before it.
	First string
	// Tip is the commit that its branch was at when floe last found it done, or "". No
	// agent can make that up, so what a task that comes after it has exactly as in that
	// commit is taken for this task's work, and not charged to the other.
	Tip string
	// CheckID is the run that a task that is checked waits for: of Check or, while Scoping
	// is set, of finding what it changed. That comes first, and again once the check has
	// passed, which Checked says, as the check or the agent can have changed more by then.
	CheckID CheckID
	Scoping bool
	Checked bool
	// Committed is set, for a task with a reviewer, once floe saw before its check that
	// all of its work was committed, until its agent says again that it is done. What is
	// not committed after that is the check's doing, and not held against the agent.
	Committed bool
	// Left are the paths that floe found in no commit when it looked after the task's
	// check last ran, and LeftMore how many others there were: what the check left there,
	// which is not held against the agent the next time either.
	Left     []string
	LeftMore int
	// Failing is set while floe looks at what a check that failed left, and Pending is
	// how it failed, which the agent hears after that.
	Failing bool
	Pending CheckFailure
	// ReviewBegan is when its review began, a restart of floe before that included, or
	// zero. The window of its reviewer has to open within a time of that.
	ReviewBegan time.Time
	// Tries counts how often the task was tried and failed, by its check or as its
	// agent's turn failed, which Retry limits.
	Tries int
	// FailedTurns counts the turns of its agent that failed since the last that did not,
	// and TurnFailure is why the last of them did, or "".
	FailedTurns int
	TurnFailure string
	// RetryAt is when floe asks its agent to go on after a turn that failed, or zero. The
	// task is TaskWorking until then.
	RetryAt time.Time
	// Failure is how the check last failed, if it has not passed since.
	Failure CheckFailure
	// Run is the last run of Check that ended, whether it passed or not.
	Run CheckRun
	// Looked is what floe found when it last looked at what the task changed, and
	// Breaches counts the looks that found what it may not change, those of the tasks
	// that it took the place of included.
	Looked   Looked
	Breaches Breaches
	// Past is what came before a task that was given again under its name.
	Past Past
	// Untold is set until the agent of a task that it works on again knows of Failure.
	Untold bool
	State  TaskState
	// Since is when the task came to its State.
	Since time.Time
	// Given is when the task was given.
	Given time.Time
	// Begun is when the agent was given the task, or zero.
	Begun time.Time
	// Report is what the agent said once it was done, also while that is checked, or
	// stuck, or why the task stopped.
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
	// AsksLeader is set like NeedsYou, while the agent waits for an answer of its leader.
	AsksLeader bool
}

// Over reports whether the agent has nothing more to do for the task.
func (t Task) Over() bool { return t.State == TaskDone || t.State == TaskStopped }

// worked reports whether an agent was handed the task, or one that it took the place of.
func (t Task) worked() bool {
	return !t.Begun.IsZero() || t.Past.Times > 0 && !t.Past.NeverBegan
}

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

// Status is State for people, or "needs you", "quiet", "asks leader" or "retrying".
func (t Task) Status() string {
	switch {
	case t.NeedsYou:
		return "needs you"
	case t.Quiet:
		return "quiet"
	case t.AsksLeader:
		return asksLeader
	case t.Retrying():
		return "retrying"
	}
	return t.State.String()
}

// ErrTaskDropped ends a wait for a task that is no more.
var ErrTaskDropped = errors.New("the task was dropped")
