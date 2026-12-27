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

// JobPlan is what applying a JobSpec comes to, worked out before anything is done.
type JobPlan struct {
	// Job is the open one that is updated, or 0 if a new one begins.
	Job JobID
	// Dir is that job's folder, or "".
	Dir string
	// Leader is set if the spec's leader is to be opened.
	Leader bool
	// Added and Changed name tasks of the spec, and Moved those of Changed that need
	// another agent than the one opened for them.
	Added, Changed, Moved []string
	// Left names the job's tasks that the spec does not have. They stay as they are.
	Left []string
	// Reworded is set if the job's own goal or check changes.
	Reworded bool
}

// Equal reports whether both come to the same.
func (p JobPlan) Equal(o JobPlan) bool { return reflect.DeepEqual(p, o) }

// Opens names the tasks that need an agent opened for them.
func (p JobPlan) Opens() []string { return slices.Concat(p.Added, p.Moved) }

// Changes reports whether there is anything to do.
func (p JobPlan) Changes() bool {
	return p.Job == 0 || p.Leader || p.Reworded || len(p.Added)+len(p.Changed) > 0
}

// Seat is an agent that was opened for a job, and the folder that it works in.
type Seat struct {
	Agent Party
	Dir   string
}

// Seats are the agents opened for what a JobPlan needs.
type Seats struct {
	// Dir is the folder of a job that begins.
	Dir    string
	Leader Seat
	// Tasks are by the names of the tasks.
	Tasks map[string]Seat
}

// Plan works out what it takes for from to apply a spec, and refuses what cannot be
// done as a whole. With lead, from is to lead the job.
func (js *Jobs) Plan(spec JobSpec, from Party, lead bool) (JobPlan, error) {
	if mistakes := spec.Validate(); len(mistakes) > 0 {
		errs := make([]error, len(mistakes))
		for i, m := range mistakes {
			errs[i] = errors.New(m.Text)
		}
		return JobPlan{}, errors.Join(errs...)
	}
	if lead && from.IsUser() {
		return JobPlan{}, errors.New("only an agent can lead a job, and there is none in this window: leave out --lead, or name one to open as leader in the file")
	}
	if own, ok := js.working(from.Pane); ok && !from.IsUser() {
		return JobPlan{}, fmt.Errorf("an agent cannot apply a job while it works on a task, which is %q: do it yourself, or say what is missing with floe task stuck", own.Name)
	}
	job, open := js.openJob(spec.Name)
	if !open {
		plan := JobPlan{Leader: !lead && len(spec.Leader) > 0}
		for _, t := range spec.Tasks {
			plan.Added = append(plan.Added, t.Name)
		}
		return plan, nil
	}
	if !from.IsUser() && !js.sameParty(job.Leader, from) {
		return JobPlan{}, fmt.Errorf("there is a job %q already that is not done, and only its leader or the user can change it: pick another name", spec.Name)
	}
	plan := JobPlan{
		Job: job.ID, Dir: job.Dir,
		Leader: job.Leader.IsUser() && len(spec.Leader) > 0,
		// A leader who plans the tasks may not think of the check, which so stays.
		Reworded: CleanAnswer(spec.Goal) != job.Goal || spec.Check != "" && spec.Check != job.Check,
	}
	var refused []error
	for _, ts := range spec.Tasks {
		t, ok := js.taskIn(job.ID, ts.Name)
		if !ok {
			plan.Added = append(plan.Added, ts.Name)
			continue
		}
		fields := js.differs(t, ts)
		switch {
		case len(fields) == 0:
			continue
		case t.State != TaskWaiting:
			refused = append(refused, fmt.Errorf("the task %q is %s, so its %s cannot change any more: put back what it was, which floe task show %s prints, and add a task for what is new",
				t.Name, t.State, strings.Join(fields, " and "), shellQuote(t.Name)))
			continue
		case slices.Contains(fields, "agent") || slices.Contains(fields, "worktree"):
			plan.Moved = append(plan.Moved, t.Name)
		}
		plan.Changed = append(plan.Changed, t.Name)
	}
	if len(refused) > 0 {
		return JobPlan{}, errors.Join(refused...)
	}
	for _, t := range job.Tasks {
		if !slices.ContainsFunc(spec.Tasks, func(ts TaskSpec) bool { return ts.Name == t.Name }) {
			plan.Left = append(plan.Left, t.Name)
		}
	}
	return plan, nil
}

