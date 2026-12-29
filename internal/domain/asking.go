package domain

import "slices"

// AskedFor returns the task that an answer to the agent in a pane counts for, or 0. about
// is the one that its question is about, or 0 if that is not worked out yet. A question
// of an agent whose task is stuck is about none, and still counts for that.
func (js *Jobs) AskedFor(pane PaneID, about TaskID) TaskID {
	if about != 0 {
		return about
	}
	for _, t := range js.InHand() {
		if t.Agent.Pane == pane {
			return t.ID
		}
	}
	return 0
}

// EndsWait returns the questions with which the wait of a leader for a task, or for a job
// if that is not 0, is to end. untold are those that it is to be told of now, whatever they
// are about, and all are those that are with it. One that it knows of ends only a wait for
// what it is about, as nothing comes of that until it is answered.
func EndsWait(untold, all []Asked, task TaskID, job JobID) []Asked {
	if len(untold) > 0 {
		return untold
	}
	return slices.DeleteFunc(slices.Clone(all), func(a Asked) bool {
		return a.Task.ID != task && a.Task.Job != job
	})
}
