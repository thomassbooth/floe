package domain

import (
	"slices"
	"time"
)

const (
	// TaskGrace is how long an agent has to say that its task is done once it rests, or
	// to come back, before floe acts on it. It is counted from what floe typed too, so
	// it must be no shorter than the time to start on that.
	TaskGrace = 10 * time.Second
	// InterruptedGrace is longer, as whoever interrupts an agent most often has
	// something to tell it.
	InterruptedGrace = 2 * time.Minute
	// reviewerGrace is how long the program in a reviewer's window has to show as an agent.
	reviewerGrace = InterruptedGrace
	// maxRetryLook is how late floe can be at most in asking an agent to go on after the
	// machine slept.
	maxRetryLook = time.Minute
)

const (
	noAgent       = "no agent is running in its window"
	otherAgent    = "another agent or conversation took the place of its own"
	unsentText    = "text that nobody sent is in its agent's window, so floe typed nothing there"
	silentAgent   = "its agent came to rest without saying that it is done"
	wasStopped    = "it was interrupted"
	agentExited   = "its agent exited"
	noReviewer    = "no agent showed in its reviewer's window"
	reviewerLate  = "its reviewer did not end within "
	reviewerFails = "its reviewer's turn failed"
	reviewerQuiet = "its reviewer came to rest without a word on the task"
)

// AgentView is what a job knows of how an agent gets on, as it is at one moment.
type AgentView struct {
	// Closed is set if its window is no more. Nothing else is known of it then.
	Closed bool
	// State is AgentNone while no agent shows, since AbsentSince, and Exited is set if it
	// is certain that none runs.
	State       AgentState
	AbsentSince time.Time
	Exited      bool
	// Since is when it came to its State, and TypedAt when floe last typed something for
	// it, or zero.
	Since, TypedAt time.Time
	// Typing is set while floe has something to type that the agent cannot take yet.
	Typing bool
	// Open is set if nothing but time keeps floe from typing, which it may from OpenFrom
	// on. Drafted is set if text that nobody sent would be sent along.
	Open     bool
	OpenFrom time.Time
	Drafted  bool
	// Waits is set if it rests only until something that it left running ends.
	Waits bool
	// Rested is set if it has come to rest since its task was stuck.
	Rested bool
	// Return is what became of the conversation that it had before floe was restarted.
	Return Return
	Turn   TurnView
}

// TurnView is what is known of the last turn of an agent.
type TurnView struct {
	// Heeds is set if it is a later turn than the one before floe last typed. What an
	// earlier turn came to says nothing of what floe typed.
	Heeds bool
	// Failed and Interrupted are how it ended, and Failure is how it failed. That is
	// Counted if the task has been told of this very turn.
	Failed, Interrupted bool
	Failure             TurnFailure
	// SinceFailure is what the agent has done since the turn of it that the task was last
	// told had failed.
	SinceFailure SinceFailure
}

// SinceFailure is what an agent has done since a turn of its failed.
type SinceFailure int

const (
	// StillFailed is nothing: that is its last turn.
	StillFailed SinceFailure = iota
	// WentOnAlone is for one that began another turn by itself.
	WentOnAlone
	// WentOnAsked is for one that went on after someone wrote to it.
	WentOnAsked
	// Replaced is for another agent, or another conversation, in its place.
	Replaced
)

// Role is what an agent is to a job, by which the job decides about it.
type Role int

const (
	// Worker is at work on a task.
	Worker Role = iota
	// StuckWorker has said that it cannot go on with a task.
	StuckWorker
	// WaitingReviewer found something before in a task that is to be reviewed again. The
	// Pane is 0 if none did.
	WaitingReviewer
	// Reviewer reviews a task.
	Reviewer
	// NextWorker is to be handed its next task.
	NextWorker
	// Leader has something to hear of its jobs or their tasks.
	Leader
	// LostLeader led jobs before a restart, and has yet to show since.
	LostLeader
)

// Matter is an agent that something may have to be decided about, and the task that it is
// about. That is 0 for a NextWorker, a Leader and a LostLeader.
type Matter struct {
	Role Role
	Pane PaneID
	Task TaskID
}

// ActionKind is what an Action is.
type ActionKind int

