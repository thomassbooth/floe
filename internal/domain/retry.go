package domain

import (
	"time"

	"github.com/thomassbooth/floe/internal/heard"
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
	Why  heard.Text
	Kind FailureKind
	// Resets is when the limit of one that is FailureLimited is lifted, or zero if unknown.
	Resets time.Time
	// At is when it failed.
	At time.Time
	// Counted is set if it took one of the tries already.
	Counted bool
}

func (f TurnFailure) why() heard.Text {
	if !f.Why.Any() {
		return heard.Outside("it did not say why")
	}
	return f.Why
}

// turnFailed ends up in what other agents are told of the task.
func turnFailed(why heard.Text) string {
	return "its turn failed: " + why.Or(heard.Nowhere, "floe does not pass on why, as it runs in a sandbox")
}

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

// turnFailed says that the turn of the agent at work on a task of the job failed. The task
// waits for its RetryAt if that is known to help and Retry allows it, and otherwise stops.
// One whose job has no name always stops.
func (j *Job) turnFailed(t *Task, f TurnFailure, roll float64, now time.Time) {
	if t.State != TaskWorking {
		return
	}
	if j.Name == "" {
		t.stop(turnFailed(f.why()), now)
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
	t.to(TaskStopped, heard.Outside(CleanAnswer(why)), now)
}

// callOffRetry has floe not ask the agent to go on, as someone has.
func (t *Task) callOffRetry() {
	if t.Retrying() {
		t.RetryAt = time.Time{}
		t.Tries--
	}
}

// turnWentWell says that a turn of the agent at work on the task ended without failing,
// and reports whether that is news.
func (t *Task) turnWentWell() bool {
	if t.FailedTurns == 0 && t.Revivals == 0 {
		return false
	}
	t.FailedTurns, t.TurnFailure, t.Revivals = 0, heard.Text{}, 0
	return true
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
