package domain

import (
	"cmp"
	"slices"
	"time"
)

const (
	firstRetryWait = 30 * time.Second / retryHaste
	maxRetryWait   = 30 * time.Minute / retryHaste
	// limitGrace is how long after its limit resets an agent has to go on by itself, as
	// some do, before floe asks it to.
	limitGrace = 5 * time.Minute / retryHaste
	// limitSpread is over how long the agents that share a limit come back.
	limitSpread = time.Minute / retryHaste
	// maxLimitWait leaves room for limits by the week. Any later time is most likely wrong.
	maxLimitWait = 8 * 24 * time.Hour
)

// TurnFailure is how a turn failed of an agent that works on a task.
type TurnFailure struct {
	// Why is in the agent's words, or "".
	Why  string
	Kind FailureKind
	// Resets is when the limit of one that is FailureLimited is lifted, or zero if unknown.
	Resets time.Time
	// At is when it failed.
	At time.Time
	// Counted is set if it took one of the tries already.
	Counted bool
}

func (f TurnFailure) why() string { return cmp.Or(f.Why, "it did not say why") }

func turnFailed(why string) string { return "its turn failed: " + why }

// retryAt is when to go on after that many failed turns in a row. roll, from 0 to 1,
// keeps agents that failed together from all coming back at once.
func (f TurnFailure) retryAt(inARow int, roll float64) time.Time {
	wait := min(firstRetryWait<<min(inARow-1, 10), maxRetryWait)
	at := f.At.Add(wait + time.Duration(roll*float64(wait)/5))
	if f.Kind == FailureLimited {
		if reset := f.Resets.Add(limitGrace + time.Duration(roll*float64(limitSpread))); reset.After(at) {
			at = reset
		}
	}
	// By the time of day alone, as Go's own clock can stand still while the machine sleeps.
	return at.Round(0)
}

// TurnFailed says that the turn of the agent at work on a task failed. The task waits
// for its RetryAt if that is known to help and Retry allows it, and otherwise stops. One
// whose job has no name always stops.
func (js *Jobs) TurnFailed(id TaskID, f TurnFailure, roll float64, now time.Time) {
	t := js.at(id)
	if t == nil || t.State != TaskWorking {
		return
	}
	if job, _ := js.Job(t.Job); job.Name == "" {
		js.Stop(id, turnFailed(f.why()), now)
		return
	}
	again := f.Counted || t.tryAgain()
	t.FailedTurns++
	t.TurnFailure = f.why()
	why := t.tried(turnFailed(t.TurnFailure))
	switch {
	case f.Kind != FailurePassing && f.Kind != FailureLimited, !again:
	case f.Kind == FailureLimited && f.Resets.IsZero():
		why = sentence(why) + "It did not say when its limit resets, so floe cannot wait for that"
	case f.Kind == FailureLimited && f.Resets.After(now.Add(maxLimitWait)):
		why = sentence(why) + "It said that its limit resets more than 8 days from now, so floe does not wait for that"
	default:
		t.RetryAt = f.retryAt(t.FailedTurns, roll)
		return
	}
	if t.Failure.Failed() {
		why = sentence(why) + "Before that, " + t.Failure.said()
	}
	t.to(TaskStopped, CleanAnswer(why), now)
}

// CallOffRetry has floe not ask the agent of a task to go on, as someone has. That takes
// none of its tries.
func (js *Jobs) CallOffRetry(id TaskID) {
	if t := js.at(id); t != nil && t.Retrying() {
		t.RetryAt = time.Time{}
		t.Tries--
	}
}

// Retried says that the agent of a task was asked to go on, or does so by itself.
func (js *Jobs) Retried(id TaskID) {
	if t := js.at(id); t != nil {
		t.RetryAt = time.Time{}
	}
}

// TurnWentWell says that a turn of the agent at work on a task ended without failing,
// and reports whether that is news.
func (js *Jobs) TurnWentWell(id TaskID) bool {
	t := js.at(id)
	if t == nil || t.FailedTurns == 0 {
		return false
	}
	t.FailedTurns, t.TurnFailure = 0, ""
	return true
}

// Minded returns the panes whose agents are at a task of a job with a name that is not
// over. If a turn of theirs fails, that is for the job to deal with first.
func (js *Jobs) Minded() map[PaneID]bool {
	out := make(map[PaneID]bool)
	for _, t := range js.tasks {
		if t.Agent.Pane == 0 || t.State != TaskWorking && !t.Awaiting() {
			continue
		}
		if slices.ContainsFunc(js.jobs, func(j Job) bool { return j.ID == t.Job && j.Name != "" }) {
			out[t.Agent.Pane] = true
		}
	}
	return out
}

// Awaited returns the panes whose agents have said that their task is done and have yet to
// hear what came of that: TaskChecking while floe looks at what the task changed or runs
// its check, TaskReviewing while it is reviewed, and TaskWorking once floe has only to
// tell them that it is not done.
func (js *Jobs) Awaited() map[PaneID]TaskState {
	out := make(map[PaneID]TaskState)
	for _, t := range js.tasks {
		switch {
		case t.Agent.Pane == 0:
		case t.Awaiting():
			out[t.Agent.Pane] = t.State
		case t.State == TaskWorking && t.Untold && !t.Retrying() && out[t.Agent.Pane] == TaskWaiting:
			out[t.Agent.Pane] = TaskWorking
		}
	}
	return out
}

// Retrying reports whether the task waits for its RetryAt.
func (t Task) Retrying() bool { return !t.RetryAt.IsZero() }

// RetryAt is when the first of the job's tasks that wait to be tried again is, or zero.
func (j Job) RetryAt() time.Time {
	var first time.Time
	for _, t := range j.Tasks {
		if t.Retrying() && (first.IsZero() || t.RetryAt.Before(first)) {
			first = t.RetryAt
		}
	}
	return first
}

// tryAgain counts a failed try of a task, and reports whether its Retry allows another.
func (t *Task) tryAgain() bool {
	t.Tries++
	return t.Tries <= t.Retry.Max()
}

// TriesLeft is how often the task can still be tried.
func (t Task) TriesLeft() int { return max(t.Retry.Max()-t.Tries+1, 0) }
