package domain

import (
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

// JobPlan is what applying a JobSpec comes to, worked out before anything is done.
type JobPlan struct {
	// Job is the one that is updated, or 0 if a new one begins.
	Job JobID
	// Dir is that job's folder, or "".
	Dir string
	// Leader is set if the spec's leader is to be opened.
	Leader bool
	// Lead is set if whoever applies the spec takes over from a leader that is gone.
	Lead bool
	// Added and Changed name tasks of the spec, and Moved those of Changed that need
	// another agent than the one opened for them.
	Added, Changed, Moved []string
	// Left names the job's tasks that the spec does not have. They stay as they are.
	Left []string
	// Reworded is set if the job's own goal or criteria change.
	Reworded bool
	// Refrozen is set if what the job has frozen changes.
	Refrozen bool
	// Decided is set if what the job has as settled changes.
	Decided bool
	// Sets says whose the job's criteria, frozen paths and decisions become: NoAuthor
	// for each that stays whose it was.
	Sets Authors
	// Adopted names those of them that the user makes their own as they are, by applying
	// a file that has what an agent set, or what nobody is known to have.
	Adopted []string
	// Prove names the criteria whose checks have to be tried before anything is applied,
	// as they say what those do before the job's work.
	Prove []string
	// Recheck is set if all tasks are done, and the job's check runs again.
	Recheck bool
	// Sandbox is set if the job is in a sandbox once this is applied. floe then makes the
	// worktrees of its tasks and tries its checks itself, in the sandbox.
	Sandbox bool
}

// Equal reports whether both come to the same. The last task can be done at any time,
// which is no change of plan.
func (p JobPlan) Equal(o JobPlan) bool {
	p.Recheck = o.Recheck
	return reflect.DeepEqual(p, o)
}

// Opens names the tasks that need an agent opened for them.
func (p JobPlan) Opens() []string { return slices.Concat(p.Added, p.Moved) }

// Changes reports whether there is anything to do.
func (p JobPlan) Changes() bool {
	return p.Job == 0 || p.Leader || p.Lead || p.Reworded || p.Refrozen || p.Decided || len(p.Adopted) > 0 || p.Recheck || len(p.Added)+len(p.Changed) > 0
}

// Refuted says which checks that the plan is to be proven by did not do, when they were
// tried, what the spec says they do before the work. trials are by the names of their criteria.
func (p JobPlan) Refuted(spec JobSpec, trials map[string]Trial) error {
	var refuted []error
	for _, name := range p.Prove {
		c, _ := spec.Criterion(name)
		if text := c.Refuted(trials[name]); text != "" {
			refuted = append(refuted, errors.New(strings.TrimRight(text, "\n")))
		}
	}
	return errors.Join(refuted...)
}

// Seat is an agent that was opened for a job, and the folder that it works in.
type Seat struct {
	Agent Party
	Dir   string
	// Args is how it was started: its program as it was found, and the arguments.
	Args []string
}

// Seats are the agents opened for what a JobPlan needs.
type Seats struct {
	// Dir is the folder of a job that begins.
	Dir    string
	Leader Seat
	// Tasks are by the names of the tasks.
	Tasks map[string]Seat
	// Reviewers are how to start those of the tasks that have one, by the names of the
	// tasks: each program as it was found, and its arguments.
	Reviewers map[string][]string
	// Sandbox is set if the job is in a sandbox, as Jobs.InSandbox said, and Inside if it
	// is applied from inside one.
	Sandbox, Inside bool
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
		return JobPlan{}, fmt.Errorf("an agent cannot apply a job while it works on a task, which is %q: do it yourself, or say what is missing with floe task stuck --task %s", own.Name, own.ref())
	}
	job := js.named(spec.Name)
	if job == nil {
		if lead {
			if err := js.mayStart(from); err != nil {
				return JobPlan{}, err
			}
		}
		return firstPlan(spec, from, lead), nil
	}
	takeOver := lead && job.Orphaned()
	if !job.changeableBy(from) && !takeOver {
		return JobPlan{}, fmt.Errorf("there is a job %q already, and only its leader or the user can change it: pick another name", spec.Name)
	}
	if takeOver {
		if err := js.mayStart(from); err != nil {
			return JobPlan{}, err
		}
	}
	plan, err := job.plan(spec, from, takeOver, js)
	if err != nil {
		return JobPlan{}, err
	}
	if plan.Recheck || len(plan.Added)+len(plan.Changed) > 0 {
		if err := js.mayReopen(job); err != nil {
			return JobPlan{}, err
		}
	}
	return plan, nil
}

