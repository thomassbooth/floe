package domain

import (
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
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
	Name    string
	Session string
	Window  WindowID
}

// IsUser reports whether it is no agent.
func (p Party) IsUser() bool { return p == Party{} }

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
	return j.Leader.Name
}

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
// done, or its check failed or a task is stuck or stopped, so that it does not get there
// by itself.
func (j Job) Ended() bool {
	return j.Over() ||
		slices.ContainsFunc(j.Tasks, func(t Task) bool { return t.State == TaskStuck || t.State == TaskStopped })
}

// Status sums up the tasks in the word for the one that most needs someone, or is
// "checking" or "failed" for the job's own check.
func (j Job) Status() string {
	for _, status := range []string{"needs you", "stuck", "stopped", "quiet", asksLeader, "retrying", "working", "checking", "reviewing", "waiting"} {
		if slices.ContainsFunc(j.Tasks, func(t Task) bool { return t.Status() == status }) {
			return status
		}
	}
	switch {
	case len(j.Tasks) == 0:
		return "waiting"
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

// Jobs are the jobs that agents work on, their tasks and the rules for them. It
// knows windows only by their panes, and not what their agents do.
type Jobs struct {
	tasks []Task // oldest first
	// jobs are oldest first, and without their Tasks, which whole adds.
	jobs      []Job
	lastTask  TaskID
	lastJob   JobID
	lastCheck CheckID
	// handed is the task that each agent was last given to work on. Only that one
	// can be meant by what the agent does, or says without naming a task. It stays
	// when the task is dropped, as the agent still works on that and not on an older one.
	handed map[PaneID]TaskID
}

// List returns all jobs, oldest first.
func (js *Jobs) List() []Job {
	out := make([]Job, len(js.jobs))
	for i, j := range js.jobs {
		out[i] = js.whole(j)
	}
	return out
}

func (js *Jobs) whole(j Job) Job {
	j.Tasks = nil
	for _, t := range js.tasks {
		if t.Job == j.ID {
			j.Tasks = append(j.Tasks, t)
		}
	}
	return j
}

// Tasks returns the tasks of all jobs, oldest first.
func (js *Jobs) Tasks() []Task { return slices.Clone(js.tasks) }

// Job returns the job with an ID.
func (js *Jobs) Job(id JobID) (Job, bool) {
	i := slices.IndexFunc(js.jobs, func(j Job) bool { return j.ID == id })
	if i < 0 {
		return Job{}, false
	}
	return js.whole(js.jobs[i]), true
}

// Has reports whether there is a job with an ID.
func (js *Jobs) Has(id JobID) bool {
	return slices.ContainsFunc(js.jobs, func(j Job) bool { return j.ID == id })
}

// Leader returns who leads the job of a task.
func (js *Jobs) Leader(t Task) Party {
	i := slices.IndexFunc(js.jobs, func(j Job) bool { return j.ID == t.Job })
	if i < 0 {
		return Party{}
	}
	return js.jobs[i].Leader
}

// Open reports whether there is any task that something is still to come of.
func (js *Jobs) Open() bool {
	return slices.ContainsFunc(js.tasks, func(t Task) bool { return !t.Over() || !t.Heard && js.Leader(t).Pane != 0 }) ||
		slices.ContainsFunc(js.jobs, func(j Job) bool { return j.Leader.Pane != 0 && len(js.Finished(j.Leader.Pane)) > 0 })
}

// Restore replaces all jobs with those of an earlier run. What was not over
// then has stopped, as nobody knows how far it got, and nobody is told of it. But a
// check that was cut off runs again, and a leader who was not told that its job is over
// still is.
func (js *Jobs) Restore(saved []Job, now time.Time) {
	*js = Jobs{handed: make(map[PaneID]TaskID)}
	for _, j := range saved {
		js.lastJob = max(js.lastJob, j.ID)
		for _, t := range j.Tasks {
			t.Job = j.ID
			js.tasks = append(js.tasks, t)
		}
		j.restoreChecks()
		j.Dropped = slices.Clone(j.Dropped)
		for i := range j.Dropped {
			j.Dropped[i].Reviews.settled()
		}
		j.Told = j.Told && j.Over()
		j.recount()
		j.Tasks = nil
		js.jobs = append(js.jobs, j)
	}
	slices.SortStableFunc(js.tasks, func(a, b Task) int { return cmp.Compare(a.ID, b.ID) })
	begun := make(map[PaneID]time.Time)
	for i := range js.tasks {
		t := &js.tasks[i]
		js.lastTask = max(js.lastTask, t.ID)
		if pane := t.Agent.Pane; pane != 0 && !t.Begun.IsZero() && !t.Begun.Before(begun[pane]) {
			js.handed[pane], begun[pane] = t.ID, t.Begun
		}
		switch t.State {
		case TaskWaiting, TaskWorking:
			t.to(TaskStopped, "floe was restarted", now)
		case TaskChecking, TaskReviewing:
			// It is looked at, checked and reviewed from the start, so that how far that was
			// need not be saved. The reviewer's window and checkout are gone by now.
			since := t.Since
			t.State, t.Round, t.Failing, t.Pending = TaskChecking, ReviewRound{}, false, CheckFailure{}
			if t.Scoping, t.Checked = js.scoped(*t), false; !t.Scoping && t.Check == "" {
				js.passed(t, now)
				t.Since = since
				break
			}
			t.CheckID = js.newCheck()
		case TaskStuck:
			t.to(TaskStopped, "floe was restarted while it was stuck: "+t.Report, now)
		}
		// The window of a reviewer that waited is gone, as its checkout is.
		t.noFinder()
		t.Reviews.settled()
		t.Heard = true
	}
}

func (t *Task) to(state TaskState, report string, now time.Time) {
	t.State, t.Report, t.Since, t.Tip = state, report, now, ""
	t.Heard, t.Reminded, t.Untold, t.CheckID, t.Scoping, t.Checked, t.RetryAt = false, false, false, 0, false, false, time.Time{}
	t.Round, t.Committed, t.Failing, t.Pending, t.ReviewBegan = ReviewRound{}, false, false, CheckFailure{}, time.Time{}
}

// Give adds a task from giver that is still to be handed to its agent. after names the
// tasks that have to be done first. A task takes the place of one of the same
// name from the same giver that is stuck or stopped, also for those waiting for it.
// It joins the open job that its giver leads, or else begins one.
func (js *Jobs) Give(t Task, giver Party, after []string, now time.Time) (Task, error) {
	t.Name = CleanAgentText(t.Name, maxTaskName)
	t.Prompt = CleanAnswer(t.Prompt)
	switch {
	case t.Name == "":
		return Task{}, errors.New("the task needs a name")
	case t.Prompt == "":
		return Task{}, errors.New("the task is empty: say what there is to do")
	case !giver.IsUser() && giver.Pane == t.Agent.Pane:
		return Task{}, errors.New("an agent cannot give itself a task")
	}
	if !giver.IsUser() {
		if own, ok := js.working(giver.Pane); ok {
			return Task{}, fmt.Errorf("an agent cannot give tasks while it works on one, which is %q: do it yourself, or say what is missing with floe task stuck", own.Name)
		}
	}
	old, replaces := js.open(t.Name, giver)
	if replaces && old.State != TaskStuck && old.State != TaskStopped {
		return Task{}, fmt.Errorf("there is a task %q already, which is %s: pick another name, or run floe task drop %q first", t.Name, old.State, t.Name)
	}
	if err := js.mayJoin(giver, old); err != nil {
		return Task{}, err
	}
	t.After = nil
	for _, name := range after {
		first, err := js.Find(name, giver.Pane)
		switch {
		case err != nil:
			return Task{}, err
		case replaces && (first.ID == old.ID || js.waitsFor(first, old.ID)):
			return Task{}, fmt.Errorf("%q cannot wait for %q, which waits for it", t.Name, name)
		case !slices.Contains(t.After, first.ID):
			t.After = append(t.After, first.ID)
		}
	}
	t.Job = js.home(giver, old)
	job, _ := js.Job(t.Job)
	if replaces && job.Name != "" {
		stays := t.Agent.Pane == old.Agent.Pane
		if !stays && old.Reviews.Unanswered() {
			if stays = js.isIn(t, old); !stays && !giver.IsUser() {
				return Task{}, heldElsewhere(t, old)
			}
		}
		t.keepFrom(old, stays)
	}
	if replaces {
		t.inherit(old)
		t.Reviews.unsettled(func(f *Fate) { f.Regiven, f.ByUser = f.Regiven+1, giver.IsUser() })
	}
	if err := js.hold(&t, giver); err != nil {
		// A job that home began for it has no other task.
		if len(job.Tasks) == 0 && job.Name == "" {
			js.removeJob(job.ID)
		}
		return Task{}, err
	}
	js.lastTask++
	t.ID, t.State, t.Since, t.Begun = js.lastTask, TaskWaiting, now, time.Time{}
	t.Given = now
	js.tasks = append(js.tasks, t) // first, or its job could be forgotten with old
	home := &js.jobs[slices.IndexFunc(js.jobs, func(j Job) bool { return j.ID == t.Job })]
	home.checkAnew()
	home.seat(t.Agent)
	home.planned(len(job.Tasks) + 1)
	if replaces {
		home.Regiven++
		home.decided(old, giver, Decided{How: GaveAgain}, now)
		js.remove(old.ID, time.Time{})
		for i := range js.tasks {
			if at := slices.Index(js.tasks[i].After, old.ID); at >= 0 {
				js.tasks[i].After = slices.Clone(js.tasks[i].After)
				js.tasks[i].After[at] = t.ID
			}
		}
	}
	js.prune()
	return t, nil
}

// isIn reports whether floe knows that the agent of t works in the worktree of old: by the
// folder that it is in, or by a task that it has there.
func (js *Jobs) isIn(t, old Task) bool {
	if old.Worktree == "" || old.Dir == "" {
		return false
	}
	return t.Dir == old.Dir || strings.HasPrefix(t.Dir, old.Dir+"/") || slices.ContainsFunc(js.tasks, func(o Task) bool {
		return o.Agent.Pane != 0 && o.Agent.Pane == t.Agent.Pane && o.Worktree == old.Worktree && o.Dir == old.Dir
	})
}

// heldElsewhere refuses to have an agent outside the worktree of old go on with it, as a
// finding holds that: nobody could review there what becomes of the finding.
func heldElsewhere(t, old Task) error {
	where := "its worktree"
	if old.Worktree != "" && old.Dir != "" {
		where = fmt.Sprintf("its worktree %s, in %s", old.Worktree, old.Dir)
	}
	return fmt.Errorf("a finding counted against the task %q, and no reviewer has passed it since, so no agent can have it done outside %s, and floe does not know that the agent in %s works there: give it to an agent there, such as its own. Or ask the user to give it, in a window without an agent, which makes it a task of their own and leaves this one as it is",
		old.Name, where, t.Agent.Name)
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
		t.Command, t.Worktree, t.Dir = old.Command, old.Worktree, old.Dir
		// It goes on where old left off, so what both changed counts.
		t.Base, t.First = old.Base, old.First
	}
}

// hold has a task that is given by hand be held to what limits the worktree that its
// agent works in, or says why it cannot be. What is frozen follows the worktree, whatever
// job the task joins, and is told against the commit that the work there began from.
// A task without touches of its own goes on with the task that is there: from where
// that began, and with its touches. One with its own begins anew. floe can tell what a
// task changed only in a worktree, so an agent cannot give one that is limited to an
// agent that floe knows no worktree of. The user's own is then held to nothing.
func (js *Jobs) hold(t *Task, giver Party) error {
	jobs := js.List()
	if t.Worktree == "" {
		js.settle(t, jobs)
	}
	scope := ScopeIn(*t, jobs)
	if giver.IsUser() || t.Worktree != "" || !scope.Limits() {
		return nil
	}
	why := "its job has frozen paths"
	if len(scope.Frozen) == 0 {
		why = "it may change only what its touches name"
	}
	return fmt.Errorf("the task %q cannot go to the agent in %s: %s, and floe can tell what a task changed only in a git worktree of its own, and knows of none that this agent works in. Add the task to the job's file with worktree: BRANCH and apply that, or give it to an agent whose task has a worktree",
		t.Name, t.Agent.Name, why)
}

// settle puts a task that is given by hand in the worktree which its agent works in, if
// anything limits that: where the newest task of that agent is, or one in the same
// folder, or where a task that was dropped worked in that folder. Of those no agent is kept.
func (js *Jobs) settle(t *Task, jobs []Job) {
	for _, o := range slices.Backward(js.tasks) {
		same := o.Agent.Pane != 0 && o.Agent.Pane == t.Agent.Pane || o.Dir != "" && o.Dir == t.Dir
		if !same || o.Worktree == "" || !ScopeIn(o, jobs).Limits() {
			continue
		}
		t.Command, t.Worktree, t.Dir, t.First = o.Command, o.Worktree, o.Dir, o.first()
		if len(t.Touches) == 0 {
			t.Touches, t.Base, t.First = o.Touches, o.Base, o.First
		}
		return
	}
	for _, j := range slices.Backward(jobs) {
		for _, b := range slices.Backward(j.Bases) {
			if len(j.Frozen) > 0 && b.Dir != "" && b.Dir == t.Dir {
				t.Worktree, t.First = b.Worktree, b.Base
				return
			}
		}
	}
}

// home is the job that a giver's next task is for. What a giver gives once all it
// gave before is settled is the start of something new, unless it takes the place
// of old in a job with a name, whose goal it still serves, or the check of the giver's
// last job failed, as it is likely to put that right. The user's own tasks
// do not join a job with a name, as nobody said that they belong to it.
func (js *Jobs) home(giver Party, old Task) JobID {
	if j, ok := js.Job(old.Job); ok && j.Name != "" {
		return j.ID
	}
	last := true
	for _, j := range slices.Backward(js.jobs) {
		if !js.sameParty(j.Leader, giver) || giver.IsUser() && j.Name != "" {
			continue
		}
		if j = js.whole(j); j.Open() || last && j.FailedCheck() {
			return j.ID
		}
		last = false
	}
	js.lastJob++
	js.jobs = append(js.jobs, Job{ID: js.lastJob, Leader: giver})
	return js.lastJob
}

// mayJoin says why a task that takes the place of old cannot go where home puts it.
func (js *Jobs) mayJoin(giver Party, old Task) error {
	if giver.IsUser() {
		return nil
	}
	if j, ok := js.Job(old.Job); ok && j.Name != "" {
		return js.mayReopen(j)
	}
	if _, leads := js.led(giver.Pane); leads {
		return nil
	}
	return js.mayStart(giver)
}

// mayStart says why an agent cannot begin to lead a job, if so.
func (js *Jobs) mayStart(by Party) error {
	if j, ok := js.led(by.Pane); ok {
		return leadsAlready(j)
	}
	if i := slices.IndexFunc(js.tasks, func(t Task) bool { return t.Agent.Pane == by.Pane && !t.Over() }); i >= 0 {
		return fmt.Errorf("an agent cannot start a job before its own task is done, and %q is %s: do that first, or say what is missing with floe task stuck",
			js.tasks[i].Name, js.tasks[i].State)
	}
	return nil
}

// mayReopen says why there cannot be more to do for a job, as its leader has gone on to
// another since it was over.
func (js *Jobs) mayReopen(j Job) error {
	if other, ok := js.led(j.Leader.Pane); ok && !j.Open() {
		return leadsAlready(other)
	}
	return nil
}

// led returns the newest open job that the agent in pane leads.
func (js *Jobs) led(pane PaneID) (Job, bool) {
	for _, j := range slices.Backward(js.jobs) {
		if pane == 0 || j.Leader.Pane != pane {
			continue
		}
		if j = js.whole(j); j.Open() {
			return j, true
		}
	}
	return Job{}, false
}

func leadsAlready(j Job) error {
	which, add := fmt.Sprintf("the job %q", j.Name), "to its file, and apply that again"
	if j.Name == "" {
		which, add = fmt.Sprintf("the job that its task %q is part of", j.Tasks[len(j.Tasks)-1].Name), "to it with floe task give"
	}
	return fmt.Errorf("an agent leads one job at a time, and the one in %s still leads %s: add what serves the same goal %s. For another goal have floe open a new leader, with leader: COMMAND in the job file and without --lead, or wait until this job is done",
		j.Leader.Name, which, add)
}

// open finds a giver's task of that name that is not done.
func (js *Jobs) open(name string, giver Party) (Task, bool) {
	for _, t := range slices.Backward(js.tasks) {
		if t.Name == name && t.State != TaskDone && js.sameParty(js.Leader(t), giver) {
			return t, true
		}
	}
	return Task{}, false
}

func (js *Jobs) sameParty(a, b Party) bool {
	if a.IsUser() || b.IsUser() {
		return a.IsUser() && b.IsUser()
	}
	return a.Pane != 0 && a.Pane == b.Pane
}

// working returns the task that the agent in pane is on. That is also one being checked
// or reviewed, as the agent goes on with it if that fails.
func (js *Jobs) working(pane PaneID) (Task, bool) {
	i := slices.IndexFunc(js.tasks, func(t Task) bool {
		return t.Agent.Pane == pane && (t.State == TaskWorking || t.Awaiting())
	})
	if i < 0 {
		return Task{}, false
	}
	return js.tasks[i], true
}

// Working reports whether the agent in pane has a task that it works on or that is checked.
func (js *Jobs) Working(pane PaneID) bool {
	_, ok := js.working(pane)
	return ok
}

// InHand returns the tasks that agents were last handed and that are not over, one for each
// agent. What an agent asks is about that one.
func (js *Jobs) InHand() []Task {
	var out []Task
	for _, t := range js.tasks {
		if !t.Over() && t.Agent.Pane != 0 && js.handed[t.Agent.Pane] == t.ID {
			out = append(out, t)
		}
	}
	return out
}

// AsksWhom returns who answers what the agent of a task asks: whoever leads its job, or
// the user.
func (js *Jobs) AsksWhom(t Task) Party {
	job, _ := js.Job(t.Job)
	if job.Hearer().Pane == 0 {
		return Party{}
	}
	return job.Hearer()
}

func (js *Jobs) waitsFor(t Task, id TaskID) bool {
	return slices.ContainsFunc(t.After, func(first TaskID) bool {
		next, ok := js.Task(first)
		return first == id || ok && js.waitsFor(next, id)
	})
}

// Task returns the task with an ID.
func (js *Jobs) Task(id TaskID) (Task, bool) {
	if t := js.at(id); t != nil {
		return *t, true
	}
	return Task{}, false
}

func (js *Jobs) at(id TaskID) *Task {
	i := slices.IndexFunc(js.tasks, func(t Task) bool { return t.ID == id })
	if i < 0 {
		return nil
	}
	return &js.tasks[i]
}

// Find returns the newest task of that name, first of those that the agent in
// pane from gave, then of those that came from whoever gave it its own. Two
// agents may each have given one a name such as "tests".
func (js *Jobs) Find(name string, from PaneID) (Task, error) {
	near := func(t Task) int {
		switch {
		case from == 0:
			return 0
		case js.Leader(t).Pane == from:
			return 2
		case slices.ContainsFunc(js.tasks, func(own Task) bool {
			return own.Agent.Pane == from && js.sameParty(js.Leader(own), js.Leader(t))
		}):
			return 1
		}
		return 0
	}
	var best Task
	for _, t := range js.tasks {
		if t.Name == name && (best.ID == 0 || near(t) >= near(best)) {
			best = t
		}
	}
	if best.ID == 0 {
		return Task{}, fmt.Errorf("there is no task %q: floe task list shows those there are", name)
	}
	return best, nil
}

// Next returns the task to hand to the agent in pane, if it is free for one.
func (js *Jobs) Next(pane PaneID) (Task, bool) {
	if _, busy := js.working(pane); busy {
		return Task{}, false
	}
	for _, t := range js.tasks {
		if t.Agent.Pane == pane && t.State == TaskWaiting && !js.held(t) {
			return t, true
		}
	}
	return Task{}, false
}

// held reports whether a waiting task has to go on waiting: until those before
// it are done, and while its agent left another unfinished since it was given.
// One given after that shows that someone has decided to go on.
func (js *Jobs) held(t Task) bool {
	if len(t.WaitsFor(js.tasks)) > 0 {
		return true
	}
	return slices.ContainsFunc(js.tasks, func(o Task) bool {
		return o.Agent.Pane == t.Agent.Pane && (o.State == TaskStuck || o.State == TaskStopped) && o.Since.After(t.Since)
	})
}

// Begin says the agent was handed the task.
func (js *Jobs) Begin(id TaskID, now time.Time) {
	if t := js.at(id); t != nil && t.State == TaskWaiting {
		t.to(TaskWorking, "", now)
		t.Begun = now
		if js.handed == nil {
			js.handed = make(map[PaneID]TaskID)
		}
		js.handed[t.Agent.Pane] = id
	}
}

// Resume says that the agent of a stuck task works again, as someone helped it. It
// reports false if the agent was handed another task since, and works on that.
func (js *Jobs) Resume(id TaskID, now time.Time) bool {
	t := js.at(id)
	if t == nil || t.State != TaskStuck || js.handed[t.Agent.Pane] != id {
		return false
	}
	t.to(TaskWorking, "", now)
	return true
}

// Remind says the agent was told that the task is still open.
func (js *Jobs) Remind(id TaskID) {
	if t := js.at(id); t != nil {
		t.Reminded = true
	}
}

// Stop ends a task without its agent having said that it is done.
func (js *Jobs) Stop(id TaskID, why string, now time.Time) {
	if t := js.at(id); t != nil && t.State != TaskDone && t.State != TaskStopped {
		switch {
		case t.FailedTurns > 0:
			why = sentence(why) + "Before that, " + t.tried(turnFailed(t.TurnFailure))
		case t.Failure.Failed():
			why = sentence(why) + "Before that, " + t.tried(t.Failure.said())
		}
		t.to(TaskStopped, CleanAnswer(why), now)
	}
}

// Finish takes the word of the agent in pane that its task is done, which what it changed
// and its check have yet to bear out if it has a scope or a check, or that it is stuck. One that stopped, or was stuck, can
// still be done. Without a name it is the task that the agent was last handed.
func (js *Jobs) Finish(pane PaneID, name string, state TaskState, report string, now time.Time) (Task, error) {
	report = CleanAnswer(report)
	switch {
	case state != TaskDone && state != TaskStuck:
		return Task{}, fmt.Errorf("an agent cannot say that its task is %s", state)
	case report == "" && state == TaskDone:
		return Task{}, errors.New("the report is empty: say what you did, and what whoever goes on needs to know")
	case report == "":
		return Task{}, errors.New("say why you are stuck")
	}
	own, err := js.meant(pane, name)
	if err != nil {
		return Task{}, err
	}
	js.regroup(own)
	t := js.at(own.ID)
	t.FailedTurns, t.TurnFailure = 0, ""
	if scoped := js.scoped(*t); state == TaskDone && (scoped || t.Check != "") {
		t.to(TaskChecking, report, now)
		t.CheckID, t.Scoping = js.newCheck(), scoped
		return *t, nil
	}
	t.to(state, report, now)
	if state == TaskDone {
		js.passed(t, now)
	} else {
		t.Reviews.unsettled(func(f *Fate) { f.Stuck = true })
	}
	return *t, nil
}

// regroup has a task that comes back after its job was settled join what its leader
// gave since, as they belong together again. A job with a name keeps its tasks.
func (js *Jobs) regroup(t Task) {
	from, ok := js.Job(t.Job)
	if !ok || from.Name != "" {
		return
	}
	for _, j := range slices.Backward(js.jobs) {
		if j.ID <= from.ID {
			return
		}
		if j.Name != "" || j.Leader != from.Leader {
			continue
		}
		// All that began between the two is part of it as well.
		for _, old := range slices.Clone(js.jobs) {
			if old.Name != "" || old.Leader != j.Leader || old.ID < from.ID || old.ID >= j.ID {
				continue
			}
			for i := range js.tasks {
				if js.tasks[i].Job == old.ID {
					js.tasks[i].Job = j.ID
				}
			}
			js.removeJob(old.ID)
		}
		return
	}
}

// meant finds the task that the agent in pane says something of.
func (js *Jobs) meant(pane PaneID, name string) (Task, error) {
	var open []Task // begun and not done, the newest first
	for _, t := range slices.Backward(js.tasks) {
		if pane == 0 || t.Agent.Pane != pane || t.State == TaskDone {
			continue
		}
		switch {
		case !t.Begun.IsZero():
			if name != "" && t.Name == name || name == "" && js.handed[pane] == t.ID {
				return t, nil
			}
			open = append(open, t)
		case name != "" && t.Name == name:
			return Task{}, fmt.Errorf("the task %q has not begun", name)
		}
	}
	switch {
	case name != "":
		return Task{}, fmt.Errorf("this window's agent has no task %q that is not done", name)
	case len(open) == 0:
		return Task{}, errors.New("this window's agent has no task that is not done")
	}
	return Task{}, fmt.Errorf("the task this window's agent was last given is done or was dropped. If you mean the one before, which is %s, name it: floe task done --task %s \"REPORT\"",
		open[0].State, shellQuote(open[0].Name))
}

// Drop forgets a task. The agent in pane from can drop only those it gave.
func (js *Jobs) Drop(name string, from Party, now time.Time) (Task, error) {
	t, err := js.Find(name, from.Pane)
	if err != nil {
		return Task{}, err
	}
	if !from.IsUser() && !js.sameParty(js.Leader(t), from) {
		return Task{}, fmt.Errorf("only whoever gave the task %q can drop it", name)
	}
	if o, waits := js.waiter(t, 0); waits {
		return Task{}, fmt.Errorf("the task %q waits for %q: drop that first", o.Name, name)
	}
	if i := slices.IndexFunc(js.jobs, func(j Job) bool { return j.ID == t.Job }); i >= 0 {
		js.jobs[i].decided(t, from, Decided{How: DroppedIt}, now)
	}
	js.remove(t.ID, now)
	return t, nil
}

// remove forgets a task, and with it a job that was nothing but its tasks. One that is
// dropped, and not given again, stays with its job as what floe found of it.
func (js *Jobs) remove(id TaskID, dropped time.Time) {
	t, _ := js.Task(id)
	if i := slices.IndexFunc(js.jobs, func(j Job) bool { return j.ID == t.Job }); i >= 0 && !dropped.IsZero() {
		j := &js.jobs[i]
		j.Dropped = append(slices.Clone(j.Dropped), Dropped{At: dropped, Name: t.Name, State: t.State, Tries: t.Past.Tries + t.Tries, NeverBegan: !t.worked(), Breaches: t.Breaches, Reviews: t.Reviews.dropped()})
		if over := len(j.Dropped) - maxDropped; over > 0 {
			j.Dropped, j.DroppedLost = j.Dropped[over:], j.DroppedLost+over
		}
	}
	if i := slices.IndexFunc(js.jobs, func(j Job) bool { return j.ID == t.Job }); i >= 0 && t.Worktree != "" && t.first() != "" {
		kept := TreeBase{Worktree: t.Worktree, Dir: t.Dir, Base: t.first()}
		if j := &js.jobs[i]; j.Name != "" && !slices.Contains(j.Bases, kept) {
			j.Bases = append(slices.Clone(j.Bases), kept)
		}
	}
	js.tasks = slices.DeleteFunc(js.tasks, func(t Task) bool { return t.ID == id })
	if j, ok := js.Job(t.Job); ok && j.Name == "" && len(j.Tasks) == 0 {
		js.removeJob(j.ID)
	}
}

func (js *Jobs) removeJob(id JobID) {
	js.tasks = slices.DeleteFunc(js.tasks, func(t Task) bool { return t.Job == id })
	js.jobs = slices.DeleteFunc(js.jobs, func(j Job) bool { return j.ID == id })
}

// FindJob returns the newest job with that title, first of those with that as their
// name, then of those that the agent in pane from leads, then of those that it has a
// task in.
func (js *Jobs) FindJob(name string, from PaneID) (Job, error) {
	near := func(j Job) int {
		switch {
		case j.Name != "":
			return 3
		case from == 0:
			return 0
		case j.Leader.Pane == from:
			return 2
		case slices.ContainsFunc(j.Tasks, func(t Task) bool { return t.Agent.Pane == from }):
			return 1
		}
		return 0
	}
	var best Job
	for _, j := range js.List() {
		if j.Title() == name && (best.ID == 0 || near(j) >= near(best)) {
			best = j
		}
	}
	if best.ID == 0 {
		return Job{}, fmt.Errorf("%w %q: floe job list shows those there are", ErrNoJob, name)
	}
	return best, nil
}

// FindEither is for a name that may be a task's, as a task was once called a job. A
// job with a name of its own comes first, then a task, and then a job that only goes by
// what its leader's window is called, which is often what a task in it is called too.
func (js *Jobs) FindEither(name string, from PaneID) (Job, *Task, error) {
	j, err := js.FindJob(name, from)
	if err == nil && j.Name != "" {
		return j, nil, nil
	}
	if t, noTask := js.Find(name, from); noTask == nil {
		return Job{}, &t, nil
	}
	return j, nil, err
}

// DropJob forgets a job and its tasks. An agent can drop only those it leads.
func (js *Jobs) DropJob(name string, from Party) (Job, error) {
	j, err := js.FindJob(name, from.Pane)
	if err != nil {
		return Job{}, err
	}
	if !from.IsUser() && !js.sameParty(j.Leader, from) {
		return Job{}, fmt.Errorf("only its leader or the user can drop the job %q", name)
	}
	if !from.IsUser() && j.Guarded() {
		return Job{}, fmt.Errorf("what the job %q is held to is not an agent's to change, so only the user can drop it, as an agent could begin it again with less: ask the user to run floe job drop %s themselves. floe task drop still forgets a task of it", name, shellQuote(name))
	}
	if from.IsUser() && slices.ContainsFunc(js.jobs, func(o Job) bool {
		return j.Name == "" && o.Name == "" && o.Title() == name && o.Leader != j.Leader
	}) {
		return Job{}, fmt.Errorf("several agents lead a job called %q, after their windows: rename a window to tell them apart", name)
	}
	for _, t := range j.Tasks {
		if o, waits := js.waiter(t, j.ID); waits {
			return Job{}, fmt.Errorf("the task %q of another job waits for %q: drop that first", o.Name, t.Name)
		}
	}
	js.removeJob(j.ID)
	return j, nil
}

// waiter returns a task that cannot start as t is not done yet, and that is not of
// the job except.
func (js *Jobs) waiter(t Task, except JobID) (Task, bool) {
	if t.State == TaskDone {
		return Task{}, false
	}
	i := slices.IndexFunc(js.tasks, func(o Task) bool { return o.Job != except && o.State == TaskWaiting && slices.Contains(o.After, t.ID) })
	if i < 0 {
		return Task{}, false
	}
	return js.tasks[i], true
}

// Hear says that whoever gave the task knows of its state since then.
func (js *Jobs) Hear(id TaskID, since time.Time) {
	if t := js.at(id); t != nil && t.Since.Equal(since) {
		t.Heard = true
	}
}

// News returns the tasks that the agent in pane gave and has yet to be told of.
func (js *Jobs) News(pane PaneID) []Task {
	var out []Task
	for _, t := range js.tasks {
		if js.Leader(t).Pane == pane && !t.Heard && (t.Over() || t.State == TaskStuck) {
			out = append(out, t)
		}
	}
	return out
}

// Finished returns the jobs with a name that the agent in pane leads and has yet to be
// told are over: all tasks are done, and the check passed or failed.
func (js *Jobs) Finished(pane PaneID) []Job {
	var out []Job
	for _, j := range js.jobs {
		if j.Name == "" || j.Told || j.Leader.Pane != pane {
			continue
		}
		if j = js.whole(j); j.Over() {
			out = append(out, j)
		}
	}
	return out
}

// Tell says that the leader of a job knows that it is over as told has it, if it still is.
func (js *Jobs) Tell(told Job) {
	if j, ok := js.Job(told.ID); !ok || !j.Over() || j.CheckID != told.CheckID {
		return
	}
	js.jobs[slices.IndexFunc(js.jobs, func(j Job) bool { return j.ID == told.ID })].Told = true
}

// Rename has the parties called what call says their windows are called now.
func (js *Jobs) Rename(call func(PaneID) (Party, bool)) {
	rename := func(p *Party) {
		if now, ok := call(p.Pane); ok && p.Pane != 0 {
			*p = now
		}
	}
	for i := range js.tasks {
		rename(&js.tasks[i].Agent)
		rename(&js.tasks[i].Round.Reviewer)
		rename(&js.tasks[i].Finder)
	}
	for i := range js.jobs {
		rename(&js.jobs[i].Leader)
		for k, p := range js.jobs[i].Crew {
			if now, ok := call(p.Pane); ok && p.Pane != 0 && now != p {
				js.jobs[i].Crew = slices.Clone(js.jobs[i].Crew)
				js.jobs[i].Crew[k] = now
			}
		}
	}
}

// Closed says that the window with pane has closed. A task being checked or reviewed
// can be done all the same.
func (js *Jobs) Closed(pane PaneID, now time.Time) {
	delete(js.handed, pane)
	js.reviewerGone(pane, now)
	for i := range js.tasks {
		t := &js.tasks[i]
		if t.Agent.Pane == pane {
			if !t.Awaiting() {
				js.Stop(t.ID, "its agent's window was closed", now)
			}
			t.Agent.Pane = 0
		}
	}
	for i := range js.jobs {
		if js.jobs[i].Leader.Pane == pane {
			js.jobs[i].Leader.Pane = 0
		}
		if k := slices.IndexFunc(js.jobs[i].Crew, func(p Party) bool { return p.Pane == pane }); k >= 0 {
			js.jobs[i].Crew = slices.Clone(js.jobs[i].Crew)
			js.jobs[i].Crew[k].Pane = 0
		}
	}
}

// prune forgets the oldest tasks that are over and that nothing waits for, and any
// job whose last task that was. A job with a name goes as a whole once it is done, as
// applying its file again would begin anew what is missing.
func (js *Jobs) prune() {
	for i := 0; len(js.tasks) > maxTasks && i < len(js.tasks); {
		t := js.tasks[i]
		job, _ := js.Job(t.Job)
		gone := []Task{t}
		if job.Name != "" {
			gone = job.Tasks
		}
		if job.Name != "" && job.AllDone() && !job.Finished() || slices.ContainsFunc(gone, func(t Task) bool { return !t.Over() || job.Name != "" && t.State != TaskDone || js.needed(t) }) {
			i++
			continue
		}
		if job.Name != "" || len(job.Tasks) == 1 {
			js.removeJob(job.ID)
		} else {
			js.tasks = slices.Delete(js.tasks, i, i+1)
		}
	}
}

// needed reports whether a task that is not over comes after t.
func (js *Jobs) needed(t Task) bool {
	return slices.ContainsFunc(js.tasks, func(o Task) bool { return slices.Contains(o.After, t.ID) && !o.Over() })
}
