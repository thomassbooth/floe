package gate

// Form is how a reply is to put something in words, as the command that shows it prints it.
type Form string

const (
	// NoForm leaves the words out.
	NoForm Form = ""
	Plain  Form = "plain"
	JSON   Form = "json"
)

// GiveTask gives a window's agent a task, to start once those that After names are done.
type GiveTask struct {
	Window int      `json:"window,omitempty"`
	Name   string   `json:"name"`
	Prompt string   `json:"prompt"`
	After  []string `json:"after,omitempty"`
}

// EndTask says that the sender's task is done or, with Stuck, that it cannot go on.
type EndTask struct {
	// Task is "" for the one that it was last given.
	Task   string `json:"task,omitempty"`
	Stuck  bool   `json:"stuck,omitempty"`
	Report string `json:"report"`
}

// PassTask says that the sender found nothing wrong with the task that it reviews.
type PassTask struct{}

// FailTask hands in a problem with that task, and a command that shows it by failing. Paths
// are what would have to change to put it right.
type FailTask struct {
	Problem string   `json:"problem"`
	Command string   `json:"command"`
	Paths   []string `json:"paths,omitempty"`
}

// ListTasks asks for all tasks of the sender's group, as Text.
type ListTasks struct {
	Form Form `json:"form"`
}

// ShowTask asks for a task. With Wait, the reply comes once it is done, stuck or stopped.
type ShowTask struct {
	Task string `json:"task"`
	Wait bool   `json:"wait,omitempty"`
	Form Form   `json:"form,omitempty"`
}

// ApplyJob begins a job, or updates the one of that name.
type ApplyJob struct {
	Job JobSpec `json:"job"`
	// Dir is the folder of a job that begins.
	Dir string `json:"dir"`
	// Lead has the sender's agent lead it.
	Lead bool `json:"lead,omitempty"`
	// Plan only asks what there is to do, as a Planned. Programs are for those that it names.
	Plan     bool     `json:"plan,omitempty"`
	Programs Programs `json:"programs"`
}

// Programs are how to start the agents of a job, each a program by its absolute path and its
// arguments.
type Programs struct {
	Leader    []string  `json:"leader,omitempty"`
	Agents    []Program `json:"agents,omitempty"`
	Reviewers []Program `json:"reviewers,omitempty"`
}

// Program starts the agent, or the reviewer, of a task.
type Program struct {
	Task    string   `json:"task"`
	Command []string `json:"command"`
}

// JobSpec is a job as a job file has it: see docs/jobs.md.
type JobSpec struct {
	Name      string      `json:"name"`
	Goal      string      `json:"goal"`
	Leader    []string    `json:"leader,omitempty"`
	Check     string      `json:"check,omitempty"`
	Criteria  []Criterion `json:"criteria,omitempty"`
	Frozen    []string    `json:"frozen,omitempty"`
	Decisions []string    `json:"decisions,omitempty"`
	Tasks     []TaskSpec  `json:"tasks,omitempty"`
}

// Criterion is what has to hold for a job to be done.
type Criterion struct {
	Name  string `json:"name"`
	Says  string `json:"says,omitempty"`
	Check string `json:"check,omitempty"`
	// Before is what the check does before the work: "fails", "passes" or "".
	Before string `json:"before,omitempty"`
}

// TaskSpec is a task in a job file.
type TaskSpec struct {
	Name     string   `json:"name"`
	Agent    []string `json:"agent"`
	Prompt   string   `json:"prompt"`
	After    []string `json:"after,omitempty"`
	Check    string   `json:"check,omitempty"`
	Retry    *int     `json:"retry,omitempty"`
	Worktree string   `json:"worktree,omitempty"`
	Touches  []string `json:"touches,omitempty"`
	Review   []string `json:"review,omitempty"`
}

// ListJobs asks for all jobs of the sender's group, as Text.
type ListJobs struct {
	Form Form `json:"form"`
}

// ShowJob asks for a job. With Wait, the reply comes once all of it is done or it does not
// get there by itself.
type ShowJob struct {
	Job  string `json:"job"`
	Wait bool   `json:"wait,omitempty"`
	Form Form   `json:"form,omitempty"`
}

// PauseJob has floe hand out, check and review nothing for a job.
type PauseJob struct {
	Job string `json:"job"`
}

// ResumeJob has a paused job go on.
type ResumeJob struct {
	Job string `json:"job"`
}

// JobOutput asks for what a check printed: the job's own, that of a criterion, that of a task
// or the command of a task's finding, counted from 1.
type JobOutput struct {
	Job       string `json:"job"`
	Criterion string `json:"criterion,omitempty"`
	// Before is for the run before the work.
	Before  bool   `json:"before,omitempty"`
	Task    string `json:"task,omitempty"`
	Finding int    `json:"finding,omitempty"`
	// From is the byte to go on from: the Next of an Output.
	From int `json:"from,omitempty"`
}

