package domain

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

// Jobs are the jobs that agents work on. It finds the one that something is about and
// hands that on, and keeps only what is across jobs. It knows windows only by their
// panes, and what their agents do only by what Decide and Shown get.
type Jobs struct {
	// jobs are oldest first, each with its tasks, which are oldest first too.
	jobs      []*Job
	lastTask  TaskID
	lastJob   JobID
	lastCheck CheckID
	// handed is the task that each agent was last given to work on. Only that one
	// can be meant by what the agent does, or says without naming a task. It stays
	// when the task is dropped, as the agent still works on that and not on an older one.
	handed map[PaneID]TaskID
	// restored is when the jobs were taken over from an earlier run, or zero.
	restored time.Time
	// SandboxOf returns the sandbox in which floe started the program of a pane, or 0.
	SandboxOf func(PaneID) heard.Sandbox
	// sandboxed are the names of jobs that were in a sandbox and are gone, oldest first.
	sandboxed []string
}

// withheld is what floe says of a text that an agent may not have.
const withheld = "(This is from inside a sandbox, so floe does not type it here.)"

// place is the sandbox that the agent in a pane is in. Nothing from another is typed there.
func (js *Jobs) place(pane PaneID) heard.Sandbox {
	if js.SandboxOf == nil {
		return heard.Nowhere
	}
	return js.SandboxOf(pane)
}

// NameHeard notes that what the window with a pane was last called may come from a sandbox.
func (js *Jobs) NameHeard(pane PaneID, from heard.Sandbox) {
	for _, j := range js.jobs {
		j.parties(func(p *Party) {
			if p.Pane == pane {
				p.Name = p.Name.AlsoFrom(from)
			}
		})
	}
}

// List returns all jobs, oldest first.
func (js *Jobs) List() []Job {
	out := make([]Job, len(js.jobs))
	for i, j := range js.jobs {
		out[i] = j.copy()
	}
	return out
}

// owned is a task and the job that has it.
type owned struct {
	job  *Job
	task *Task
}

// ordered has the tasks of all jobs in the order that they were given.
func (js *Jobs) ordered() []owned {
	out := make([]owned, 0, js.count())
	for _, j := range js.jobs {
		for i := range j.Tasks {
			out = append(out, owned{j, &j.Tasks[i]})
		}
	}
	slices.SortStableFunc(out, func(a, b owned) int { return cmp.Compare(a.task.ID, b.task.ID) })
	return out
}

// running is ordered without the tasks of paused jobs.
func (js *Jobs) running() []owned {
	return slices.DeleteFunc(js.ordered(), func(o owned) bool { return o.job.Paused() })
}

func (js *Jobs) count() int {
	n := 0
	for _, j := range js.jobs {
		n += len(j.Tasks)
	}
	return n
}

// Tasks returns the tasks of all jobs, oldest first.
func (js *Jobs) Tasks() []Task {
	all := js.ordered()
	out := make([]Task, len(all))
	for i, o := range all {
		out[i] = *o.task
	}
	return out
}

// job finds the one with an ID, or is nil.
func (js *Jobs) job(id JobID) *Job {
	i := slices.IndexFunc(js.jobs, func(j *Job) bool { return j.ID == id })
	if i < 0 {
		return nil
	}
	return js.jobs[i]
}

// jobOf is the job of a task, or a zero one if that was dropped.
func (js *Jobs) jobOf(t Task) *Job {
	if j := js.job(t.Job); j != nil {
		return j
	}
	return &Job{}
}

// Job returns the job with an ID.
func (js *Jobs) Job(id JobID) (Job, bool) {
	j := js.job(id)
	if j == nil {
		return Job{}, false
	}
	return j.copy(), true
}

// Has reports whether there is a job with an ID.
func (js *Jobs) Has(id JobID) bool { return js.job(id) != nil }

// Leader returns who leads the job of a task.
func (js *Jobs) Leader(t Task) Party { return js.jobOf(t).Leader }

// Open reports whether there is any task that something is still to come of.
func (js *Jobs) Open() bool { return slices.ContainsFunc(js.jobs, (*Job).active) }

