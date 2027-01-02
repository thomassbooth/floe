package domain

import (
	"fmt"
	"slices"
	"strings"
	"testing"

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
