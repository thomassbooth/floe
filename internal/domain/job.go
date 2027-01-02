package domain

import (
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

const (
	maxTaskName = 40
	// maxTasks bounds what is kept of tasks that are over.
	maxTasks = 200
)

// Party is an agent's window that has to do with a job. The zero Party is the
// user.
type Party struct {
	// Pane is 0 once the window has closed.
	Pane PaneID
	// Name, Session and Window are what the window was last called.
	Name    heard.Text
	Session string
	Window  WindowID
	// Left is the sandbox that its window was opened in, once that has closed, or 0 for none
	// or if nobody knows.
	Left heard.Sandbox
}

// IsUser reports whether it is no agent.
func (p Party) IsUser() bool { return p == Party{} }

// unnamed stands in what floe keeps of a job for anything from a sandbox, as agents show that
// to others.
const unnamed = "(from inside a sandbox)"

// known is the name by which agents may hear of it: its window's, unless that is from a sandbox.
func (p Party) known() string { return p.called(heard.Nowhere) }

// Target names the window for the CLI, as WindowInfo.Target does, or is "" once
// it has closed.
func (p Party) Target() string {
	if p.Pane == 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d", p.Session, p.Window)
}

// JobID numbers jobs in the order they were begun, for as long as they are kept.
type JobID int

// Job is a goal and the tasks that lead to it, each for one agent.
type Job struct {
	ID JobID
	// Name is empty for a job that began with a task someone gave: see Title.
	Name string
	// Goal is what the tasks are to achieve together, or "" if nobody said.
	Goal string
	// Leader is the agent that hears what comes of the tasks. It is zero for a job
	// without one, of which the user hears. The job outlives the leader's window.
	Leader Party
	// State is whether it goes on by itself, Why the reason while it is paused, and Since
	// when it was last paused or resumed, or zero.
	State JobState
	Why   string
	Since time.Time
	// Recovering is set from a restart until the leader knows what floe did with the tasks
	// that it cut off, and LeaderCut until an agent shows in the leader's window again.
	Recovering, LeaderCut bool
	// Criteria are what has to hold once all tasks are done, for the job to be done. They
	// are never changed in place, as copies of a job share them.
	Criteria []Criterion
	// CheckID is the last run of a check of Criteria.
	CheckID CheckID
	// Frozen are globs for what none of its tasks may change in its worktree. They are
	// never changed in place either.
	Frozen []string
	// Decisions are what was settled before the work, which each of its agents is told.
	// They are never changed in place either.
	Decisions []string
	// Authors says who last set Criteria, Frozen and Decisions.
	Authors Authors
	// Bases are the commits that the work began from in the worktrees of tasks which
	// were dropped, so that what is frozen still holds for a task that comes to one.
	// They are never changed in place either.
	Bases []TreeBase
	// Answers are the questions of its tasks' agents that another agent answered, oldest
	// first, and AnswersLost is how many older ones are no longer kept. They are never
	// changed in place either.
	Answers     []Answered
	AnswersLost int
	// Dropped are the tasks of it that were dropped, oldest first, and DroppedLost how
	// many older ones are no longer kept.
	Dropped     []Dropped
	DroppedLost int
	// Dir is the folder that a job with a name was begun in, or "".
	Dir string
	// Sandbox is set for a job that is in a sandbox: its agents, its checks and its reviewers
	// run there. It is kept here and never read from the job's file again, which the sandbox
	// can write, and nothing unsets it.
	Sandbox bool
	// Told is set once the leader knows that all tasks of a job with a name are done, and
	// what came of its check.
	Told bool
	// Begun is when a job with a name began, or zero for one that floe counts nothing of:
	// see Cost.
	Begun time.Time
	// Planned is how many tasks it began with: those of the file that first began it, or
	// of its leader's first plan. It is 0 until it has any.
	Planned int
	// Crew are the agents that it opened or took in, each once, also those whose windows
	// have closed and whose tasks were dropped. They are never changed in place either.
	Crew []Party
	// Regiven is how often one of its tasks was given again under its name, as Task.Past
	// counts it for each, and is kept when such a task is dropped.
	Regiven int
	// Tasks are in the order they were given.
	Tasks []Task
}

// Title is the job's name or, if it has none, that of whoever gave the tasks.
func (j Job) Title() string {
	switch {
	case j.Name != "":
		return j.Name
	case j.Leader.IsUser():
		return "you"
	}
	return j.Leader.known()
}

// Number names the job for whoever is not to read its name.
func (j Job) Number() string { return fmt.Sprintf("#%d", j.ID) }

// Done counts the tasks that are done.
func (j Job) Done() int {
	n := 0
	for _, t := range j.Tasks {
		if t.State == TaskDone {
			n++
		}
	}
	return n
}

// AllDone reports whether there are tasks and each is done. The job's check may be to
// come: see Finished.
func (j Job) AllDone() bool { return len(j.Tasks) > 0 && j.Done() == len(j.Tasks) }

// worked reports whether the job's work has begun, so that there is no "before" it any
// more. Dropping a task does not undo what its agent did, and of what floe no longer
// knows it is taken that it had begun.
func (j Job) worked() bool {
	return j.DroppedLost > 0 || slices.ContainsFunc(j.Tasks, Task.worked) ||
		slices.ContainsFunc(j.Dropped, func(d Dropped) bool { return !d.NeverBegan })
}

// Orphaned reports whether the job has a name and its leader's window has closed. Its
// news is for the user then, until another agent leads it.
func (j Job) Orphaned() bool { return j.Name != "" && !j.Leader.IsUser() && j.Leader.Pane == 0 }

// Hearer is who is to hear of the job's tasks: its leader, or the user.
func (j Job) Hearer() Party {
	if j.Orphaned() {
		return Party{}
	}
	return j.Leader
}

// Settled reports whether every task is, and nothing is to be done about its check: it
// passed, or its leader knows that it failed or is gone.
func (j Job) Settled() bool {
	if j.Checking() || j.FailedCheck() && !j.Orphaned() && (j.Leader.IsUser() || !j.Told) {
		return false
	}
	return !slices.ContainsFunc(j.Tasks, func(t Task) bool { return !t.Settled(j.Hearer()) })
}

// Open reports whether its leader still has something to do for it, if only to plan its
// tasks. An agent leads one such job at a time.
func (j Job) Open() bool { return len(j.Tasks) == 0 || !j.Settled() }

// Ended reports whether whoever waits for the job should hear of it: all of it is
// done, or its check failed, a task is stuck or stopped or the job is paused, so that it
// does not get there by itself.
func (j Job) Ended() bool {
	return j.Over() || j.Paused() ||
		slices.ContainsFunc(j.Tasks, func(t Task) bool { return t.State == TaskStuck || t.State == TaskStopped })
}

// Status sums up the tasks in the word for the one that most needs someone, or is
// "checking", "check queued" or "failed" for the job's own check. One that is paused before it is over is
// "paused", whatever its tasks are.
func (j Job) Status() string {
	if j.Paused() && !j.Over() {
		return "paused"
	}
	for _, status := range []string{"needs you", "stuck", "stopped", "quiet", asksLeader, "retrying", "working", "checking", checkQueued, "reviewing", "waiting"} {
		if slices.ContainsFunc(j.Tasks, func(t Task) bool { return t.Status() == status }) {
			return status
		}
	}
	switch {
	case len(j.Tasks) == 0:
		return "waiting"
	case slices.ContainsFunc(j.Criteria, func(c Criterion) bool { return c.Queued }):
		return checkQueued
	case j.Checking():
		return "checking"
	case j.FailedCheck():
		return "failed"
	}
	return "done"
}

// Equal reports whether nothing about the job differs.
func (j Job) Equal(o Job) bool { return reflect.DeepEqual(j, o) }

// ErrJobDropped ends a wait for a job that is no more.
var ErrJobDropped = errors.New("the job was dropped")

// ErrNoJob is for a name that no job has.
var ErrNoJob = errors.New("there is no job")

// copy is the job with tasks of its own, which change no more with it.
func (j *Job) copy() Job {
	out := *j
	out.Tasks = append([]Task(nil), j.Tasks...)
	return out
}

// outside is what a job has to ask of beyond itself, and Jobs answers: its tasks can come
// after those of another job, or work where another has something frozen.
type outside interface {
	Task(id TaskID) (Task, bool)
	// Scope is what a task may change, by its own job and by any other.
	Scope(t Task) Scope
	// awaited reports whether floe has to note where the branch of a task is once it is done.
	awaited(t Task) bool
	// repo is the folder whose repository the worktree of a task belongs to, or "".
	repo(t Task) string
	// place is the sandbox that the agent in a pane is in, if floe started it in one.
	place(pane PaneID) heard.Sandbox
	newTask() TaskID
	newCheck() CheckID
}

// active reports whether anything is still to come of the job: of a task, or for its
// leader to hear.
func (j *Job) active() bool {
	led := j.Leader.Pane != 0
	return led && j.untold() || slices.ContainsFunc(j.Tasks, func(t Task) bool { return !t.Over() || !t.Heard && led })
}

// untold reports whether the job has a name and is over, and its leader has yet to be told.
func (j *Job) untold() bool { return j.Name != "" && !j.Told && j.Over() }

// changeableBy reports whether someone may change the job: the user, or the agent that
// leads it.
func (j Job) changeableBy(from Party) bool { return from.IsUser() || sameParty(j.Leader, from) }

// employs reports whether the agent in pane has a task of the job.
func (j *Job) employs(pane PaneID) bool {
	return slices.ContainsFunc(j.Tasks, func(t Task) bool { return t.Agent.Pane == pane })
}

// asksWhom is who answers what the agents of its tasks ask: its leader, or the user.
func (j *Job) asksWhom() Party {
	if j.Hearer().Pane == 0 {
		return Party{}
	}
	return j.Hearer()
}

// restored is a job as it was saved, which floe takes up again. Its tasks have yet to be.
func restored(j Job) *Job {
	j.Tasks = slices.Clone(j.Tasks)
	for i := range j.Tasks {
		j.Tasks[i].Job = j.ID
	}
	j.restoreChecks()
	j.Dropped = slices.Clone(j.Dropped)
	for i := range j.Dropped {
		j.Dropped[i].Reviews.settled()
	}
	j.Told = j.Told && j.Over()
	j.recount()
	j.sort()
	return &j
}

func (j *Job) sort() {
	slices.SortStableFunc(j.Tasks, func(a, b Task) int { return cmp.Compare(a.ID, b.ID) })
}

// give adds a task that someone gave by hand, which is still to be handed to its agent.
func (j *Job) give(t Task, now time.Time) Task {
	t.Job, t.State, t.Since, t.Given, t.Begun = j.ID, TaskWaiting, now, now, time.Time{}
	j.Tasks = append(j.Tasks, t)
	j.checkAnew()
	j.seat(t.Agent)
	j.planned(len(j.Tasks))
	return t
}

// regave notes that giver gave a task again that the job had, or that another job of the
// same giver had.
func (j *Job) regave(old Task, giver Party, now time.Time) {
	j.Regiven++
	j.decided(old, giver, Decided{How: GaveAgain}, now)
}

// follow has the tasks that wait for one wait for another in its place.
func (j *Job) follow(old, instead TaskID) {
	for i := range j.Tasks {
		t := &j.Tasks[i]
		if at := slices.Index(t.After, old); at >= 0 {
			t.After = slices.Clone(t.After)
			t.After[at] = instead
		}
	}
}

// join takes over the tasks of another job.
func (j *Job) join(old *Job) {
	for _, t := range old.Tasks {
		t.Job = j.ID
		j.Tasks = append(j.Tasks, t)
	}
	j.sort()
}

// drop forgets a task, but stays with what floe found of it.
func (j *Job) drop(t Task, now time.Time) {
	j.Dropped = append(slices.Clone(j.Dropped), Dropped{At: now, Name: t.Name, State: t.State, Tries: t.Past.Tries + t.Tries, NeverBegan: !t.worked(), Sandbox: t.Sandbox || t.Inside, Breaches: t.Breaches, Reviews: t.Reviews.dropped()})
	if over := len(j.Dropped) - maxDropped; over > 0 {
		j.Dropped, j.DroppedLost = j.Dropped[over:], j.DroppedLost+over
	}
	j.remove(t)
}

// remove forgets a task, but not where the work in its worktree began.
func (j *Job) remove(t Task) {
	if j.Name != "" && t.Worktree != "" && t.first() != "" {
		if kept := (TreeBase{Worktree: t.Worktree, Dir: t.Dir, Base: t.first()}); !slices.Contains(j.Bases, kept) {
			j.Bases = append(slices.Clone(j.Bases), kept)
		}
	}
	j.forget(t.ID)
}

func (j *Job) forget(id TaskID) {
	j.Tasks = slices.DeleteFunc(j.Tasks, func(t Task) bool { return t.ID == id })
}

// expendable reports whether a task can be forgotten to make room, which a job with a name
// is only as a whole and once it is done, as applying its file again would begin anew what
// is missing. needed says whether something waits for a task.
func (j *Job) expendable(t Task, needed func(Task) bool) bool {
	if j.Name == "" {
		return t.Over() && !needed(t)
	}
	return j.Finished() && !slices.ContainsFunc(j.Tasks, needed)
}

// tell says that the leader knows that the job is over as told has it, if it still is.
func (j *Job) tell(told Job) {
	if j.Over() && j.CheckID == told.CheckID {
		j.Told = true
	}
}

// rename has its parties called what call says their windows are called now.
func (j *Job) rename(call func(PaneID) (Party, bool)) {
	j.parties(func(p *Party) {
		if now, ok := call(p.Pane); ok && p.Pane != 0 {
			*p = now
		}
	})
}

// parties has rename change each party of the job.
func (j *Job) parties(rename func(*Party)) {
	for i := range j.Tasks {
		rename(&j.Tasks[i].Agent)
		rename(&j.Tasks[i].Round.Reviewer)
		rename(&j.Tasks[i].Finder)
	}
	rename(&j.Leader)
	for i, p := range j.Crew {
		if rename(&p); p != j.Crew[i] {
			j.Crew = slices.Clone(j.Crew)
			j.Crew[i] = p
		}
	}
}

// closed says that the window with pane has closed, whoever of the job was in it.
func (j *Job) closed(pane PaneID, out outside, now time.Time) {
	for i := range j.Tasks {
		j.Tasks[i].closed(pane, out, now)
	}
	if j.Leader.Pane == pane {
		j.Leader.Pane = 0
	}
	if i := slices.IndexFunc(j.Crew, func(p Party) bool { return p.Pane == pane }); i >= 0 {
		j.Crew = slices.Clone(j.Crew)
		j.Crew[i].Pane = 0
	}
}
