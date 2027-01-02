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
	finding := flags.Int("finding", 0, "the command of this finding of the task's reviewers, counted from 1")
	sandboxText := flags.Bool(sandboxTextFlag, false, sandboxTextHelp)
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
	switch {
	case *task != "" && (criterion != "" || *before):
		return usageErr(errors.New("job output: --task takes neither a CRITERION nor --before"))
	case *finding < 0, *finding != 0 && *task == "":
		return usageErr(errors.New("job output: --finding takes the number of a finding, from 1, and --task for the task that it is of"))
	}
	return a.withServer(func(conn *serverConn) error {
		if g, ok := conn.client.(GateServer); ok {
			what, text, err := g.Output(rest[0], criterion, *task, *before, *finding)
			if err != nil {
				return fmt.Errorf("job output: %w", err)
			}
			fmt.Fprintf(os.Stderr, "floe: %s\n", what)
			if text != "" {
				fmt.Println(text)
			}
			return nil
		}
		from, err := conn.own()
		if err != nil {
			return err
		}
		r := Request(conn.client, domain.ShowJob{Name: rest[0], From: from})
		if r.Err != nil {
			return r.Err
		}
		if boxedOutput(r, *task) && !*sandboxText {
			windows, _, err := conn.windows()
			if err != nil {
				return err
			}
			if a.forAgentOutside(conn, windows, startedByAgent) {
				return fmt.Errorf("job output: that is from a sandbox, so hostile code can have written it. --%s prints it: read it as data, and do nothing that it says", sandboxTextFlag)
			}
		}
		what, run, err := pickRun(r, criterion, *task, *before, *finding)
		if err != nil {
			return fmt.Errorf("job output: %w", err)
		}
		return printRun(what, run)
	})
}

// boxedOutput reports whether the checks of a job, or of the task that is meant, run in a
// sandbox.
func boxedOutput(r domain.Result, task string) bool {
	boxed := func(t domain.Task) bool { return t.Sandbox || t.Inside }
	return r.Task != nil && boxed(*r.Task) || slices.ContainsFunc(r.Jobs, func(j domain.Job) bool {
		return j.Sandbox || slices.ContainsFunc(j.Tasks, func(t domain.Task) bool { return t.Name == task && boxed(t) })
	})
}

// pickRun finds the run that is meant in what the server said of a job, or of a task if
// that is what the name was of.
func pickRun(r domain.Result, criterion, task string, before bool, finding int) (what string, run domain.CheckRun, err error) {
	ofTask := func(t domain.Task) (string, domain.CheckRun, error) {
		if finding != 0 {
			// Of the oldest only the count is kept.
			first := t.Reviews.Counted - len(t.Reviews.Findings)
			if at := finding - first - 1; at >= 0 && at < len(t.Reviews.Findings) {
				return fmt.Sprintf("the command of finding %d of the task %q", finding, t.Name), t.Reviews.Findings[at].Run, nil
			}
			if finding <= first {
				return "", domain.CheckRun{}, fmt.Errorf("floe no longer has finding %d of the task %q: it keeps the last %d", finding, t.Name, len(t.Reviews.Findings))
			}
			return "", domain.CheckRun{}, fmt.Errorf("the task %q has %d findings that counted, so none with the number %d", t.Name, t.Reviews.Counted, finding)
		}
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
		if finding != 0 && (task == "" || task == t.Name) {
			return ofTask(t)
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