// Handing refuses a plan that changes a task which floe is typing to its agent at this moment.
// typing says whether it types something for the agent in a pane.
func (js *Jobs) Handing(plan JobPlan, typing func(PaneID) bool) error {
	j := js.job(plan.Job)
	if j == nil {
		return nil
	}
	for _, t := range j.Tasks {
		if t.State == TaskWaiting && typing(t.Agent.Pane) && slices.Contains(plan.Changed, t.Name) {
			return fmt.Errorf("floe is just handing the task %q to its agent, so it cannot change any more", t.Name)
		}
	}
	return nil
}

// firstPlan is what it takes to begin a job from a spec.
func firstPlan(spec JobSpec, from Party, lead bool) JobPlan {
	plan := JobPlan{Leader: !lead && len(spec.Leader) > 0}
	_, has, _ := Job{}.held(spec)
	for i, whose := range plan.Sets.each() {
		if has[i] {
			*whose = from.author()
		}
	}
	for _, t := range spec.Tasks {
		plan.Added = append(plan.Added, t.Name)
	}
	for _, c := range spec.criteria() {
		if c.Before != BeforeAny {
			plan.Prove = append(plan.Prove, c.Name)
		}
	}
	return plan
}

// plan works out what it takes for from to apply a spec to the job, which it may, and
// refuses what cannot be done. With takeOver, from is to lead the job from now on.
func (j *Job) plan(spec JobSpec, from Party, takeOver bool, out outside) (JobPlan, error) {
	names, has, differs := j.held(spec)
	if !from.IsUser() {
		if err := j.overreach(spec); err != nil {
			return JobPlan{}, err
		}
	}
	plan := JobPlan{
		Job: j.ID, Dir: j.Dir,
		Leader: j.Leader.IsUser() && len(spec.Leader) > 0,
		Lead:   takeOver,
		// A leader who plans the tasks may not think of the criteria, which so stay.
		Reworded: CleanAnswer(spec.Goal) != j.Goal || differs[0],
		// Nor of what is frozen or settled.
		Refrozen: differs[1],
		Decided:  differs[2],
	}
	// What the user applies is the user's, also if an agent wrote it first.
	if from.IsUser() {
		for i, whose := range j.Authors.each() {
			if !has[i] || !differs[i] && *whose == ByUser {
				continue
			}
			*plan.Sets.each()[i] = ByUser
			if !differs[i] {
				plan.Adopted = append(plan.Adopted, names[i])
			}
		}
	}
	var refused []error
	for _, c := range spec.criteria() {
		switch {
		case c.Before == BeforeAny, slices.ContainsFunc(j.Criteria, func(o Criterion) bool { return o.sameCheck(c) }):
		case j.worked():
			refused = append(refused, fmt.Errorf("%s is new or has changed, and the job's work has begun, so floe cannot try it before that any more: take out its before, or begin the job again with floe job drop %s",
				c.Called(), shellQuote(j.Name)))
		default:
			plan.Prove = append(plan.Prove, c.Name)
		}
	}
	frozen := len(j.Frozen) > 0 || len(spec.Frozen) > 0
	// seated is for a task that comes to a worktree. Where another of the job works or
	// did, it is charged with what that one changed, which floe has to know the start of.
	seated := func(ts TaskSpec) {
		if ts.Worktree == "" {
			return
		}
		_, by := j.footing(ts.Name, ts.Worktree)
		limited := frozen || len(ts.Touches) > 0 || slices.ContainsFunc(j.Tasks, func(o Task) bool {
			return o.Name != ts.Name && o.Worktree == ts.Worktree && len(o.Touches) > 0
		})
		switch {
		case by == nil || !limited:
		case by.Begun.IsZero():
			refused = append(refused, fmt.Errorf("the task %q is to work in the worktree %s, which the task %q has, and that has not begun: if this one takes its place, drop that first with floe task drop %s, or else give this one a branch of its own", ts.Name, ts.Worktree, by.Name, shellQuote(by.Name)))
		default:
			refused = append(refused, fmt.Errorf("the task %q is to work in the worktree %s, where the task %q works or did, and floe does not know which commit that began from, so it could not tell what was changed there: give the task a branch of its own", ts.Name, ts.Worktree, by.Name))
		}
	}
	for _, ts := range spec.Tasks {
		t := j.task(ts.Name)
		if t == nil {
			if ts.Worktree == "" && len(j.Frozen) > 0 {
				refused = append(refused, fmt.Errorf("the task %q has no worktree, and the job has frozen paths, so floe has to tell what each task changed, which it can only in a git worktree of its own: add worktree: BRANCH", ts.Name))
			}
			seated(ts)
			plan.Added = append(plan.Added, ts.Name)
			continue
		}
		fields := t.differs(ts, out)
		switch {
		case len(fields) == 0:
			continue
		case !t.changeable():
			refused = append(refused, fmt.Errorf("the task %q is %s, so its %s cannot change any more: put back what it was, which floe task show %s prints, and add a task under another name for what is new",
				t.Name, t.State, strings.Join(fields, " and "), shellQuote(t.Name)))
			continue
		case !from.IsUser() && t.Reviews.Unanswered() && (slices.Contains(fields, "check") || slices.Contains(fields, "review")):
			held := slices.DeleteFunc(fields, func(field string) bool { return field != "check" && field != "review" })
			refused = append(refused, fmt.Errorf("a finding counted against the task %q, and no reviewer has passed it since, so no agent can change its %s: put back what floe task show %s prints, and apply the file again. For the change itself the user has to apply it, in a window without an agent: floe job apply FILE",
				t.Name, strings.Join(held, " and "), shellQuote(t.Name)))
			continue
		// What stopped lost its agent, or has none that can be told from another.
		case t.State == TaskStopped || slices.Contains(fields, "agent") || slices.Contains(fields, "worktree"):
			seated(ts)
			plan.Moved = append(plan.Moved, t.Name)
		}
		plan.Changed = append(plan.Changed, t.Name)
	}
	if len(refused) > 0 {
		return JobPlan{}, errors.Join(refused...)
	}
	checks := j.HasChecks()
	if len(spec.criteria()) > 0 {
		checks = slices.ContainsFunc(spec.criteria(), func(c CriterionSpec) bool { return c.Check != "" })
	}
	plan.Recheck = len(plan.Added) == 0 && j.AllDone() && checks
	for _, t := range j.Tasks {
		if !slices.ContainsFunc(spec.Tasks, func(ts TaskSpec) bool { return ts.Name == t.Name }) {
			plan.Left = append(plan.Left, t.Name)
		}
	}
	return plan, nil
}

