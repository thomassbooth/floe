package domain

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

// boxedApply applies a spec as Jobs.InSandbox says of it, and says why not.
func (js *jobsAt) boxedApply(spec JobSpec, how JobSandbox) (Job, error) {
	js.t.Helper()
	boxed, err := js.InSandbox(spec, how)
	if err != nil {
		return Job{}, err
	}
	plan, err := js.Plan(spec, Party{}, false)
	if err != nil {
		return Job{}, err
	}
	seats := Seats{Dir: "/src", Tasks: map[string]Seat{}, Reviewers: map[string][]string{}, Sandbox: boxed, Inside: how.Inside}
	for _, task := range spec.Tasks {
		if len(task.Review) > 0 {
			seats.Reviewers[task.Name] = task.Review
		}
	}
	for i, name := range plan.Opens() {
		pane := PaneID(100 + 10*len(js.jobs) + i)
		seats.Tasks[name] = Seat{Agent: Party{Pane: pane, Name: heard.Outside(name), Session: "work", Window: WindowID(pane)}, Dir: "/src"}
	}
	return js.Apply(spec, Party{}, false, seats, js.trials, js.tick())
}

func TestWhichJobsAreInASandbox(t *testing.T) {
	plain, asked := export(), export()
	asked.Sandbox = true
	for name, c := range map[string]struct {
		spec JobSpec
		how  JobSandbox
		want bool
		err  string
	}{
		"as the file says":                 {spec: asked, want: true},
		"one that says nothing":            {spec: plain},
		"applied from inside":              {spec: plain, how: JobSandbox{Inside: true}, want: true},
		"as the user set for agents":       {spec: plain, how: JobSandbox{Set: true}, want: true},
		"outside, whatever is set":         {spec: plain, how: JobSandbox{Set: true, Outside: true}},
		"outside, against its file":        {spec: asked, how: JobSandbox{Outside: true}, err: "sandbox: true"},
		"outside, from inside":             {spec: plain, how: JobSandbox{Inside: true, Outside: true}, err: "is in it"},
		"outside, with nothing to say so":  {spec: plain, how: JobSandbox{Outside: true}},
		"inside, whatever the file leaves": {spec: plain, how: JobSandbox{Inside: true, Set: false}, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			js := newJobsAt(t)
			got, err := js.InSandbox(c.spec, c.how)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Errorf("got %v, %v, want it refused with %q", got, err, c.err)
				}
				return
			}
			if err != nil || got != c.want {
				t.Errorf("got %v, %v, want %v", got, err, c.want)
			}
		})
	}
}

// What ran in the sandbox can have written the job's file, so no way of applying it has it
// run outside under the same name: not --outside, not a file without the key, and not once
// the job is dropped or floe has started again.
func TestAJobThatWasInASandboxStaysThereUnderItsName(t *testing.T) {
	js := newJobsAt(t)
	asked, plain := export(), export()
	asked.Sandbox = true
	if j, err := js.boxedApply(asked, JobSandbox{}); err != nil || !j.Sandbox || slices.ContainsFunc(j.Tasks, func(t Task) bool { return !t.Sandbox }) {
		t.Fatalf("got %+v, %v", j, err)
	}
	stays := func(when string) {
		t.Helper()
		if got, err := js.InSandbox(plain, JobSandbox{}); err != nil || !got {
			t.Errorf("%s, a file without the key has it outside: %v, %v", when, got, err)
		}
		if _, err := js.InSandbox(plain, JobSandbox{Outside: true}); err == nil || !strings.Contains(err.Error(), "stays so") {
			t.Errorf("%s, --outside has it outside: %v", when, err)
		}
	}
	stays("while it is there")
	if _, err := js.DropJob("csv-export", Party{}); err != nil {
		t.Fatal(err)
	}
	stays("once it is dropped")
	next := newJobsAt(t)
	next.KeepSandboxed(js.Sandboxed())
	js = next
	stays("after a restart")
	other := export()
	other.Name = "another"
	if got, err := js.InSandbox(other, JobSandbox{}); err != nil || got {
		t.Errorf("a job of another name: %v, %v", got, err)
	}
}

