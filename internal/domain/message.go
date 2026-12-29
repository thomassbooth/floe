package domain

import "time"

// Message is what floe types into an agent for a job, because of an Action.
type Message struct {
	Kind ActionKind
	Pane PaneID
	Text string
	// task is as it was when the message was written.
	task Task
}

// NotSaid is why an agent was not typed a Message, as far as that matters to its job.
type NotSaid int

const (
	// NotNow is for any reason that may pass, or that shows by itself.
	NotNow NotSaid = iota
	// NotThere is that no agent runs in the window.
	NotThere
	// NotTheSame is that another agent, or another conversation, took its place.
	NotTheSame
)

// Message writes what an action has floe type about a task. ok is false if the task is gone
// or the action types nothing about one.
func (js *Jobs) Message(s Action) (m Message, ok bool) {
	t, ok := js.Task(s.Task)
	if !ok {
		return Message{}, false
	}
	m = Message{Kind: s.Kind, Pane: t.Agent.Pane, task: t}
	switch s.Kind {
	case ActHand, ActHandAgain:
		m.Text = js.Brief(t)
	case ActRemind:
		m.Text = js.Reminder(t)
	case ActSetback:
		m.Text = js.Setback(t)
	case ActGoOn:
		m.Text = js.Resumption(t)
	case ActCarryOn:
		m.Text = t.carryOn()
	case ActBriefReviewer:
		m.Pane, m.Text = t.Round.Reviewer.Pane, js.ReviewBrief(t)
	case ActNoteReviewer:
		m.Pane, m.Text = t.Round.Reviewer.Pane, js.ReviewNote(t)
	case ActRemindReviewer:
		m.Pane, m.Text = t.Round.Reviewer.Pane, js.ReviewReminder(t)
	default:
		return Message{}, false
	}
	return m, true
}

// Stands reports whether there is still reason to type a message, as nothing has become of
// its task since and its job is not paused. A task that waits for its turn can also have
// changed, and is as well done by an agent that took the place of the first.
func (js *Jobs) Stands(m Message) bool {
	was := m.task
	if js.Paused(was) {
		return false
	}
	if m.Kind == ActHand {
		next, ok := js.Next(m.Pane)
		return ok && next.ID == was.ID && js.Brief(next) == m.Text
	}
	now, ok := js.Task(was.ID)
	if !ok || now.State != was.State {
		return false
	}
	switch m.Kind {
	case ActBriefReviewer, ActNoteReviewer, ActRemindReviewer:
		a, b := now.Round, was.Round
		return a.Phase == ReviewReading && a.Reviewer.Pane == b.Reviewer.Pane && a.Told == b.Told &&
			a.Unheard == b.Unheard && a.Reminded == b.Reminded
	}
	return now.Recovery == was.Recovery && now.Tries == was.Tries && now.RetryAt.Equal(was.RetryAt) &&
		now.Untold == was.Untold && now.Reminded == was.Reminded
}

// Said says that the agent was typed a message.
func (js *Jobs) Said(m Message, now time.Time) {
	switch id := m.task.ID; m.Kind {
	case ActHand:
		js.Begin(id, now)
	case ActRemind:
		js.Remind(id)
	case ActSetback:
		js.ToldFailure(m.task)
	case ActGoOn:
		js.Retried(id)
		if m.task.Untold {
			js.ToldFailure(m.task)
		}
	case ActCarryOn, ActHandAgain:
		js.told(m)
	case ActBriefReviewer, ActNoteReviewer:
		js.ReviewerTold(id, m.task.Round)
	case ActRemindReviewer:
		js.ReviewerReminded(id)
	}
}

// Unsaid takes why the agent was not typed a message, and returns what is to be done
// about its task for that, which is nothing while its job is paused.
func (js *Jobs) Unsaid(m Message, why NotSaid) []Action {
	if js.Paused(m.task) {
		return nil
	}
	switch m.Kind {
	case ActHand:
		// One that floe has just started can be out of front for a moment, and has a time to show.
		if why == NotThere && m.task.Recovery != AgentAnew {
			return []Action{m.task.stopping(noAgent)}
		}
	case ActRemind, ActSetback, ActGoOn:
		if why == NotTheSame && js.Stands(m) {
			return []Action{m.task.stopping(otherAgent)}
		}
	}
	return nil
}

// Reported says that whoever asks from a pane is shown what came of a task. Its leader has
// heard of it then, which is all that changes: it reports whether that is so and is new.
func (js *Jobs) Reported(t Task, to PaneID) bool {
	if !t.Ended() || t.Heard || to == 0 || to != js.Leader(t).Pane {
		return false
	}
	js.Hear(t.ID, t.Since)
	return true
}

// ReportedAll is Reported for a job that has ended, with what came of all its tasks. Its
// leader is told of the job then too.
func (js *Jobs) ReportedAll(j Job, to PaneID) bool {
	if to == 0 || to != j.Leader.Pane {
		return false
	}
	for _, t := range j.Tasks {
		js.Reported(t, to)
	}
	js.Tell(j)
	return true
}

// HeardOf says that the leader of these tasks and jobs was told of them.
func (js *Jobs) HeardOf(tasks []Task, jobs []Job) {
	for _, t := range tasks {
		js.Hear(t.ID, t.Since)
	}
	for _, j := range jobs {
		js.Tell(j)
	}
}