// named finds the job that was given that name, done or not, or is nil.
func (js *Jobs) named(name string) *Job {
	for _, j := range slices.Backward(js.jobs) {
		if j.Name == name {
			return j
		}
	}
	return nil
}

// task finds the job's newest task of that name, or is nil.
func (j *Job) task(name string) *Task {
	for i := range slices.Backward(j.Tasks) {
		if j.Tasks[i].Name == name {
			return &j.Tasks[i]
		}
	}
	return nil
}

// changeable reports whether the task's agent has yet to be given it.
func (t Task) changeable() bool {
	return t.State == TaskWaiting || t.State == TaskStopped && t.Begun.IsZero()
}

// differs names the fields of a job file in which a task is not as spec has it. What
// starts the agent of a task given by hand is not known, and so not compared. Its review
// is, once a finding holds the task: that came with the task it took the place of.
func (t Task) differs(spec TaskSpec, all outside) []string {
	var out []string
	add := func(field string, differs bool) {
		if differs {
			out = append(out, field)
		}
	}
	add("agent", t.Command != nil && !slices.Equal(t.Command, spec.Agent))
	add("prompt", cmp.Or(t.Filed, t.Prompt) != CleanAnswer(spec.Prompt))
	add("after", !t.comesAfter(spec.After, all))
	add("check", t.Check != spec.Check)
	add("retry", t.Retry.Max() != spec.Retry.Max())
	add("worktree", t.Command != nil && t.Worktree != spec.Worktree)
	add("touches", t.Command != nil && !slices.Equal(t.Touches, spec.Touches))
	add("review", (t.Command != nil || t.Reviews.Unanswered()) && !slices.Equal(t.Review, spec.Review))
	return out
}