func TestAJobThatBeganOutsideIsNotPutInASandbox(t *testing.T) {
	js := newJobsAt(t)
	js.applies(export(), Party{}, false)
	asked := export()
	asked.Sandbox = true
	for name, how := range map[string]JobSandbox{"by its file": {}, "from inside": {Inside: true}} {
		spec := asked
		if how.Inside {
			spec = export()
		}
		if _, err := js.InSandbox(spec, how); err == nil || !strings.Contains(err.Error(), "began outside") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The user's setting says nothing of a job that there is.
	if got, err := js.InSandbox(export(), JobSandbox{Set: true}); err != nil || got {
		t.Errorf("by the setting: %v, %v", got, err)
	}
}

func TestFloeKeepsOnlySoManyNamesOfSandboxedJobs(t *testing.T) {
	js := newJobsAt(t)
	var names []string
	for i := range maxSandboxed + 5 {
		names = append(names, fmt.Sprintf("job-%d", i))
	}
	js.KeepSandboxed(names)
	if got := js.Sandboxed(); len(got) != maxSandboxed || got[0] != "job-5" || got[len(got)-1] != names[len(names)-1] {
		t.Errorf("kept %d, from %s to %s", len(got), got[0], got[len(got)-1])
	}
}

// The checks of a job in a sandbox, and of any task that somebody in a sandbox gave or works
// on, are for a sandbox: whatever task that is attached to.
func TestACheckThatASandboxChangedIsNeverForOutside(t *testing.T) {
	t.Run("of a job in a sandbox", func(t *testing.T) {
		js := newJobsAt(t)
		spec := export()
		spec.Sandbox = true
		if _, err := js.boxedApply(spec, JobSandbox{}); err != nil {
			t.Fatal(err)
		}
		api, _ := js.Find("api", 0)
		js.Begin(api.ID, js.tick())
		js.says(api.Agent.Pane, "ok")
		if c := js.check(); !c.Sandbox || c.Command != "go test" {
			t.Errorf("the task's check is %+v", c)
		}
		js.checked(CheckFailure{})
		js.finish()
		if c := js.check(); !c.Sandbox || c.Command != "make test" {
			t.Errorf("the job's check is %+v", c)
		}
	})
	// The user's task has a check, and is stuck. Somebody in a sandbox gives it again: the
	// task is now theirs, with the user's check, which runs where what they wrote is.
	t.Run("of a task that is given again from inside", func(t *testing.T) {
		js := newJobsAt(t)
		j := js.applies(export(), lead, true)
		api := j.Tasks[1]
		js.Begin(api.ID, js.tick())
		js.Stop(api.ID, "it was interrupted", js.tick())
		again, err := js.Give(Task{Name: "api", Prompt: "do api", Agent: api.Agent, Inside: true}, lead, nil, js.tick())
		if err != nil || again.Check != "go test" || !again.Sandbox {
			t.Fatalf("got %+v, %v", again, err)
		}
		js.Begin(again.ID, js.tick())
		js.says(again.Agent.Pane, "ok")
		if c := js.check(); !c.Sandbox || c.Command != "go test" {
			t.Errorf("the check that it took over is %+v", c)
		}
	})
	t.Run("of a task that the user gives to an agent in a sandbox", func(t *testing.T) {
		js := newJobsAt(t)
		j := js.applies(export(), lead, true)
		api := j.Tasks[1]
		js.Begin(api.ID, js.tick())
		js.Stop(api.ID, "it was interrupted", js.tick())
		again, err := js.Give(Task{Name: "api", Prompt: "do api", Agent: api.Agent, Sandbox: true}, lead, nil, js.tick())
		if err != nil {
			t.Fatal(err)
		}
		js.Begin(again.ID, js.tick())
		js.says(again.Agent.Pane, "ok")
		if c := js.check(); !c.Sandbox {
			t.Errorf("its check is %+v", c)
		}
	})
}

// What a sandbox gives is kept within a limit of its own: it never has a task of the
// user's forgotten, however many it gives.
func TestTasksFromASandboxDoNotCrowdOutTheUsers(t *testing.T) {
	js := newJobsAt(t)
	worker := Party{Pane: 2, Name: heard.Outside("worker"), Session: "work", Window: 2}
	give := func(name string, inside bool, by Party) {
		t.Helper()
		task, err := js.Give(Task{Name: name, Prompt: "x", Agent: worker, Inside: inside}, by, nil, js.tick())
		if err != nil {
			t.Fatal(err)
		}
		js.Begin(task.ID, js.tick())
		js.end(worker.Pane, TaskDone, "ok")
	}
	for i := range 20 {
		give(fmt.Sprintf("mine-%d", i), false, Party{})
	}
	for i := range maxInsideTasks + maxTasks + 50 {
		give(fmt.Sprintf("theirs-%d", i), true, lead)
	}
	mine, theirs := 0, 0
	for _, task := range js.Tasks() {
		if task.Inside {
			theirs++
		} else {
			mine++
		}
	}
	if mine != 20 || theirs > maxInsideTasks {
		t.Errorf("%d of the user's 20 tasks are kept, and %d from the sandbox, of which %d may be", mine, theirs, maxInsideTasks)
	}
}

// The receipt and the proof say of each check that ran in a sandbox that it did.
func TestAReceiptSaysWhichChecksRanInASandbox(t *testing.T) {
	at := taskT0
	inside, outside := CheckRun{Ended: at, Exited: true, Sandbox: true}, CheckRun{Ended: at, Exited: true}
	if got := inside.Verdict(); got != "passed, in a sandbox" {
		t.Errorf("a run in a sandbox reads %q", got)
	}
	if got := (CheckRun{Ended: at, Exited: true, Code: 2, Sandbox: true}).Verdict(); got != "failed with exit code 2, in a sandbox" {
		t.Errorf("one that failed there reads %q", got)
	}
	if got := outside.Verdict(); got != "passed" {
		t.Errorf("a run outside reads %q", got)
	}
	job := func(run CheckRun) Job {
		return Job{ID: 1, Name: "x", Goal: "y", Begun: at, Sandbox: run.Sandbox,
			Criteria: []Criterion{{CriterionSpec: CriterionSpec{Name: "works", Check: "make test"}, State: CheckOver, Run: run}},
			Tasks:    []Task{{ID: 1, Job: 1, Name: "api", State: TaskDone, Check: "go test", Run: run, Since: at, Given: at, Begun: at}}}
	}
	text := func(lines []ReceiptLine) string {
		var b strings.Builder
		for _, l := range lines {
			fmt.Fprintln(&b, l.Text)
		}
		return b.String()
	}
	for name, said := range map[string]func(Job) []ReceiptLine{
		"the receipt": func(j Job) []ReceiptLine { return j.Receipt(time.UTC) },
		"the proof":   func(j Job) []ReceiptLine { return j.Proof() },
	} {
		if got := text(said(job(inside))); strings.Count(got, "in a sandbox") < 2 {
			t.Errorf("%s of a job in a sandbox says it of %d checks:\n%s", name, strings.Count(got, "in a sandbox"), got)
		}
		if got := text(said(job(outside))); strings.Contains(got, "sandbox") {
			t.Errorf("%s of a job outside:\n%s", name, got)
		}
	}
}

// playBoxed runs steps on the job x, which is applied now inside a sandbox and now outside,
// and says which rule of jobs in a sandbox the last one broke, or "".
func playBoxed(t *testing.T, steps []jobStep) string {
	js := newJobsAt(t)
	pane, ever := PaneID(100), false
	apply := func(n int) (Job, error) {
		spec := fileOf(n / 16)
		spec.Leader, spec.Sandbox = nil, n%2 == 1
		how := JobSandbox{Inside: n/2%4 == 0, Outside: n/2%4 == 1, Set: n/8%2 == 1}
		boxed, err := js.InSandbox(spec, how)
		if err != nil {
			return Job{}, err
		}
		plan, err := js.Plan(spec, Party{}, false)
		if err != nil {
			return Job{}, err
		}
		seats := Seats{Dir: "/src", Tasks: map[string]Seat{}, Reviewers: map[string][]string{}, Sandbox: boxed, Inside: how.Inside}
		for _, name := range plan.Opens() {
			pane++
			seats.Tasks[name] = Seat{Agent: Party{Pane: pane, Name: heard.Outside(name), Session: "work", Window: WindowID(pane)}, Dir: "/src"}
		}
		return js.Apply(spec, Party{}, false, seats, js.trials, js.tick())
	}
	for _, s := range steps {
		var was Job
		if j := js.Jobs.named("x"); j != nil {
			was = j.copy()
		}
		// Also the tasks that were given by hand, which are of no job with a name.
		before := js.Tasks()
		var task Task
		if len(before) > 0 {
			task = before[s.N%len(before)]
		}
		switch s.Kind {
		case "apply":
			if j, err := apply(s.N); err == nil && ever && !j.Sandbox {
				return "a job that was in a sandbox is outside under the same name"
			}
		case "drop job":
			_, _ = js.DropJob("x", Party{})
		case "restart":
			// What floe saves of the names, and takes again when it starts.
			js.KeepSandboxed(js.Sandboxed())
		case "give":
			if task.ID == 0 {
				continue
			}
			_, _ = js.Give(Task{Name: []string{task.Name, "more", "yet more"}[s.N/4%3], Prompt: "in other words", Agent: task.Agent, Dir: "/src", Check: "go test", Inside: s.N/2%2 == 0}, Party{}, nil, js.tick())
		case "begin":
			if next, ok := js.Next(task.Agent.Pane); ok {
				js.Begin(next.ID, js.tick())
			}
		case "say":
			if task.State == TaskWorking {
				js.Finish(task.Agent.Pane, task.Name, TaskDone, heard.Outside("so"), js.tick())
			}
		case "check":
			if c, _ := js.ToCheck(); len(c) > 0 {
				js.Checked(CheckEnd{ID: c[0].ID, Ran: true, Failure: []CheckFailure{{}, red}[s.N%2]}, js.tick())
			}
		}
		now := js.Jobs.named("x")
		if now != nil {
			ever = ever || now.Sandbox
			if was.ID == now.ID && was.Sandbox != now.Sandbox {
				return fmt.Sprintf("%s changed whether the job is in a sandbox", s.Kind)
			}
		}
		for _, old := range before {
			if t, ok := js.Task(old.ID); ok && (old.Sandbox && !t.Sandbox || old.Inside && !t.Inside) {
				return fmt.Sprintf("%s took the task %q out of its sandbox", s.Kind, old.Name)
			}
		}
		checks, _ := js.ToCheck()
		for _, c := range checks {
			j, _ := js.Job(c.Job)
			inside := j.Sandbox
			for _, task := range j.Tasks {
				if task.CheckID == c.ID {
					inside = inside || task.Sandbox || task.Inside
				}
			}
			if inside && !c.Sandbox {
				return fmt.Sprintf("after %s the check %q of the job is for outside", s.Kind, c.Command)
			}
		}
	}
	return ""
}

// Whatever is done to a job, it stays in a sandbox once it was in one, also under its name
// after it is dropped and after floe starts again, its tasks stay there, and no check of a
// job or task in a sandbox is handed out to run outside.
func TestPropertyWhatIsInASandboxStaysThere(t *testing.T) {
	t.Parallel()
	kinds := []string{"apply", "apply", "apply", "drop job", "restart", "give", "give", "begin", "begin", "begin", "say", "say", "say", "check", "check"}
	for seed := range uint64(1500) {
		r := rand.New(rand.NewPCG(seed, 11))
		steps := []jobStep{{"apply", r.IntN(1 << 22)}}
		for range r.IntN(30) {
			steps = append(steps, jobStep{kinds[r.IntN(len(kinds))], r.IntN(1 << 22)})
		}
		if playBoxed(t, steps) == "" {
			continue
		}
		for i := 0; i < len(steps); {
			if less := slices.Delete(slices.Clone(steps), i, i+1); len(less) > 0 && playBoxed(t, less) != "" {
				steps, i = less, 0
			} else {
				i++
			}
		}
		t.Fatalf("seed %d: %+v: %s", seed, steps, playBoxed(t, steps))
	}
}

// The checkout that a reviewer of a task in a sandbox works in is one that a program in
// that sandbox can read, and the one of a task outside is none of its repository's.
func TestTheReviewOfATaskInASandboxIsInACheckoutForIt(t *testing.T) {
	for name, how := range map[string]JobSandbox{"in a sandbox": {Inside: true}, "outside": {}} {
		t.Run(name, func(t *testing.T) {
			js := newJobsAt(t)
			spec := reviewSpec()
			spec.Leader = nil
			if _, err := js.boxedApply(spec, how); err != nil {
				t.Fatal(err)
			}
			api := js.named("api")
			js.Ground(api.ID, TreeResult{Head: "base", Branch: "refs/heads/csv-api"}, js.tick())
			js.Begin(api.ID, js.tick())
			js.Finish(api.Agent.Pane, "api", TaskDone, heard.Outside("yes"), js.tick())
			for range 10 {
				if c, _ := js.ToCheck(); len(c) > 0 {
					if c[0].Sandbox != how.Inside {
						t.Fatalf("its check is %+v", c[0])
					}
					js.Checked(CheckEnd{ID: c[0].ID, Ran: true}, js.tick())
				}
				for _, r := range js.ToScope() {
					if r.Kind == TreeScratch {
						if r.Sandbox != how.Inside {
							t.Errorf("git is asked for %+v", r)
						}
						return
					}
					js.Scoped(TreeResult{ID: r.ID, Head: "commit", Branch: "refs/heads/csv-api"}, js.tick())
				}
			}
			t.Fatalf("no checkout was asked for: the task is %s", js.named("api").State)
		})
	}
}
