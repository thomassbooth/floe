package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"

	"github.com/thomassbooth/floe/internal/domain"
)

// jobOutput prints all that floe kept of what a check printed when it last ran. The
// server says where that is, and it is read here: commands always run on the server's
// machine.
func (a *App) jobOutput(args []string) error {
	flags := newFlags("job output")
	before := flags.Bool("before", false, "the run before any of the job's work")
	task := flags.String("task", "", "the check of this task")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 2, "a JOB, and a CRITERION unless it is the job's own check or --task names a task"); err != nil {
		return err
	}
	criterion := ""
	if len(rest) == 2 {
		criterion = rest[1]
	}
	if *task != "" && (criterion != "" || *before) {
		return usageErr(errors.New("job output: --task takes neither a CRITERION nor --before"))
	}
	return a.withServer(func(conn *serverConn) error {
		from, err := conn.own()
		if err != nil {
			return err
		}
		r := Request(conn.client, domain.ShowJob{Name: rest[0], From: from})
		if r.Err != nil {
			return r.Err
		}
		what, run, err := pickRun(r, criterion, *task, *before)
		if err != nil {
			return fmt.Errorf("job output: %w", err)
		}
		return printRun(what, run)
	})
}

// pickRun finds the run that is meant in what the server said of a job, or of a task if
// that is what the name was of.
func pickRun(r domain.Result, criterion, task string, before bool) (what string, run domain.CheckRun, err error) {
	ofTask := func(t domain.Task) (string, domain.CheckRun, error) {
		if t.Check == "" {
			return "", domain.CheckRun{}, fmt.Errorf("the task %q has no check", t.Name)
		}
		return fmt.Sprintf("the check of the task %q", t.Name), t.Run, nil
	}
	if r.Task != nil || len(r.Jobs) != 1 {
		t, err := oneTask(r)
		if err != nil {
			return "", domain.CheckRun{}, err
		}
		if criterion != "" || before || task != "" && task != t.Name {
			return "", domain.CheckRun{}, fmt.Errorf("%q is a task, which has one check: leave out the rest", t.Name)
		}
		return ofTask(t)
	}
	j := r.Jobs[0]
	if task != "" {
		i := slices.IndexFunc(j.Tasks, func(t domain.Task) bool { return t.Name == task })
		if i < 0 {
			return "", domain.CheckRun{}, fmt.Errorf("the job %q has no task %q", j.Title(), task)
		}
		return ofTask(j.Tasks[i])
	}
	i := slices.IndexFunc(j.Criteria, func(c domain.Criterion) bool { return c.Name == criterion })
	switch {
	case i < 0 && criterion == "":
		return "", domain.CheckRun{}, fmt.Errorf("the job %q has no check of its own: name one of its criteria, or a task with --task", j.Title())
	case i < 0:
		return "", domain.CheckRun{}, fmt.Errorf("the job %q has no criterion %q", j.Title(), criterion)
	}
	c := j.Criteria[i]
	what = fmt.Sprintf("%s of the job %q", c.Called(), j.Title())
	switch {
	case c.Check == "":
		return "", domain.CheckRun{}, fmt.Errorf("the criterion %q has no check", c.Name)
	case before && c.Before == domain.BeforeAny:
		return "", domain.CheckRun{}, fmt.Errorf("%s was not run before the work, as the job's file says nothing of what it does then", what)
	case before:
		return what + ", before the work", c.Trial, nil
	}
	return what, c.Run, nil
}

// printRun prints what a run printed, and says on standard error which run that was.
func printRun(what string, run domain.CheckRun) error {
	switch {
	case !run.Known():
		return fmt.Errorf("job output: floe has no run of %s yet", what)
	case run.Output == "":
		return fmt.Errorf("job output: %s %s, but floe could not keep what it printed", what, run.Outcome())
	}
	raw, err := os.ReadFile(run.Output)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("job output: %s %s, but what it printed is no longer in %s", what, run.Outcome(), run.Output)
	}
	if err != nil {
		return fmt.Errorf("job output: %w", err)
	}
	fmt.Fprintf(os.Stderr, "floe: %s %s, on %s. All that it printed is in %s\n", what, run.Outcome(), run.Ended.Local().Format("2006-01-02 15:04"), run.Output)
	if text := domain.PlainOutput(string(raw)); text != "" {
		fmt.Println(text)
	}
	return nil
}
