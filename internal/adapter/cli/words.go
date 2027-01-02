package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// Words says jobs and tasks as floe's commands print them. The server has them for whoever
// asks from inside a sandbox, who gets that text and no more: r is what the server would
// have answered the command with, and all are the jobs that the asker may know of.
type Words struct{}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// Jobs is what floe job list prints.
func (Words) Jobs(jobs []domain.Job, asJSON bool) (string, error) {
	var b bytes.Buffer
	if !asJSON {
		err := printJobs(&b, jobs, time.Now())
		return b.String(), err
	}
	out, all := make([]jobJSON, len(jobs)), tasksOf(jobs)
	for i, j := range jobs {
		out[i] = toJobJSON(j, all, time.Now())
	}
	err := writeJSON(&b, out)
	return b.String(), err
}

// Tasks is what floe task list prints.
func (Words) Tasks(jobs []domain.Job, asJSON bool) (string, error) {
	var b bytes.Buffer
	tasks := tasksOf(jobs)
	if !asJSON {
		err := printTasks(&b, tasks, tasks, time.Now())
		return b.String(), err
	}
	out := make([]taskJSON, len(tasks))
	for i, t := range tasks {
		out[i] = toTaskJSON(t, tasks)
	}
	err := writeJSON(&b, out)
	return b.String(), err
}

// Job is what floe job show prints, which for the name of a task is that task.
func (Words) Job(r domain.Result, all []domain.Job, asJSON bool) (string, error) {
	var b bytes.Buffer
	if r.Task != nil || len(r.Jobs) != 1 {
		err := writeTask(&b, r, all, asJSON, func(t jobTask, all []jobTask) taskJSON {
			out := toTaskJSON(t, all)
			out.Task, out.Prompt = out.Prompt, ""
			return out
		})
		return b.String(), err
	}
	var err error
	if asJSON {
		err = writeJSON(&b, toJobJSON(r.Jobs[0], tasksOf(all), time.Now()))
	} else {
		err = printJob(&b, r.Jobs[0], tasksOf(all), time.Now())
	}
	return b.String(), err
}

// Task is what floe task show prints.
func (Words) Task(r domain.Result, all []domain.Job, asJSON bool) (string, error) {
	var b bytes.Buffer
	err := writeTask(&b, r, all, asJSON, toTaskJSON)
	return b.String(), err
}

// Proof is what floe job proof prints.
func (Words) Proof(r domain.Result) (string, error) {
	var b bytes.Buffer
	err := printProof(&b, r, false)
	return b.String(), err
}

// Output says which run of a check is asked for and how it went, and names the file with
// what it printed.
func (Words) Output(r domain.Result, criterion, task string, before bool, finding int) (what, file string, err error) {
	what, run, err := pickRun(r, criterion, task, before, finding)
	switch {
	case err != nil:
		return "", "", err
	case !run.Known():
		return "", "", fmt.Errorf("floe has no run of %s yet", what)
	case run.Output == "":
		return "", "", fmt.Errorf("%s %s, but floe could not keep what it printed", what, run.Outcome())
	}
	return fmt.Sprintf("%s %s, on %s", what, run.Outcome(), run.Ended.Local().Format("2006-01-02 15:04")), run.Output, nil
}

// Applied is what floe job apply prints once a job is applied: the lines about it that go
// Printed reads at most so many bytes of a file from a byte on.
func (Words) Printed(file string, from, most int) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, most)
	n, err := f.ReadAt(buf, int64(from))
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:n], nil
}

// to standard error, and then those that go to standard output.
func (Words) Applied(j domain.Job, plan domain.JobPlan, before, all []domain.Job, made []domain.MadeTree) (string, error) {
	var b bytes.Buffer
	for _, tree := range made {
		fmt.Fprintln(&b, madeText(tree))
	}
	remarks(&b, plan, before, all, j)
	fmt.Fprintln(&b, applied(j, plan))
	err := printHeld(&b, j, tasksOf(all), time.Now())
	return b.String(), err
}

// madeText says of a worktree that floe made for a task.
func madeText(tree domain.MadeTree) string {
	what := "branch " + tree.Branch
	if tree.NewBranch {
		what = "new " + what
	}
	return fmt.Sprintf("floe: made a worktree for %s in %s", what, tree.Path)
}

// writeTask prints the one task in what the server said.
func writeTask(w io.Writer, r domain.Result, jobs []domain.Job, asJSON bool, toJSON func(jobTask, []jobTask) taskJSON) error {
	task, err := oneTask(r)
	if err != nil {
		return err
	}
	t, all := jobTask{Task: task, scope: domain.ScopeIn(task, jobs)}, tasksOf(jobs)
	if len(r.Jobs) == 1 {
		t.job = r.Jobs[0]
	}
	if asJSON {
		return writeJSON(w, toJSON(t, all))
	}
	_, err = io.WriteString(w, taskText(t, strings.Join(namesBefore(t, all), ", "), time.Now()))
	return err
}

// said prints what the server says a command prints, if this is inside a sandbox, where
// that is all there is of jobs and tasks, and reports whether it is.
func (c *serverConn) said(what, name string, asJSON bool) (bool, error) {
	g, ok := c.client.(GateServer)
	if !ok {
		return false, nil
	}
	text, err := g.Said(what, name, asJSON)
	if err != nil {
		return true, err
	}
	if text == "" {
		return true, errors.New("the floe server did not say it")
	}
	fmt.Print(text)
	return true, nil
}