// comesAfter reports whether a task waits for those names and no others. One that was
// dropped since has no name to compare. That is no reason to refuse a task that has
// begun, but one that has not is to wait for what takes its place.
func (t Task) comesAfter(names []string, all outside) bool {
	rest := make(map[string]bool, len(names))
	for _, name := range names {
		rest[name] = true
	}
	gone := 0
	for _, id := range t.After {
		switch first, ok := all.Task(id); {
		case !ok:
			gone++
		case !rest[first.Name]:
			return false
		default:
			delete(rest, first.Name)
		}
	}
	if t.changeable() {
		return len(rest)+gone == 0
	}
	return len(rest) <= gone
}

// Apply does what Plan said, all of it or nothing, with the agents opened for it.
// trials are what came of the checks that the plan had to be proven by, by their names.
func (js *Jobs) Apply(spec JobSpec, from Party, lead bool, seats Seats, trials map[string]Trial, now time.Time) (Job, error) {
	plan, err := js.Plan(spec, from, lead)
	if err != nil {
		return Job{}, err
	}
	if err := plan.Refuted(spec, trials); err != nil {
		return Job{}, err
	}
	for _, name := range plan.Opens() {
		if _, ok := seats.Tasks[name]; !ok {
			return Job{}, fmt.Errorf("no agent was opened for the task %q", name)
		}
	}
	for _, ts := range spec.Tasks {
		changes := slices.Contains(plan.Added, ts.Name) || slices.Contains(plan.Changed, ts.Name)
		if changes && len(ts.Review) > 0 && len(seats.Reviewers[ts.Name]) == 0 {
			return Job{}, fmt.Errorf("nobody said how to start the reviewer of the task %q", ts.Name)
		}
	}
	if plan.Leader && seats.Leader.Agent.IsUser() {
		return Job{}, errors.New("no agent was opened to lead the job")
	}

	job := js.job(plan.Job)
	if job == nil {
		job = js.begin(Job{Name: spec.Name, Dir: seats.Dir})
		if lead {
			job.Leader = from
		}
	}
	job.apply(spec, plan, from, seats, trials, js, now)
	for i := range job.Tasks {
		if t := &job.Tasks[i]; slices.Contains(plan.Added, t.Name) {
			t.Inside = seats.Inside
		}
	}
	if seats.Sandbox || job.Sandbox {
		js.box(job)
	}
	js.prune()
	done, _ := js.Job(job.ID)
	return done, nil
}

