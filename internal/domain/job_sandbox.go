package domain

import (
	"fmt"
	"slices"
)

const (
	// maxSandboxed bounds the names that floe keeps of jobs that were in a sandbox and are
	// gone. The oldest is forgotten first.
	maxSandboxed = 1000
	// maxInsideTasks bounds what is kept of tasks that were given from inside a sandbox and
	// are over. They never count against maxTasks, which is for the user's.
	maxInsideTasks = 200
)

// JobSandbox is what whoever applies a job says of its sandbox, beyond what its file does.
type JobSandbox struct {
	// Inside is set if it is applied from inside a sandbox.
	Inside bool
	// Outside is set if the user asks for the job to be in no sandbox.
	Outside bool
	// Set is whether the user's setting has the windows of agents started in a sandbox.
	Set bool
}

// InSandbox says whether a job that is applied with a spec is in a sandbox, and refuses
// what would take one out of its sandbox or put one in that began outside. A job is all
// inside one sandbox or all outside, and one that was ever in a sandbox stays so under its
// name: what ran in there can have written the file that it is applied from.
func (js *Jobs) InSandbox(spec JobSpec, how JobSandbox) (bool, error) {
	job := js.named(spec.Name)
	was := job != nil && job.Sandbox || slices.Contains(js.sandboxed, spec.Name)
	wants := how.Inside || spec.Sandbox || job == nil && how.Set && !how.Outside
	switch {
	case how.Outside && how.Inside:
		return false, fmt.Errorf("a job that is applied from inside a sandbox is in it")
	case how.Outside && spec.Sandbox:
		return false, fmt.Errorf("the file of the job %q says sandbox: true, and --outside asks for none: take out one of the two", spec.Name)
	case how.Outside && was:
		return false, fmt.Errorf("the job %q is or was in a sandbox, and stays so under that name, as what ran in there can have written its file. To run it outside, read the file and apply it under another name", spec.Name)
	case job != nil && !job.Sandbox && wants:
		return false, fmt.Errorf("the job %q began outside a sandbox, and a job is all inside one or all outside: apply this under another name", spec.Name)
	}
	return wants || was, nil
}

// Sandboxed returns the names of the jobs that are or ever were in a sandbox, for as long
// as floe keeps them, those first that were noted first.
func (js *Jobs) Sandboxed() []string {
	out := slices.Clone(js.sandboxed)
	for _, j := range js.jobs {
		if j.Sandbox && j.Name != "" && !slices.Contains(out, j.Name) {
			out = append(out, j.Name)
		}
	}
	return out
}

// KeepSandboxed takes the names that Sandboxed returned in an earlier run.
func (js *Jobs) KeepSandboxed(names []string) {
	js.sandboxed = nil
	for _, name := range names {
		js.noteSandboxed(name)
	}
}

func (js *Jobs) noteSandboxed(name string) {
	if name == "" || slices.Contains(js.sandboxed, name) {
		return
	}
	js.sandboxed = append(js.sandboxed, name)
	if over := len(js.sandboxed) - maxSandboxed; over > 0 {
		js.sandboxed = slices.Clone(js.sandboxed[over:])
	}
}

// box has a job be in a sandbox from now on.
func (js *Jobs) box(j *Job) {
	j.Sandbox = true
	js.noteSandboxed(j.Name)
	for i := range j.Tasks {
		j.Tasks[i].Sandbox = true
	}
}

// inside counts the tasks that were given from inside a sandbox, or with false the others.
func (js *Jobs) inside(is bool) int {
	n := 0
	for _, j := range js.jobs {
		for _, t := range j.Tasks {
			if t.Inside == is {
				n++
			}
		}
	}
	return n
}
