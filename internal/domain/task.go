package domain

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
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
	// CommandArgs is Command with its program found.
	Command, CommandArgs []string
	Worktree             string
	// Dir is the folder that the agent works in, or "" if that is not known.
	Dir string
	// Sandbox is set if the task's check and its reviewer have to run in a sandbox: its job
	// is in one, or it was given from one or to an agent in one. Inside is set if it was
	// given from inside one, and is then not among the tasks that floe keeps for the user.
	Sandbox, Inside bool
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
	TurnFailure heard.Text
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
	// Recovery is how far floe is in bringing the task back after a restart, AgentSeen whether
	// an agent showed in its window since, before floe did anything for it, AgentStarted when
	// it had a new agent for that, and Revivals how often it was brought back since it last
	// got further: since a turn of its agent went well or that said something of the task.
	Recovery     Recovery
	AgentSeen    bool
	AgentStarted time.Time
	Revivals     int
	// Since is when the task came to its State.
	Since time.Time
	// Given is when the task was given.
	Given time.Time
	// Begun is when the agent was given the task, or zero.
	Begun time.Time
	// Report is what the agent said once it was done, also while that is checked, or
	// stuck, or why the task stopped.
	Report heard.Text
	// Reminded is set once the agent was told that the task is still open.
	Reminded bool
	// Heard is set once the job's leader knows of its State.
	Heard bool
	// NeedsYou is set while the task's agent waits for an answer. It is worked out
	// for whoever lists tasks, and not kept.
	NeedsYou bool
	// Queued is set like NeedsYou, while the task is TaskChecking and its check waits for
	// others to end.
	Queued bool
	// Quiet is set like NeedsYou, while floe cannot tell whether the agent is done or
	// waits for an answer.
	Quiet bool
	// AsksLeader is set like NeedsYou, while the agent waits for an answer of its leader.
	AsksLeader bool
}

// Over reports whether the agent has nothing more to do for the task.
func (t Task) Over() bool { return t.State == TaskDone || t.State == TaskStopped }

// Ended reports whether whoever waits for the task, or gave it, should hear of it.
func (t Task) Ended() bool { return t.Over() || t.State == TaskStuck }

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

// Status is Progress, or "needs you", "quiet", "asks leader" or "retrying".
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
	return t.Progress()
}

// checkQueued is what a task or job is while its check waits for others to end.
const checkQueued = "check queued"

// Progress is State for people, or "check queued".
func (t Task) Progress() string {
	if t.Queued {
		return checkQueued
	}
	return t.State.String()
}

// ErrTaskDropped ends a wait for a task that is no more.
var ErrTaskDropped = errors.New("the task was dropped")

func (t *Task) to(state TaskState, report heard.Text, now time.Time) {
	t.State, t.Report, t.Since, t.Tip = state, report, now, ""
	t.Heard, t.Reminded, t.Untold, t.CheckID, t.Scoping, t.Checked, t.RetryAt = false, false, false, 0, false, false, time.Time{}
	t.Round, t.Committed, t.Failing, t.Pending, t.ReviewBegan = ReviewRound{}, false, false, CheckFailure{}, time.Time{}
	t.Recovery, t.AgentSeen, t.AgentStarted = NoRecovery, false, time.Time{}
}

// keepFrom has a task that takes the place of old still be the one that a job file has.
// stays is set if its agent goes on in the folder of old.
func (t *Task) keepFrom(old Task, stays bool) {
	t.Check, t.Retry = old.Check, old.Retry
	t.Review, t.ReviewArgs = old.Review, old.ReviewArgs
	if filed := cmp.Or(old.Filed, old.Prompt); filed != t.Prompt {
		t.Filed = filed
	}
	if len(t.After) == 0 {
		t.After = old.After
	}
	// Whoever gets it may change what it might, and no more.
	t.Touches = old.Touches
	if stays {
		t.Command, t.CommandArgs, t.Worktree, t.Dir = old.Command, old.CommandArgs, old.Worktree, old.Dir
		// It goes on where old left off, so what both changed counts.
		t.Base, t.First = old.Base, old.First
	}
}

// restore takes up a task of an earlier run, in the state that it had.
func (t *Task) restore(out outside, now time.Time) {
	switch t.State {
	case TaskWaiting, TaskWorking, TaskStuck:
		t.cutOff()
	}
	t.lookAgain(out, now)
	if t.Agent.Pane == 0 && t.Recovery == CutOff {
		why := "floe was restarted, and its agent's window did not come back"
		if said, ok := t.Report.Within(heard.Nowhere); ok && t.State == TaskStuck {
			why += ". It was stuck: " + said
		}
		t.stop(why, now)
	}
}

// lookAgain has a task of another server that was looked at, checked or reviewed there be so
// from the start, so that how far that was need not be passed on. The windows and
// checkouts of its reviewers are gone by now.
func (t *Task) lookAgain(out outside, now time.Time) {
	if t.Awaiting() {
		since := t.Since
		t.State, t.Round, t.Failing, t.Pending = TaskChecking, ReviewRound{}, false, CheckFailure{}
		if t.Scoping, t.Checked = t.scoped(out), false; !t.Scoping && t.Check == "" {
			t.passed(out, now)
			t.Since = since
		} else {
			t.CheckID = out.newCheck()
		}
	}
	t.noFinder()
	t.Reviews.settled()
}

// begin says that the agent was handed the task.
func (t *Task) begin(now time.Time) {
	t.to(TaskWorking, heard.Text{}, now)
	t.Begun, t.Revivals = now, 0
}

// stop ends the task without its agent having said that it is done.
func (t *Task) stop(why string, now time.Time) {
	if t.Over() {
		return
	}
	switch {
	case t.FailedTurns > 0:
		why = sentence(why) + "Before that, " + t.tried(turnFailed(t.TurnFailure))
	case t.Failure.Failed():
		why = sentence(why) + "Before that, " + t.tried(t.Failure.said())
	}
	cut := t.Recovery == CutOff || t.Recovery == AgentAnew
	t.to(TaskStopped, heard.Outside(CleanAnswer(why)), now)
	if cut {
		t.Recovery = GivenUp
	}
}

// finish takes the word of its agent that the task is done, which what it changed and its
// check have yet to bear out if it has a scope or a check, or that it is stuck.
func (t *Task) finish(state TaskState, report heard.Text, out outside, now time.Time) {
	t.FailedTurns, t.TurnFailure, t.Revivals = 0, heard.Text{}, 0
	if scoped := t.scoped(out); state == TaskDone && (scoped || t.Check != "") {
		t.to(TaskChecking, report, now)
		t.CheckID, t.Scoping = out.newCheck(), scoped
		return
	}
	t.to(state, report, now)
	if state == TaskDone {
		t.passed(out, now)
	} else {
		t.Reviews.unsettled(func(f *Fate) { f.Stuck = true })
	}
}

// closed says that the window with pane has closed, whether the task's agent was in it or
// a reviewer.
func (t *Task) closed(pane PaneID, out outside, now time.Time) {
	t.reviewerGone(pane, out, now)
	if t.Agent.Pane == pane {
		if !t.Awaiting() {
			t.stop("its agent's window was closed", now)
		}
		t.Agent.Pane = 0
	}
}