// JobProof asks for the proof of a job, as Text.
type JobProof struct {
	Job string `json:"job"`
}

func (GiveTask) name() string  { return "give_task" }
func (EndTask) name() string   { return "end_task" }
func (PassTask) name() string  { return "pass_task" }
func (FailTask) name() string  { return "fail_task" }
func (ListTasks) name() string { return "list_tasks" }
func (ShowTask) name() string  { return "show_task" }
func (ApplyJob) name() string  { return "apply_job" }
func (ListJobs) name() string  { return "list_jobs" }
func (ShowJob) name() string   { return "show_job" }
func (PauseJob) name() string  { return "pause_job" }
func (ResumeJob) name() string { return "resume_job" }
func (JobOutput) name() string { return "job_output" }
func (JobProof) name() string  { return "job_proof" }

func (r GiveTask) check(c *checker) {
	c.number("window", r.Window)
	c.named("name", r.Name)
	c.needed("prompt", r.Prompt)
	c.names("after", r.After, maxAfter)
}

func (r EndTask) check(c *checker) {
	c.name("task", r.Task)
	c.text("report", r.Report)
}

func (PassTask) check(*checker) {}

func (r FailTask) check(c *checker) {
	c.needed("problem", r.Problem)
	c.needed("command", r.Command)
	c.names("paths", r.Paths, maxGlobs)
}

func (r ListTasks) check(c *checker) { oneOf(c, "form", r.Form, Plain, JSON) }

func (r ShowTask) check(c *checker) {
	c.named("task", r.Task)
	oneOf(c, "form", r.Form, NoForm, Plain, JSON)
}

func (r ApplyJob) check(c *checker) {
	r.Job.check(c)
	c.neededDir("dir", r.Dir)
	c.found("leader", r.Programs.Leader)
	checkPrograms(c, "agents", r.Programs.Agents)
	checkPrograms(c, "reviewers", r.Programs.Reviewers)
}

func checkPrograms(c *checker, field string, all []Program) {
	if !c.count(field, len(all), maxTasks) {
		return
	}
	seen := make(map[string]bool, len(all))
	for _, p := range all {
		c.named("task", p.Task)
		if len(p.Command) == 0 {
			c.bad(`each of %q needs a "command"`, field)
		}
		c.found("command", p.Command)
		if seen[p.Task] {
			c.bad("%q has the task %q twice", field, p.Task)
		}
		seen[p.Task] = true
	}
}

// check leaves it to the server what a job needs, as that says it in the words of a job file.
func (j JobSpec) check(c *checker) {
	c.named("name", j.Name)
	c.text("goal", j.Goal)
	c.command("leader", j.Leader)
	c.text("check", j.Check)
	c.names("frozen", j.Frozen, maxGlobs)
	c.texts("decisions", j.Decisions, maxDecisions)
	if !c.count("criteria", len(j.Criteria), maxCriteria) || !c.count("tasks", len(j.Tasks), maxTasks) {
		return
	}
	for _, cr := range j.Criteria {
		c.named("name", cr.Name)
		c.text("says", cr.Says)
		c.text("check", cr.Check)
		oneOf(c, "before", cr.Before, "", "fails", "passes")
	}
	for _, t := range j.Tasks {
		c.named("name", t.Name)
		c.command("agent", t.Agent)
		c.text("prompt", t.Prompt)
		c.names("after", t.After, maxAfter)
		c.text("check", t.Check)
		if t.Retry != nil {
			c.number("retry", *t.Retry)
		}
		c.branch("worktree", t.Worktree)
		c.names("touches", t.Touches, maxGlobs)
		c.command("review", t.Review)
	}
}

func (r ListJobs) check(c *checker) { oneOf(c, "form", r.Form, Plain, JSON) }

func (r ShowJob) check(c *checker) {
	c.named("job", r.Job)
	oneOf(c, "form", r.Form, NoForm, Plain, JSON)
}

func (r PauseJob) check(c *checker)  { c.named("job", r.Job) }
func (r ResumeJob) check(c *checker) { c.named("job", r.Job) }

func (r JobOutput) check(c *checker) {
	c.named("job", r.Job)
	c.name("criterion", r.Criterion)
	c.name("task", r.Task)
	c.number("finding", r.Finding)
	c.number("from", r.From)
	switch {
	case r.Task != "" && (r.Criterion != "" || r.Before):
		c.bad(`a "task" takes neither a "criterion" nor "before"`)
	case r.Finding != 0 && r.Task == "":
		c.bad(`a "finding" needs its "task"`)
	}
}

func (r JobProof) check(c *checker) { c.named("job", r.Job) }