const (
	// ActLook is to look again At a time, if nothing happens before.
	ActLook ActionKind = iota
	// ActHand is to type a task into its agent, and ActRemind that it is still open.
	ActHand
	ActRemind
	// ActSetback is to type how the task's check failed, and ActGoOn that the agent is
	// to go on after a turn that failed.
	ActSetback
	ActGoOn
	// ActTell is to tell the leader in Pane what there is to hear.
	ActTell
	// ActStop is to end the task, and says Why.
	ActStop
	// ActTurnFailed is to count the turn that failed as Failure says, and ActWentWell to
	// forget those that did, as one went well.
	ActTurnFailed
	ActWentWell
	// ActWentOn is that the agent needs no asking to go on any more, and ActCallOff that
	// this is someone's doing, so that the try does not count.
	ActWentOn
	ActCallOff
	// ActResume is that a stuck task is at work again.
	ActResume
	// ActOpenReviewer is to open the window of a reviewer, and ActKeepReviewer to have
	// the one that waits review again.
	ActOpenReviewer
	ActKeepReviewer
	// ActBriefReviewer is to type what there is to review, ActNoteReviewer that its last
	// finding did not count, and ActRemindReviewer that it has yet to end.
	ActBriefReviewer
	ActNoteReviewer
	ActRemindReviewer
	// ActLoseReviewer is that nothing is to come of the reviewer, and says Why. With Again
	// another can take its place.
	ActLoseReviewer
	// ActAgentBack is that the agent of a task that a restart cut off is back in its
	// conversation, and ActCarryOn to type that it is to go on.
	ActAgentBack
	ActCarryOn
	// ActStartAgent is to start the agent of such a task again in its window, ActTakeAnew
	// that another agent there is to have the task, and ActHandAgain to type it into either.
	ActStartAgent
	ActTakeAnew
	ActHandAgain
	// ActAgentSeen is that an agent shows in Pane again, which has yet to begin its task.
	ActAgentSeen
	// ActPause is to pause the job of the task, and says Why.
	ActPause
	// ActLeaderBack is that an agent shows in the window of a leader again, in Pane, and
	// ActLoseLeader that none will.
	ActLeaderBack
	ActLoseLeader
)

// Action is one thing that a job wants done. It does nothing itself: whoever carries it out
// tells the job what came of it.
type Action struct {
	Kind    ActionKind
	Task    TaskID
	Pane    PaneID
	At      time.Time
	Why     string
	Again   bool
	Failure TurnFailure
}

// AtWork returns the agents that are at work on tasks, or stuck with one, by the age of the
// tasks. Here, as in InReview and ToSpeakTo, those of a paused job are left out.
func (js *Jobs) AtWork() []Matter {
	var out []Matter
	for _, o := range js.running() {
		switch t := o.task; t.State {
		case TaskWorking:
			out = append(out, Matter{Role: Worker, Pane: t.Agent.Pane, Task: t.ID})
		case TaskStuck:
			out = append(out, Matter{Role: StuckWorker, Pane: t.Agent.Pane, Task: t.ID})
		}
	}
	return out
}

// InReview returns the agents that review tasks, or are to.
func (js *Jobs) InReview() []Matter {
	var out []Matter
	for _, o := range js.running() {
		t := o.task
		if t.State != TaskReviewing {
			continue
		}
		switch t.Round.Phase {
		case ReviewOpening:
			out = append(out, Matter{Role: WaitingReviewer, Pane: t.Finder.Pane, Task: t.ID})
		case ReviewReading:
			out = append(out, Matter{Role: Reviewer, Pane: t.Round.Reviewer.Pane, Task: t.ID})
		}
	}
	return out
}