// Restore replaces all jobs with those of an earlier run. Their tasks are in the state that
// they had, and what an agent was at is brought back: see Recovery. A check that was cut off
// runs again, and a leader hears what it had yet to be told. It returns the reviewers whose windows are to be closed, as the checkouts that
// they worked in are gone and their reviews begin anew.
func (js *Jobs) Restore(saved []Job, now time.Time) []Party {
	reviewers := js.takeUp(saved)
	js.restored = now
	begun := make(map[PaneID]time.Time)
	for _, o := range js.ordered() {
		t := o.task
		js.lastTask = max(js.lastTask, t.ID)
		if pane := t.Agent.Pane; pane != 0 && !t.Begun.IsZero() && !t.Begun.Before(begun[pane]) {
			js.handed[pane], begun[pane] = t.ID, t.Begun
		}
		t.restore(js, now)
		t.Report, t.Failure.Output, t.TurnFailure = t.Report.AfterRestart(), t.Failure.Output.AfterRestart(), t.TurnFailure.AfterRestart()
		// The user is told of nothing, so what ended before is settled.
		t.Heard = t.Heard || o.job.Leader.IsUser()
	}
	for _, j := range js.jobs {
		j.parties(func(p *Party) { p.Name = p.Name.AfterRestart() })
		j.Recovering, j.LeaderCut = true, j.Leader.Pane != 0 && j.active()
	}
	return reviewers
}

// takeUp replaces all jobs with those of another server, whose tasks are yet to be seen
// to, and returns the reviewers that had windows.
func (js *Jobs) takeUp(saved []Job) (reviewers []Party) {
	for _, j := range saved {
		for _, t := range j.Tasks {
			for _, p := range []Party{t.Round.Reviewer, t.Finder} {
				if p.Session != "" {
					reviewers = append(reviewers, p)
				}
			}
		}
	}
	*js = Jobs{handed: make(map[PaneID]TaskID), SandboxOf: js.SandboxOf, sandboxed: js.sandboxed}
	for _, j := range saved {
		js.lastJob = max(js.lastJob, j.ID)
		js.jobs = append(js.jobs, restored(j))
	}
	return reviewers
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
			return Task{}, fmt.Errorf("an agent cannot give tasks while it works on one, which is %q: do it yourself, or say what is missing with floe task stuck --task %s", own.Name, own.ref())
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
	job := js.home(giver, old)
	t.Job = job.ID
	t.Sandbox = t.Sandbox || t.Inside || job.Sandbox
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
		js.tidy(job) // home may have begun it for this task
		return Task{}, err
	}
	t.ID = js.newTask()
	t = job.give(t, now) // before old goes, or the job could be forgotten with it
	if replaces {
		job.regave(old, giver, now)
		had := js.job(old.Job)
		had.remove(old)
		js.tidy(had)
		for _, j := range js.jobs {
			j.follow(old.ID, t.ID)
		}
	}
	js.prune()
	return t, nil
}

func (js *Jobs) newTask() TaskID {
	js.lastTask++
	return js.lastTask
}

// isIn reports whether floe knows that the agent of t works in the worktree of old: by the
// folder that it is in, or by a task that it has there.
func (js *Jobs) isIn(t, old Task) bool {
	if old.Worktree == "" || old.Dir == "" {
		return false
	}
	return t.Dir == old.Dir || strings.HasPrefix(t.Dir, old.Dir+"/") || js.any(func(o Task) bool {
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
		old.Name, where, t.Agent.known())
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
		t.Name, t.Agent.known(), why)
}