// apply has the job be as its plan for a spec says.
func (j *Job) apply(spec JobSpec, plan JobPlan, from Party, seats Seats, trials map[string]Trial, out outside, now time.Time) {
	j.begin(now)
	j.Goal = CleanAnswer(spec.Goal)
	j.hold(spec, plan, trials)
	switch {
	case plan.Leader:
		j.Leader = seats.Leader.Agent
		j.seat(seats.Leader.Agent)
	case plan.Lead:
		j.Leader = from
	}
	if len(plan.Added) > 0 || j.HasChecks() {
		j.checkAnew()
	}
	// All are there before any is filled in, as one can come after another that is added later.
	for _, ts := range spec.Tasks {
		if slices.Contains(plan.Added, ts.Name) {
			j.Tasks = append(j.Tasks, Task{ID: out.newTask(), Name: ts.Name, Job: j.ID, State: TaskWaiting, Since: now, Given: now})
		}
	}
	for _, ts := range spec.Tasks {
		if slices.Contains(plan.Added, ts.Name) || slices.Contains(plan.Changed, ts.Name) {
			j.fill(ts, plan, seats, now)
		}
	}
	if len(plan.Added) > 0 {
		j.planned(len(j.Tasks))
	}
	if len(plan.Added)+len(plan.Changed) > 0 {
		for _, t := range j.Tasks {
			j.decided(t, from, Decided{How: AppliedFile, Added: plan.Added, Changed: plan.Changed}, now)
		}
	}
}

// hold has the job be held to what a spec says of its criteria, frozen paths and decisions.
func (j *Job) hold(spec JobSpec, plan JobPlan, trials map[string]Trial) {
	if criteria := spec.criteria(); len(criteria) > 0 {
		had := j.Criteria
		j.Criteria = make([]Criterion, len(criteria))
		for i, c := range criteria {
			j.Criteria[i] = Criterion{CriterionSpec: c}
			// What a check did before the work still holds for the same check.
			if k := slices.IndexFunc(had, func(o Criterion) bool { return o.sameCheck(c) }); k >= 0 {
				j.Criteria[i].Trial = had[k].Trial
			}
			if slices.Contains(plan.Prove, c.Name) {
				j.Criteria[i].Trial = trials[c.Name].Run.clean()
			}
		}
	}
	if len(spec.Frozen) > 0 {
		j.Frozen = slices.Clone(spec.Frozen)
	}
	if len(spec.Decisions) > 0 {
		j.Decisions = spec.decisions()
	}
	for i, by := range plan.Sets.each() {
		if *by != NoAuthor {
			*j.Authors.each()[i] = *by
		}
	}
}

// fill has a task of the job be as a spec has it, in the seat that was opened for it if
// the plan has one.
func (j *Job) fill(ts TaskSpec, plan JobPlan, seats Seats, now time.Time) {
	t := j.task(ts.Name)
	if t.State == TaskStopped {
		t.to(TaskWaiting, heard.Text{}, now)
	}
	t.Prompt, t.Filed, t.Check, t.Retry = CleanAnswer(ts.Prompt), "", ts.Check, ts.Retry
	t.Touches = slices.Clone(ts.Touches)
	t.Review, t.ReviewArgs = slices.Clone(ts.Review), nil
	if len(ts.Review) > 0 {
		t.ReviewArgs = slices.Clone(seats.Reviewers[ts.Name])
	}
	t.After = nil
	for _, name := range ts.After {
		if first := j.task(name); !slices.Contains(t.After, first.ID) {
			t.After = append(t.After, first.ID)
		}
	}
	if seat, ok := seats.Tasks[ts.Name]; ok && slices.Contains(plan.Opens(), ts.Name) {
		t.Agent, t.Dir = seat.Agent, seat.Dir
		j.seat(seat.Agent)
		t.Command, t.CommandArgs, t.Worktree = slices.Clone(ts.Agent), slices.Clone(seat.Args), ts.Worktree
		t.Recovery = NoRecovery
		t.Base = ""
		t.First, _ = j.footing(ts.Name, ts.Worktree)
	}
}