// ToSpeakTo returns the agents that there may be something new for: a task, or for a leader
// what came of one, or of a job, or a question, which asked says. One agent can be both, and
// gets first what is about the older task.
func (js *Jobs) ToSpeakTo(asked func(leader PaneID) bool) []Matter {
	var out []Matter
	tell := func(pane PaneID) {
		if m := (Matter{Role: Leader, Pane: pane}); pane != 0 && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	for _, o := range js.running() {
		t := o.task
		if o.job.newsOf(*t) {
			tell(o.job.Leader.Pane)
		}
		if pane := t.Agent.Pane; pane != 0 && t.State == TaskWaiting {
			out = append(out, Matter{Role: NextWorker, Pane: pane})
		}
	}
	for _, j := range js.jobs {
		if !j.Paused() && (j.untold() || len(j.recovered()) > 0 || asked(j.Leader.Pane)) {
			tell(j.Leader.Pane)
		}
	}
	return out
}

// Decide says what is to be done about an agent, given how it gets on. It goes by what is
// true now and changes nothing, so once all of it is done there is nothing more to do
// until something happens or the time comes to look again.
func (js *Jobs) Decide(m Matter, a AgentView, now time.Time) []Action {
	if a.Closed && m.Role != WaitingReviewer {
		return nil
	}
	switch m.Role {
	case Leader:
		return a.reached(now, Action{Kind: ActTell, Pane: m.Pane})
	case LostLeader:
		return js.seekLeader(m.Pane, a, now)
	case NextWorker:
		var acts []Action
		if a.State != AgentNone && js.unseen(m.Pane) {
			acts = append(acts, Action{Kind: ActAgentSeen, Pane: m.Pane})
		}
		if t, ok := js.Next(m.Pane); ok {
			acts = append(acts, t.hand(a, js.restored, js.jobOf(t).Since, now)...)
		}
		return acts
	}
	t, ok := js.Task(m.Task)
	switch {
	case !ok:
	case m.Role == Worker && t.State == TaskWorking:
		return t.mind(a, js.restored, js.jobOf(t).Since, now)
	case m.Role == StuckWorker && t.State == TaskStuck:
		return t.watchHelp(a)
	case t.State != TaskReviewing:
	case m.Role == WaitingReviewer && t.Round.Phase == ReviewOpening:
		return t.openReview(a)
	case m.Role == Reviewer && t.Round.Phase == ReviewReading:
		return t.mindReviewer(a, now)
	}
	return nil
}

func latest(times ...time.Time) time.Time { return slices.MaxFunc(times, time.Time.Compare) }

func look(at time.Time) []Action { return []Action{{Kind: ActLook, At: at}} }

// reached is what floe has to say to an agent, if it may type that now.
func (a AgentView) reached(now time.Time, says Action) []Action {
	switch {
	case !a.Open:
		return nil
	case now.Before(a.OpenFrom):
		return look(a.OpenFrom)
	}
	return []Action{says}
}

func (t Task) stopping(why string) Action { return Action{Kind: ActStop, Task: t.ID, Why: why} }

// say is reached for what is about the task that the agent works on. The task stops if text
// that nobody sent is still there by then, as floe would send that along.
func (t Task) say(kind ActionKind, a AgentView, now time.Time) []Action {
	if a.Drafted {
		return a.reached(now, t.stopping(unsentText))
	}
	return a.reached(now, Action{Kind: kind, Task: t.ID})
}

func (t Task) hand(a AgentView, restored, resumed, now time.Time) []Action {
	switch {
	case a.State != AgentNone:
		return a.reached(now, Action{Kind: ActHand, Task: t.ID})
	case t.Recovery.open():
		return t.recoverAgent(a, restored, resumed, now)
	case a.Exited:
		return []Action{t.stopping(noAgent)}
	}
	return nil
}

// mind follows the agent that works on the task. restored is when floe took its jobs over
// from an earlier run, and resumed when the task's job last went on, or zero: what its agent
// did not do while that was paused is not held against it.
func (t Task) mind(a AgentView, restored, resumed, now time.Time) []Action {
	// Once its agent was back, it can go as at any other time.
	if t.Recovery.open() && (t.Recovery != AgentBack || a.State != AgentNone) {
		return t.recover(a, restored, resumed, now)
	}
	if a.State == AgentNone {
		// A new conversation can take an agent away for a moment.
		at := latest(a.AbsentSince, resumed).Add(TaskGrace)
		// After a restart its conversation has yet to be brought back.
		at = latest(at, restored.Add(InterruptedGrace))
		if now.Before(at) {
			return look(at)
		}
		return []Action{t.stopping(agentExited)}
	}
	var acts []Action
	if t.Retrying() {
		switch a.Turn.SinceFailure {
		case StillFailed:
			return t.goOn(a, now)
		case Replaced:
			return []Action{t.stopping(otherAgent)}
		case WentOnAsked:
			acts = append(acts, Action{Kind: ActCallOff, Task: t.ID})
		case WentOnAlone:
			// That it began by itself is no help if it goes on failing.
			acts = append(acts, Action{Kind: ActWentOn, Task: t.ID})
		}
	}
	if a.State != AgentIdle || a.Typing {
		return acts
	}
	return append(acts, t.mindRest(a, resumed, now)...)
}

// mindRest is for an agent that has come to rest with the task open.
func (t Task) mindRest(a AgentView, resumed, now time.Time) []Action {
	var acts []Action
	turn := a.Turn
	interrupted := turn.Heeds && turn.Interrupted
	passes := turn.Failure.Kind == FailurePassing || turn.Failure.Kind == FailureLimited
	switch {
	// One that said it was done and then failed is told that its check failed, unless it
	// has to wait before it can take that in.
	case turn.Failed && turn.Heeds && (t.Untold && passes || !t.Untold && !turn.Failure.Counted):
		return []Action{{Kind: ActTurnFailed, Task: t.ID, Failure: turn.Failure}}
	case !turn.Failed && !interrupted && (t.FailedTurns > 0 || turn.Heeds && t.Revivals > 0):
		acts = append(acts, Action{Kind: ActWentWell, Task: t.ID})
	}
	if t.Untold {
		// It rests as it took the task to be done.
		return append(acts, t.say(ActSetback, a, now)...)
	}
	since, grace := latest(a.Since, a.TypedAt, resumed), TaskGrace
	if interrupted {
		grace = InterruptedGrace
	}
	at := since.Add(grace)
	switch {
	case now.Before(at):
		return append(acts, look(at)...)
	case interrupted:
		return append(acts, t.stopping(wasStopped))
	case t.Reminded && a.Waits:
		// It knows that the task is open, and its next turn shows when it is back.
		return acts
	case t.Reminded:
		return append(acts, t.stopping(silentAgent))
	}
	return append(acts, t.say(ActRemind, a, now)...)
}

// goOn asks an agent whose turn failed to go on, once it is time.
func (t Task) goOn(a AgentView, now time.Time) []Action {
	if now.Round(0).Before(t.RetryAt) {
		return look(t.retryLook(now))
	}
	return t.say(ActGoOn, a, now)
}

// retryLook is when to look whether it is time to try the task again: every so often, as a
// timer stands still while the machine sleeps.
func (t Task) retryLook(now time.Time) time.Time {
	return now.Add(min(t.RetryAt.Sub(now.Round(0)), maxRetryLook))
}

// watchHelp takes a stuck task up again once its agent, having come to rest, works again.
func (t Task) watchHelp(a AgentView) []Action {
	if t.Recovery == CutOff && a.Return != Returned {
		return nil // what another agent in its window does is not about the task
	}
	// While floe is about to type, that can be the next task.
	if a.State == AgentWorking && a.Rested && !a.Typing {
		return []Action{{Kind: ActResume, Task: t.ID}}
	}
	return nil
}

// openReview has the reviewer whose finding counted before review the task again, if it is
// still there, and else another.
func (t Task) openReview(a AgentView) []Action {
	kind := ActOpenReviewer
	if !a.Closed && a.State != AgentNone {
		kind = ActKeepReviewer
	}
	return []Action{{Kind: kind, Task: t.ID}}
}

// NotOpened takes why the window of a task's reviewer could not be opened, and returns
// what is to be done about that. noRoom is set if there is none only until someone looks
// at the session, for which the task does not wait for good.
func (js *Jobs) NotOpened(id TaskID, noRoom bool, why string, now time.Time) []Action {
	t, ok := js.Task(id)
	switch {
	case !ok:
		return nil
	case !noRoom:
		why = "floe could not open a window for its reviewer: " + why
	case now.Before(t.ReviewerDue()):
		return look(t.ReviewerDue())
	default:
		why = "floe could not open a window for its reviewer, as nobody had shown its session within " + Took(ReviewerOpenGrace) + " of when its review began"
	}
	return []Action{t.losing(why, false)}
}

func (t Task) losing(why string, again bool) Action {
	return Action{Kind: ActLoseReviewer, Task: t.ID, Why: why, Again: again}
}

// mindReviewer follows the agent that reviews the task: it is told what to review once it
// reads keys, and what it has yet to hear once it rests. One that rests again without a
// word, whose turn failed or that had all the time there is, is given up.
func (t Task) mindReviewer(a AgentView, now time.Time) []Action {
	if t.ReviewOverdue(now) {
		return []Action{t.losing(reviewerLate+Took(MaxReviewTime), false)}
	}
	return append(look(t.ReviewEnds()), t.followReviewer(a, now)...)
}

func (t Task) followReviewer(a AgentView, now time.Time) []Action {
	if a.State == AgentNone {
		if at := t.Round.Since.Add(reviewerGrace); now.Before(at) {
			return look(at)
		}
		return []Action{t.losing(noReviewer, false)}
	}
	if !t.Round.Told {
		return a.reached(now, Action{Kind: ActBriefReviewer, Task: t.ID})
	}
	if a.State != AgentIdle || a.Typing {
		return nil
	}
	if a.Turn.Failed {
		return []Action{t.losing(reviewerFails, true)}
	}
	next := Action{Kind: ActRemindReviewer, Task: t.ID}
	switch {
	case t.Round.Unheard != "":
		next.Kind = ActNoteReviewer
	case t.Round.Reminded:
		next = t.losing(reviewerQuiet, true)
	}
	if at := a.Since.Add(TaskGrace); at.After(a.OpenFrom) {
		a.OpenFrom = at
	}
	return a.reached(now, next)
}