// settle puts a task that is given by hand in the worktree which its agent works in, if
// anything limits that: where the newest task of that agent is, or one in the same
// folder, or where a task that was dropped worked in that folder. Of those no agent is kept.
func (js *Jobs) settle(t *Task, jobs []Job) {
	for _, o := range slices.Backward(js.Tasks()) {
		same := o.Agent.Pane != 0 && o.Agent.Pane == t.Agent.Pane || o.Dir != "" && o.Dir == t.Dir
		if !same || o.Worktree == "" || !ScopeIn(o, jobs).Limits() {
			continue
		}
		t.Command, t.CommandArgs, t.Worktree, t.Dir, t.First = o.Command, o.CommandArgs, o.Worktree, o.Dir, o.first()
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
func (js *Jobs) home(giver Party, old Task) *Job {
	if j := js.job(old.Job); j != nil && j.Name != "" {
		return j
	}
	last := true
	for _, j := range slices.Backward(js.jobs) {
		if !sameParty(j.Leader, giver) || giver.IsUser() && j.Name != "" {
			continue
		}
		if j.Open() || last && j.FailedCheck() {
			return j
		}
		last = false
	}
	return js.begin(Job{Leader: giver})
}

// begin adds a job.
func (js *Jobs) begin(j Job) *Job {
	js.lastJob++
	j.ID = js.lastJob
	js.jobs = append(js.jobs, &j)
	return &j
}

// mayJoin says why a task that takes the place of old cannot go where home puts it.
func (js *Jobs) mayJoin(giver Party, old Task) error {
	if giver.IsUser() {
		return nil
	}
	if j := js.job(old.Job); j != nil && j.Name != "" {
		return js.mayReopen(j)
	}
	if js.led(giver.Pane) != nil {
		return nil
	}
	return js.mayStart(giver)
}

// mayStart says why an agent cannot begin to lead a job, if so.
func (js *Jobs) mayStart(by Party) error {
	if j := js.led(by.Pane); j != nil {
		return leadsAlready(j)
	}
	if own, ok := js.first(func(t Task) bool { return t.Agent.Pane == by.Pane && !t.Over() }); ok {
		return fmt.Errorf("an agent cannot start a job before its own task is done, and %q is %s: do that first, or say what is missing with floe task stuck --task %s",
			own.Name, own.State, own.ref())
	}
	return nil
}

// mayReopen says why there cannot be more to do for a job, as its leader has gone on to
// another since it was over.
func (js *Jobs) mayReopen(j *Job) error {
	if other := js.led(j.Leader.Pane); other != nil && !j.Open() {
		return leadsAlready(other)
	}
	return nil
}

// led returns the newest open job that the agent in pane leads, or nil.
func (js *Jobs) led(pane PaneID) *Job {
	for _, j := range slices.Backward(js.jobs) {
		if pane != 0 && j.Leader.Pane == pane && j.Open() {
			return j
		}
	}
	return nil
}

func leadsAlready(j *Job) error {
	which, add := fmt.Sprintf("the job %q", j.Name), "to its file, and apply that again"
	if j.Name == "" {
		which, add = fmt.Sprintf("the job that its task %q is part of", j.Tasks[len(j.Tasks)-1].Name), "to it with floe task give"
	}
	return fmt.Errorf("an agent leads one job at a time, and the one in %s still leads %s: add what serves the same goal %s. For another goal have floe open a new leader, with leader: COMMAND in the job file and without --lead, or wait until this job is done",
		j.Leader.known(), which, add)
}

// open finds a giver's task of that name that is not done.
func (js *Jobs) open(name string, giver Party) (Task, bool) {
	for _, o := range slices.Backward(js.ordered()) {
		if o.task.Name == name && o.task.State != TaskDone && sameParty(o.job.Leader, giver) {
			return *o.task, true
		}
	}
	return Task{}, false
}

func sameParty(a, b Party) bool {
	if a.IsUser() || b.IsUser() {
		return a.IsUser() && b.IsUser()
	}
	return a.Pane != 0 && a.Pane == b.Pane
}

// working returns the task that the agent in pane is on. That is also one being checked
// or reviewed, as the agent goes on with it if that fails.
func (js *Jobs) working(pane PaneID) (Task, bool) {
	return js.first(func(t Task) bool {
		return t.Agent.Pane == pane && (t.State == TaskWorking || t.Awaiting())
	})
}

// first returns the oldest task that is so.
func (js *Jobs) first(is func(Task) bool) (Task, bool) {
	for _, o := range js.ordered() {
		if is(*o.task) {
			return *o.task, true
		}
	}
	return Task{}, false
}

// any reports whether there is a task that is so.
func (js *Jobs) any(is func(Task) bool) bool {
	return slices.ContainsFunc(js.jobs, func(j *Job) bool { return slices.ContainsFunc(j.Tasks, is) })
}

// Shown returns a task with what only matters to whoever looks, given how its agent shows. That
// is a zero Agent if its window has closed.
func (js *Jobs) Shown(t Task, a Agent) Task {
	// One that waits cannot start either while its agent asks something, unless that is
	// about the task it works on now.
	_, busy := js.working(t.Agent.Pane)
	stalls := t.State == TaskWorking || t.State == TaskWaiting && !busy
	t.NeedsYou = stalls && a.AsksUser()
	t.AsksLeader = stalls && a.AsksLeader
	t.Quiet = stalls && a.State == AgentQuiet
	return t
}

// inHand returns the tasks that agents were last handed and that are not over, one for each
// agent. What an agent asks is about that one.
func (js *Jobs) inHand() []Task {
	var out []Task
	for _, t := range js.Tasks() {
		if !t.Over() && t.Agent.Pane != 0 && js.handed[t.Agent.Pane] == t.ID {
			out = append(out, t)
		}
	}
	return out
}

// AsksWhom returns who answers what the agent of a task asks: whoever leads its job, or
// the user.
func (js *Jobs) AsksWhom(t Task) Party { return js.jobOf(t).asksWhom() }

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
	_, t := js.find(id)
	return t
}

// find returns a task and its job, or nil for both.
func (js *Jobs) find(id TaskID) (*Job, *Task) {
	for _, j := range js.jobs {
		if i := slices.IndexFunc(j.Tasks, func(t Task) bool { return t.ID == id }); i >= 0 {
			return j, &j.Tasks[i]
		}
	}
	return nil, nil
}

// Find returns the newest task of that name, first of those that the agent in
// pane from gave, then of those that came from whoever gave it its own. Two
// agents may each have given one a name such as "tests". Its number, as in "#3", always
// means that one.
func (js *Jobs) Find(name string, from PaneID) (Task, error) {
	if t, ok := js.first(func(t Task) bool { return t.number() == name }); ok {
		return t, nil
	}
	near := func(j *Job) int {
		switch {
		case from == 0:
			return 0
		case j.Leader.Pane == from:
			return 2
		case slices.ContainsFunc(js.jobs, func(own *Job) bool { return own.employs(from) && sameParty(own.Leader, j.Leader) }):
			return 1
		}
		return 0
	}
	var best Task
	nearest := 0
	for _, o := range js.ordered() {
		if o.task.Name != name {
			continue
		}
		if n := near(o.job); best.ID == 0 || n >= nearest {
			best, nearest = *o.task, n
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
	return js.first(func(t Task) bool { return t.Agent.Pane == pane && t.State == TaskWaiting && !js.held(t) })
}

// held reports whether a waiting task has to go on waiting: while its job is paused, until
// those before it are done, and while its agent left another unfinished since it was given.
// One given after that shows that someone has decided to go on.
func (js *Jobs) held(t Task) bool {
	if js.Paused(t) || slices.ContainsFunc(t.After, func(id TaskID) bool {
		first, ok := js.Task(id)
		return ok && first.State != TaskDone
	}) {
		return true
	}
	return js.any(func(o Task) bool {
		return o.Agent.Pane == t.Agent.Pane && (o.State == TaskStuck || o.State == TaskStopped) && o.Since.After(t.Since)
	})
}

// Begin says the agent was handed the task.
func (js *Jobs) Begin(id TaskID, now time.Time) {
	if t := js.at(id); t != nil && t.State == TaskWaiting {
		t.begin(now)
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
	t.to(TaskWorking, heard.Text{}, now)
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
	if t := js.at(id); t != nil {
		t.stop(why, now)
	}
}

// Finish takes the word of the agent in pane that its task is done or stuck. One that
// stopped, or was stuck, can still be done. Without a name it is the task that the agent
// was last handed, unless it is at work on another as well.
func (js *Jobs) Finish(pane PaneID, name string, state TaskState, report heard.Text, now time.Time) (Task, error) {
	report = report.Trimmed(CleanAnswer)
	switch {
	case state != TaskDone && state != TaskStuck:
		return Task{}, fmt.Errorf("an agent cannot say that its task is %s", state)
	case !report.Any() && state == TaskDone:
		return Task{}, errors.New("the report is empty: say what you did, and what whoever goes on needs to know")
	case !report.Any():
		return Task{}, errors.New("say why you are stuck")
	}
	own, err := js.meant(pane, name)
	if err != nil {
		return Task{}, err
	}
	js.regroup(own)
	t := js.at(own.ID)
	t.finish(state, report, js, now)
	return *t, nil
}

// regroup has a task that comes back after its job was settled join what its leader
// gave since, as they belong together again. A job with a name keeps its tasks.
func (js *Jobs) regroup(t Task) {
	from := js.job(t.Job)
	if from == nil || from.Name != "" {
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
			if old.Name == "" && old.Leader == j.Leader && old.ID >= from.ID && old.ID < j.ID {
				j.join(old)
				js.removeJob(old.ID)
			}
		}
		return
	}
}

// begun returns the tasks that the agent in pane was handed and has not done, the newest first.
func (js *Jobs) begun(pane PaneID) []Task {
	var out []Task
	for _, t := range slices.Backward(js.Tasks()) {
		if pane != 0 && t.Agent.Pane == pane && t.State != TaskDone && !t.Begun.IsZero() {
			out = append(out, t)
		}
	}
	return out
}

// ref is what floe types for a task in floe task done and stuck, quoted for a shell. It is the
// number, as the agent can have another task of that name, or get one later.
func (t Task) ref() string { return shellQuote(t.number()) }

func (t Task) number() string { return fmt.Sprintf("#%d", t.ID) }

// meant finds the task that the agent in pane says something of.
func (js *Jobs) meant(pane PaneID, name string) (Task, error) {
	open := js.begun(pane)
	var can []Task // be meant
	for _, t := range open {
		switch {
		case name != "" && t.number() == name:
			return t, nil
		case name != "" && t.Name == name, name == "" && js.handed[pane] == t.ID:
			can = append(can, t)
		}
	}
	if name == "" && len(can) > 0 {
		// An older one is worked on again once its check failed, and then either can be meant.
		for _, t := range open {
			if t.ID != can[0].ID && t.State == TaskWorking {
				can = append(can, t)
			}
		}
	}
	if len(can) == 1 {
		return can[0], nil
	}
	if len(can) > 1 {
		var which strings.Builder
		for _, t := range can {
			fmt.Fprintf(&which, "\n--task %s is %q, which is %s", t.ref(), t.Name, t.State)
		}
		return Task{}, fmt.Errorf("this window's agent has %d tasks that this can be about: say which one, by its number:%s", len(can), which.String())
	}
	switch {
	case name != "" && js.any(func(t Task) bool { return pane != 0 && t.Agent.Pane == pane && t.Name == name && t.State != TaskDone }):
		return Task{}, fmt.Errorf("the task %q has not begun", name)
	case name != "":
		return Task{}, fmt.Errorf("this window's agent has no task %q that is not done", name)
	case len(open) == 0:
		return Task{}, errors.New("this window's agent has no task that is not done")
	}
	return Task{}, fmt.Errorf("the task this window's agent was last given is done or was dropped. If you mean the one before, %q, which is %s, say so: floe task done --task %s \"REPORT\"",
		open[0].Name, open[0].State, open[0].ref())
}

// Drop forgets a task. The agent in pane from can drop only those it gave.
func (js *Jobs) Drop(name string, from Party, now time.Time) (Task, error) {
	t, err := js.Find(name, from.Pane)
	if err != nil {
		return Task{}, err
	}
	job := js.job(t.Job)
	if !from.IsUser() && !sameParty(job.Leader, from) {
		return Task{}, fmt.Errorf("only whoever gave the task %q can drop it", name)
	}
	if o, waits := js.waiter(t, 0); waits {
		return Task{}, fmt.Errorf("the task %q waits for %q: drop that first", o.Name, name)
	}
	job.decided(t, from, Decided{How: DroppedIt}, now)
	job.drop(t, now)
	js.tidy(job)
	return t, nil
}

// tidy forgets a job that was nothing but its tasks, if none is left.
func (js *Jobs) tidy(j *Job) {
	if j.Name == "" && len(j.Tasks) == 0 {
		js.removeJob(j.ID)
	}
}

func (js *Jobs) removeJob(id JobID) {
	if j := js.job(id); j != nil && j.Sandbox {
		js.noteSandboxed(j.Name)
	}
	js.jobs = slices.DeleteFunc(js.jobs, func(j *Job) bool { return j.ID == id })
}

// FindJob returns the newest job with that title, first of those with that as their
// name, then of those that the agent in pane from leads, then of those that it has a
// task in.
func (js *Jobs) FindJob(name string, from PaneID) (Job, error) {
	for _, j := range js.jobs {
		if j.Number() == name {
			return j.copy(), nil
		}
	}
	near := func(j *Job) int {
		switch {
		case j.Name != "":
			return 3
		case from == 0:
			return 0
		case j.Leader.Pane == from:
			return 2
		case j.employs(from):
			return 1
		}
		return 0
	}
	var best *Job
	for _, j := range js.jobs {
		if j.Title() == name && (best == nil || near(j) >= near(best)) {
			best = j
		}
	}
	if best == nil {
		return Job{}, fmt.Errorf("%w %q: floe job list shows those there are", ErrNoJob, name)
	}
	return best.copy(), nil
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
	if !j.changeableBy(from) {
		return Job{}, fmt.Errorf("only its leader or the user can drop the job %q", name)
	}
	if !from.IsUser() && j.Guarded() {
		return Job{}, fmt.Errorf("what the job %q is held to is not an agent's to change, so only the user can drop it, as an agent could begin it again with less: ask the user to run floe job drop %s themselves. floe task drop still forgets a task of it", name, shellQuote(name))
	}
	if err := js.ambiguous(j, name, from); err != nil {
		return Job{}, err
	}
	for _, t := range j.Tasks {
		if o, waits := js.waiter(t, j.ID); waits {
			return Job{}, fmt.Errorf("the task %q of another job waits for %q: drop that first", o.Name, t.Name)
		}
	}
	js.removeJob(j.ID)
	return j, nil
}

// ambiguous says why the user cannot mean a job by a name that several agents' windows have.
func (js *Jobs) ambiguous(j Job, name string, from Party) error {
	if from.IsUser() && slices.ContainsFunc(js.jobs, func(o *Job) bool {
		return j.Name == "" && o.Name == "" && o.Title() == name && o.Leader != j.Leader
	}) {
		return fmt.Errorf("several agents lead a job called %q, after their windows: rename a window to tell them apart", name)
	}
	return nil
}

// DropEither forgets what FindEither finds: a job, or else a task, which it returns then.
func (js *Jobs) DropEither(name string, from Party, now time.Time) (Job, *Task, error) {
	if _, t, _ := js.FindEither(name, from.Pane); t != nil {
		dropped, err := js.Drop(name, from, now)
		return Job{}, &dropped, err
	}
	j, err := js.DropJob(name, from)
	return j, nil, err
}

// waiter returns a task that cannot start as t is not done yet, and that is not of
// the job except.
func (js *Jobs) waiter(t Task, except JobID) (Task, bool) {
	if t.State == TaskDone {
		return Task{}, false
	}
	return js.first(func(o Task) bool { return o.Job != except && o.State == TaskWaiting && slices.Contains(o.After, t.ID) })
}

// Hear says that whoever gave the task knows of its state since then.
func (js *Jobs) Hear(id TaskID, since time.Time) {
	if t := js.at(id); t != nil && t.Since.Equal(since) {
		t.Heard = true
	}
}

// News returns the tasks that the agent in pane gave and has yet to be told of, but for
// those of a paused job.
func (js *Jobs) News(pane PaneID) []Task {
	var out []Task
	for _, o := range js.ordered() {
		if t := o.task; o.job.Leader.Pane == pane && !o.job.Paused() && o.job.newsOf(*t) {
			out = append(out, *t)
		}
	}
	return out
}

// Finished returns the jobs with a name that the agent in pane leads and has yet to be
// told are over: all tasks are done, and the check passed or failed. A paused one is not
// among them.
func (js *Jobs) Finished(pane PaneID) []Job {
	var out []Job
	for _, j := range js.jobs {
		if j.Leader.Pane == pane && !j.Paused() && j.untold() {
			out = append(out, j.copy())
		}
	}
	return out
}

// Tell says that the leader of a job knows that it is over as told has it, if it still is.
func (js *Jobs) Tell(told Job) {
	if j := js.job(told.ID); j != nil {
		j.tell(told)
	}
}

// Rename has the parties called what call says their windows are called now.
func (js *Jobs) Rename(call func(PaneID) (Party, bool)) {
	for _, j := range js.jobs {
		j.rename(call)
	}
}

// Closed says that the window with pane has closed. A task being checked or reviewed
// can be done all the same.
func (js *Jobs) Closed(pane PaneID, now time.Time) {
	delete(js.handed, pane)
	in := js.place(pane)
	for _, j := range js.jobs {
		j.parties(func(p *Party) {
			if p.Pane == pane {
				p.Left = in
			}
		})
		j.closed(pane, js, now)
	}
}

// prune forgets the oldest tasks that are over and that nothing waits for, and any
// job whose last task that was.
// What was given from inside a sandbox has a limit of its own, so that no sandbox pushes
// the user's tasks out by giving and ending many.
func (js *Jobs) prune() {
	js.pruneOf(false, maxTasks)
	js.pruneOf(true, maxInsideTasks)
}

func (js *Jobs) pruneOf(inside bool, most int) {
	if js.inside(inside) <= most {
		return
	}
	for _, t := range js.Tasks() {
		j := js.job(t.Job)
		if t.Inside != inside || j == nil || !j.expendable(t, js.needed) {
			continue
		}
		if j.Name != "" {
			js.removeJob(j.ID)
		} else {
			j.forget(t.ID)
			js.tidy(j)
		}
		if js.inside(inside) <= most {
			return
		}
	}
}

// needed reports whether a task that is not over comes after t.
func (js *Jobs) needed(t Task) bool {
	return js.any(func(o Task) bool { return slices.Contains(o.After, t.ID) && !o.Over() })
}

// Scope returns what a task may change.
func (js *Jobs) Scope(t Task) Scope { return ScopeIn(t, js.List()) }

// awaited reports whether a task that is limited in what it may change comes after
// this one, so that floe has to note where this one's branch is once it is done.
func (js *Jobs) awaited(t Task) bool {
	return js.any(func(o Task) bool {
		return o.ID != t.ID && o.State != TaskDone && js.Scope(o).Limits() &&
			slices.ContainsFunc(o.before(js), func(b Task) bool { return b.ID == t.ID })
	})
}

// repo is the folder of the job of a task, or of the job whose worktree a task that was
// given by hand works in.
func (js *Jobs) repo(t Task) string {
	if dir := js.jobOf(t).Dir; dir != "" {
		return dir
	}
	for _, j := range slices.Backward(js.jobs) {
		if j.Dir != "" && j.worksIn(t.Worktree, t.Dir) {
			return j.Dir
		}
	}
	return ""
}

func (js *Jobs) newCheck() CheckID {
	js.lastCheck++
	return js.lastCheck
}

// NewRun returns the number for a run of a check, or a request to git, that is for no
// task or job yet: what a job takes before it begins.
func (js *Jobs) NewRun() CheckID { return js.newCheck() }

// BaseRequest asks for the commit that a task is about to begin from.
func (js *Jobs) BaseRequest(t Task) TreeRequest {
	return TreeRequest{ID: js.newCheck(), Kind: TreeHead, Dir: t.Dir, Repo: js.repo(t), Sandbox: t.Sandbox}
}

// Ground takes what git says of the worktree of a task that is about to be handed to its
// agent, and reports whether it can be.
func (js *Jobs) Ground(id TaskID, r TreeResult, now time.Time) bool {
	t := js.at(id)
	return t != nil && t.ground(r, js.Scope(*t).Limits(), now)
}

// ToScope returns the requests to git that have to be running now: those of the reviews,
// and one for each task whose agent says it is done and that floe has yet to look at.
func (js *Jobs) ToScope() []TreeRequest {
	var reviews, scopes []TreeRequest
	for _, o := range js.running() {
		if r, ok := o.task.scratchRequest(js); ok {
			reviews = append(reviews, r)
		}
		if r, ok := o.task.scopeRequest(js); ok {
			scopes = append(scopes, r)
		}
	}
	return append(reviews, scopes...)
}

// Scoped takes what a task changed, and reports false if that does not count any more, as
// Checked does.
func (js *Jobs) Scoped(r TreeResult, now time.Time) bool {
	return r.ID != 0 && slices.ContainsFunc(js.jobs, func(j *Job) bool { return j.scopeEnded(r, js, now) })
}

// Scratched takes the checkout that git made for a review, and reports false if that
// does not count any more, as Checked does: the folder is then to go.
func (js *Jobs) Scratched(r TreeResult, now time.Time) bool {
	return r.ID != 0 && slices.ContainsFunc(js.jobs, func(j *Job) bool { return j.scratched(r, js, now) })
}

// Discard asks for the folder of a checkout that floe made for a review to be removed.
func (js *Jobs) Discard(dir string) TreeRequest {
	return TreeRequest{ID: js.newCheck(), Kind: TreeDiscard, Dir: dir}
}

// ToCheck returns the checks that have to be running now. Those of jobs whose tasks
// are all done begin with this, and begun is set if any did.
func (js *Jobs) ToCheck() (checks []Check, begun bool) {
	for _, o := range js.running() {
		if c, ok := o.job.check(*o.task); ok {
			checks = append(checks, c)
		}
	}
	for _, j := range js.jobs {
		if j.Paused() {
			continue
		}
		if c, began, ok := j.ownCheck(js); ok {
			checks, begun = append(checks, c), begun || began
		}
	}
	return checks, begun
}

// Checked takes what came of a check, and reports false if that does not count any
// more: what it was for was dropped, given again, changed or said to be done anew.
func (js *Jobs) Checked(end CheckEnd, now time.Time) bool {
	return end.ID != 0 && slices.ContainsFunc(js.jobs, func(j *Job) bool { return j.checkEnded(end, js, now) })
}

// ToldFailure says that the agent of a task knows how its check failed, if that is
// still the last time that it did.
func (js *Jobs) ToldFailure(told Task) {
	if t := js.at(told.ID); t != nil && t.Tries == told.Tries {
		t.Untold = false
	}
}

// TurnFailed says that the turn of the agent at work on a task failed. The task is tried
// again later, or stops. It returns what is to be done about that.
func (js *Jobs) TurnFailed(id TaskID, f TurnFailure, roll float64, now time.Time) []Action {
	j, t := js.find(id)
	if t == nil {
		return nil
	}
	if j.turnFailed(t, f, roll, now); t.Retrying() {
		return look(t.retryLook(now))
	}
	return nil
}

// CallOffRetry has floe not ask the agent of a task to go on, as someone has. That takes
// none of its tries.
func (js *Jobs) CallOffRetry(id TaskID) {
	if t := js.at(id); t != nil {
		t.callOffRetry()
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
	return t != nil && t.turnWentWell()
}

// Minded returns the panes whose agents are at a task of a job with a name that is not
// over. If a turn of theirs fails, that is for the job to deal with first, unless it is paused.
func (js *Jobs) Minded() map[PaneID]bool {
	out := make(map[PaneID]bool)
	for _, o := range js.running() {
		if t := o.task; o.job.Name != "" && t.Agent.Pane != 0 && (t.State == TaskWorking || t.Awaiting()) {
			out[t.Agent.Pane] = true
		}
	}
	return out
}

// Awaited returns the panes whose agents have said that their task is done and have yet to
// hear what came of that: TaskChecking while floe looks at what the task changed or runs
// its check, TaskReviewing while it is reviewed, and TaskWorking once floe has only to
// tell them that it is not done. Those of a paused job hear nothing for now, and so rest.
func (js *Jobs) Awaited() map[PaneID]TaskState {
	out := make(map[PaneID]TaskState)
	for _, o := range js.running() {
		switch t := o.task; {
		case t.Agent.Pane == 0:
		case t.Awaiting():
			out[t.Agent.Pane] = t.State
		case t.State == TaskWorking && t.Untold && !t.Retrying() && out[t.Agent.Pane] == TaskWaiting:
			out[t.Agent.Pane] = TaskWorking
		}
	}
	return out
}

// Scratches returns the folders of the checkouts that reviews still need. Any other
// that floe made is to go.
func (js *Jobs) Scratches() map[string]bool {
	out := make(map[string]bool)
	for _, j := range js.jobs {
		for _, dir := range j.scratches() {
			out[dir] = true
		}
	}
	return out
}

// Reviewers returns the panes of the reviewers whose reviews go on, and of those that
// wait to confirm a finding of theirs that counted: such a one stays until its task is
// done or dropped. The window of any other that floe opened is to close.
func (js *Jobs) Reviewers() map[PaneID]bool {
	out := make(map[PaneID]bool)
	for _, j := range js.jobs {
		for _, pane := range j.reviewers() {
			out[pane] = true
		}
	}
	return out
}

// ReviewerOpened says that a window was opened for the agent that is to review a task.
func (js *Jobs) ReviewerOpened(id TaskID, reviewer Party, now time.Time) {
	if j, t := js.find(id); t != nil {
		j.reviewerOpened(t, reviewer, now)
	}
}

// ReviewerKept says that the reviewer whose finding counted before reviews the task
// again, in its window, and reports whether it does.
func (js *Jobs) ReviewerKept(id TaskID, now time.Time) bool {
	t := js.at(id)
	return t != nil && t.reviewerKept(now)
}

// ReviewerGone says that nothing is to come of the reviewer that waited to confirm a
// finding of a task, as no agent runs in its window any more.
func (js *Jobs) ReviewerGone(id TaskID) {
	if t := js.at(id); t != nil {
		t.finderGone()
	}
}

// ReviewerTold says that the reviewer of a task was typed what round has it yet to hear.
func (js *Jobs) ReviewerTold(id TaskID, round ReviewRound) {
	if t := js.at(id); t != nil {
		t.reviewerTold(round)
	}
}

// ReviewerReminded says that the reviewer of a task was told that it has yet to end.
func (js *Jobs) ReviewerReminded(id TaskID) {
	if t := js.at(id); t != nil && t.State == TaskReviewing {
		t.Round.Reminded = true
	}
}

// ReviewerFailed says that nothing is to come of the reviewer of a task, and why. With
// again another is opened in its place, unless that was the last.
func (js *Jobs) ReviewerFailed(id TaskID, why string, again bool, now time.Time) {
	if t := js.at(id); t != nil {
		t.reviewerFailed(why, again, js, now)
	}
}

// Review takes the verdict of the reviewer in a pane.
func (js *Jobs) Review(pane PaneID, v Verdict, now time.Time) (Task, error) {
	for _, j := range js.jobs {
		if t := j.reviewedBy(pane); t != nil {
			return t.review(v, js, now)
		}
	}
	return Task{}, errors.New("this window reviews no task: floe task pass and floe task fail are for the agent that floe opened to review one")
}

// Brief is what floe types into an agent to hand it a task.
func (js *Jobs) Brief(t Task) string {
	return js.jobOf(t).brief(t, js)
}

// Reminder is what floe types into an agent that rests with its task open.
func (js *Jobs) Reminder(t Task) string { return t.reminder() }

// Setback is what floe types into an agent whose task is not done, as its check failed.
func (js *Jobs) Setback(t Task) string { return t.setback(js) }

// Resumption is what floe types into an agent that is to go on after a turn that failed.
func (js *Jobs) Resumption(t Task) string { return t.resumption(js) }

// ReviewBrief is what floe types into the agent that reviews a task.
func (js *Jobs) ReviewBrief(t Task) string { return js.jobOf(t).reviewBrief(t, js.Scope(t)) }

// ReviewNote is what floe types into a reviewer that has yet to hear that its last
// finding did not count.
func (js *Jobs) ReviewNote(t Task) string { return t.reviewNote(js.Scope(t)) }

// ReviewReminder is what floe types into a reviewer that rests without having ended.
func (js *Jobs) ReviewReminder(t Task) string { return t.reviewReminder(js.Scope(t)) }

// Answered notes that the agent by answered what the agent of a task asked, and reports
// whether the task is still part of a job, which then keeps that.
func (js *Jobs) Answered(task TaskID, by Party, asked heard.Heard[*Question], answers []Answer, now time.Time) bool {
	j, t := js.find(task)
	if t == nil || !asked.Any() {
		return false
	}
	items := []AnsweredItem{{Text: unnamed}}
	if q, ok := asked.Within(heard.Nowhere); ok {
		items = answered(q, answers)
	}
	j.answered(Answered{At: now, Task: t.Name, Asker: t.Agent.known(), By: by.known(), Items: items})
	return true
}