// openJob finds a job that was given that name and is not all done.
func (js *Jobs) openJob(name string) (Job, bool) {
	for _, j := range slices.Backward(js.jobs) {
		if j.Name == name {
			if j = js.whole(j); !j.AllDone() {
				return j, true
			}
		}
	}
	return Job{}, false
}

// taskIn returns the newest task of that name in a job.
func (js *Jobs) taskIn(job JobID, name string) (Task, bool) {
	for _, t := range slices.Backward(js.tasks) {
		if t.Job == job && t.Name == name {
			return t, true
		}
	}
	return Task{}, false
}

// differs names the fields of a job file in which a task is not as spec has it. What
// starts the agent of a task given by hand is not known, and so not compared.
func (js *Jobs) differs(t Task, spec TaskSpec) []string {
	var out []string
	add := func(field string, differs bool) {
		if differs {
			out = append(out, field)
		}
	}
	add("agent", t.Command != nil && !slices.Equal(t.Command, spec.Agent))
	add("prompt", t.Prompt != CleanAnswer(spec.Prompt))
	add("after", !js.comesAfter(t, spec.After))
	add("check", t.Check != spec.Check)
	add("retry", t.Retry.Max() != spec.Retry.Max())
	add("worktree", t.Command != nil && t.Worktree != spec.Worktree)
	return out
}

// comesAfter reports whether a task waits for those names and no others. One that was
// dropped since it was done has no name to compare, but counts.
func (js *Jobs) comesAfter(t Task, names []string) bool {
	rest := make(map[string]bool, len(names))
	for _, name := range names {
		rest[name] = true
	}
	gone := 0
	for _, id := range t.After {
		switch first, ok := js.Task(id); {
		case !ok:
			gone++
		case !rest[first.Name]:
			return false
		default:
			delete(rest, first.Name)
		}
	}
	return len(rest) == gone
}

// Apply does what Plan said, all of it or nothing, with the agents opened for it.
func (js *Jobs) Apply(spec JobSpec, from Party, lead bool, seats Seats, now time.Time) (Job, error) {
	plan, err := js.Plan(spec, from, lead)
	if err != nil {
		return Job{}, err
	}
	for _, name := range plan.Opens() {
		if _, ok := seats.Tasks[name]; !ok {
			return Job{}, fmt.Errorf("no agent was opened for the task %q", name)
		}
	}
	if plan.Leader && seats.Leader.Agent.IsUser() {
		return Job{}, errors.New("no agent was opened to lead the job")
	}

	id := plan.Job
	if id == 0 {
		js.lastJob++
		id = js.lastJob
		js.jobs = append(js.jobs, Job{ID: id, Name: spec.Name, Dir: seats.Dir})
		if lead {
			js.jobs[len(js.jobs)-1].Leader = from
		}
	}
	job := &js.jobs[slices.IndexFunc(js.jobs, func(j Job) bool { return j.ID == id })]
	job.Goal = CleanAnswer(spec.Goal)
	job.Check = cmp.Or(spec.Check, job.Check)
	if plan.Leader {
		job.Leader = seats.Leader.Agent
	}
	for _, ts := range spec.Tasks {
		if slices.Contains(plan.Added, ts.Name) {
			js.lastTask++
			js.tasks = append(js.tasks, Task{ID: js.lastTask, Name: ts.Name, Job: id, State: TaskWaiting, Since: now, Given: now})
		}
	}
	for _, ts := range spec.Tasks {
		added := slices.Contains(plan.Added, ts.Name)
		if !added && !slices.Contains(plan.Changed, ts.Name) {
			continue
		}
		found, _ := js.taskIn(id, ts.Name)
		t := js.at(found.ID)
		t.Prompt, t.Check, t.Retry = CleanAnswer(ts.Prompt), ts.Check, ts.Retry
		t.After = nil
		for _, name := range ts.After {
			if first, _ := js.taskIn(id, name); !slices.Contains(t.After, first.ID) {
				t.After = append(t.After, first.ID)
			}
		}
		if seat, ok := seats.Tasks[ts.Name]; ok && (added || slices.Contains(plan.Moved, ts.Name)) {
			t.Agent, t.Dir = seat.Agent, seat.Dir
			t.Command, t.Worktree = slices.Clone(ts.Agent), ts.Worktree
		}
	}
	js.prune()
	done, _ := js.Job(id)
	return done, nil
}
