package domain

import (
	"fmt"
	"time"
)

// JobState is whether a job goes on by itself. How far it is follows from its tasks, and
// is not kept.
type JobState int

const (
	// JobRunning is one that hands out, checks and reviews its tasks.
	JobRunning JobState = iota
	// JobPaused is one that decides nothing. What its agents say is kept all the same.
	JobPaused
)

// Paused reports whether the job is, which can also be one that is over since.
func (j Job) Paused() bool { return j.State == JobPaused }

// PausedHelp says what floe does not do for a paused job, and how to have it go on.
func (j Job) PausedHelp() string {
	return "floe hands out, checks and reviews nothing until floe job resume " + shellQuote(j.Title())
}

// PauseJob has a job decide nothing until ResumeJob. Only those who may change it can.
func (js *Jobs) PauseJob(name string, from Party, now time.Time) (Job, error) {
	j, err := js.toSwitch(name, from, "pause")
	switch {
	case err != nil:
		return Job{}, err
	case j.Paused():
		return Job{}, fmt.Errorf("the job %q is paused already", name)
	case j.Over():
		return Job{}, fmt.Errorf("the job %q is over, so there is nothing to pause", name)
	}
	why := "paused by its leader"
	if from.IsUser() {
		why = "paused by you"
	}
	j.pause(why, js, now)
	return j.copy(), nil
}

// ResumeJob has a paused job go on. What there is to do then follows from how its tasks are.
func (js *Jobs) ResumeJob(name string, from Party, now time.Time) (Job, error) {
	j, err := js.toSwitch(name, from, "resume")
	switch {
	case err != nil:
		return Job{}, err
	case !j.Paused():
		return Job{}, fmt.Errorf("the job %q is not paused", name)
	}
	j.resume(now)
	return j.copy(), nil
}

// toSwitch finds the job that from wants to pause or resume, as what says, if it may.
func (js *Jobs) toSwitch(name string, from Party, what string) (*Job, error) {
	found, err := js.FindJob(name, from.Pane)
	if err != nil {
		return nil, err
	}
	if !found.changeableBy(from) {
		return nil, fmt.Errorf("an agent that does not lead the job %q cannot %s it: only its leader or the user can change it", name, what)
	}
	if err := js.ambiguous(found, name, from); err != nil {
		return nil, err
	}
	return js.job(found.ID), nil
}

func (j *Job) pause(why string, out outside, now time.Time) {
	j.State, j.Why, j.Since = JobPaused, why, now
	// What runs is ended, and runs anew later under another number: what comes of a run
	// that floe ended says nothing.
	for i := range j.Tasks {
		if t := &j.Tasks[i]; t.Awaiting() && t.CheckID != 0 {
			t.CheckID = out.newCheck()
		}
	}
	if at := j.running(); at >= 0 {
		j.setCriterion(at, CheckDue, CheckFailure{})
		j.CheckID = 0
	}
}

func (j *Job) resume(now time.Time) {
	// The time that a review has does not run while its job is paused.
	later := func(at *time.Time) {
		if !at.IsZero() {
			*at = at.Add(max(now.Sub(j.Since), 0))
		}
	}
	for i := range j.Tasks {
		later(&j.Tasks[i].ReviewBegan)
		later(&j.Tasks[i].Round.Since)
		// Whoever has it go on wants it tried again.
		j.Tasks[i].Revivals = 0
	}
	j.State, j.Why, j.Since = JobRunning, "", now
}

// Paused reports whether the job of a task is.
func (js *Jobs) Paused(t Task) bool { return js.jobOf(t).Paused() }

// ToTell reports whether all of these may still be told to their leader, as none of their
// jobs was paused since.
func (js *Jobs) ToTell(tasks []Task, jobs []Job) bool {
	for _, t := range tasks {
		if js.Paused(t) {
			return false
		}
	}
	for _, j := range jobs {
		if now := js.job(j.ID); now != nil && now.Paused() {
			return false
		}
	}
	return true
}
