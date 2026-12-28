package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

const jobUsage = `usage: floe job <command> [arguments]

A job is a goal that several agents work towards, each on a task of its own,
and it may have a leader, an agent that hears how they get on. An agent
that gives another a task with floe task give leads the job that the task is
part of: the one it leads already, until all of that is over, or else a new
one, which goes by the name of the agent's window. A job of tasks that you
gave yourself has no leader, and is called "you".
An agent leads one job at a time, and none while its own task is not done. One
that works for an agent that works for another cannot lead at all.

Commands:
  apply FILE [--lead] [--session S]
        begin the job that FILE describes, or - for standard input: open an
        agent for each task, in a minimized window, and hand each its
        task once those it comes after are done. --lead makes the agent in
        this window the job's leader, rather than one that the file names.
        If there is a job of that name, done or not, this updates it: tasks
        that are new are added, those that wait are changed, and those no
        longer in FILE stay. One that has begun cannot change, and what is
        done never runs again: to run it all again, drop the job first.
        If all tasks are done, the job's check runs again.
        --lead also takes over a job whose leader's window has closed.
        Either all of it is done or, if anything is wrong, nothing.
        A job from standard input is then saved as .floe/jobs/JOB.yaml at
        the root of the project: edit and apply that to change the job. If
        that file is there and differs, nothing is applied
  list [--json]
        list the jobs: who leads each, how many of its tasks are done, what
        most needs someone in it, and its goal if it has one. It is checking
        while the job's check runs, failed if that did not pass, and retrying
        while floe waits to have the agent of a task go on after a failed turn
  show JOB [--json]
        print a job: its goal, its leader and its tasks
  wait JOB [--timeout D]
        wait until every task of a job is done, and its check passed if it
        has one, and print their reports. Exits as soon as a task is stuck,
        or an agent that you lead asks you something, with 4, or a task has stopped or the job's check failed, with 5, with why on
        stderr, and with 3 if the job was dropped. Give such a task again
        under the same name, or drop it, to wait for the rest
  drop JOB
        forget a job and its tasks. Their agents are not told, and go on
        with what they have begun
  help  show this help

A job file is YAML:

  job: csv-export
  goal: People can download any report as CSV
  check: make test                 # optional: has to pass once all are done
  tasks:
    api:
      agent: codex                 # the command that starts the agent
      prompt: Add GET /export to the API, with tests
      check: go test ./api/...     # optional: has to pass for it to be done
      retry: 3                     # optional: how often to try again
      worktree: csv-api            # optional: a branch, for a git worktree
    button:
      agent: claude --model opus
      after: [api]                 # optional: tasks to be done first
      prompt: |
        Add an export button to the report page that calls GET /export.

With "leader: COMMAND" in place of --lead, floe opens that agent to lead the
job, and the tasks can be left for it to plan. All of the format is in
https://github.com/thomassbooth/floe/blob/main/docs/jobs.md

A task was once called a job, so give, done and stuck still work here as they
do for floe task, with --job for its --task. If a task is called JOB, show, wait
and drop take that, unless a job was given that name, rather than its leader's
window.

` + exitCodesHelp + `
`

func (a *App) runJob(args []string) error {
	return runGroup("job", jobUsage, args, map[string]func([]string) error{
		"give":  func(args []string) error { return a.giveTask("job", args) },
		"done":  func(args []string) error { return a.endTask("job", domain.TaskDone, args) },
		"stuck": func(args []string) error { return a.endTask("job", domain.TaskStuck, args) },
		"apply": a.applyJob,
		"list":  a.listJobs,
		"show":  a.showJob,
		"wait": func(args []string) error {
			return a.wait("job", args, func(name string, from domain.PaneID) domain.Command {
				return domain.ShowJob{Name: name, Wait: true, From: from}
			})
		},
		"drop": func(args []string) error {
			return a.drop("job", args, func(name string, from domain.PaneID) domain.Command {
				return domain.DropJob{Name: name, From: from}
			})
		},
	})
}

type jobJSON struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Goal   string `json:"goal,omitempty"`
	Status string `json:"status"`
	// Check and Dir are of a job from a file, and CheckFailure is missing unless the
	// check failed when it last ran.
	Check        string        `json:"check,omitempty"`
	CheckFailure *checkFailure `json:"check_failure,omitempty"`
	Dir          string        `json:"dir,omitempty"`
	// Leader is missing for a job without one, and its target once its window has
	// closed.
	Leader       string     `json:"leader,omitempty"`
	LeaderTarget string     `json:"leader_target,omitempty"`
	Tasks        []taskJSON `json:"tasks"`
}

func toJobJSON(j domain.Job, all []jobTask) jobJSON {
	out := jobJSON{
		ID: int(j.ID), Name: j.Title(), Goal: j.Goal, Status: j.Status(), Check: j.Check, CheckFailure: toCheckFailure(j.Failure), Dir: j.Dir,
		Leader: j.Leader.Name, LeaderTarget: j.Leader.Target(), Tasks: []taskJSON{},
	}
	for _, t := range j.Tasks {
		out.Tasks = append(out.Tasks, toTaskJSON(jobTask{t, j}, all))
	}
	return out
}

func (a *App) listJobs(args []string) error {
	asJSON, err := listFlags("job list", args)
	if err != nil {
		return err
	}
	return a.withServer(func(conn *serverConn) error {
		jobs, err := conn.jobs()
		if err != nil {
			return err
		}
		if !asJSON {
			return printJobs(os.Stdout, jobs, time.Now())
		}
		out, all := make([]jobJSON, len(jobs)), tasksOf(jobs)
		for i, j := range jobs {
			out[i] = toJobJSON(j, all)
		}
		return printJSON(out)
	})
}

func printJobs(w io.Writer, jobs []domain.Job, now time.Time) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "JOB\tLEADER\tTARGET\tDONE\tSTATUS\tGOAL")
	for _, j := range jobs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d of %d\t%s\t%s\n", j.Title(), orDash(j.Leader.Name), orDash(j.Leader.Target()),
			j.Done(), len(j.Tasks), statusAt(j.Status(), j.RetryAt(), now), orDash(strings.Join(strings.Fields(j.Goal), " ")))
	}
	return tw.Flush()
}

func (a *App) showJob(args []string) error {
	name, asJSON, err := showFlags("job show", "a JOB", args)
	if err != nil {
		return err
	}
	return a.withServer(func(conn *serverConn) error {
		from, err := conn.own()
		if err != nil {
			return err
		}
		r := Request(conn.client, domain.ShowJob{Name: name, From: from})
		if r.Err != nil {
			return r.Err
		}
		if r.Task != nil || len(r.Jobs) != 1 {
			return conn.printTask(r, asJSON, func(t jobTask, all []jobTask) taskJSON {
				out := toTaskJSON(t, all)
				out.Task, out.Prompt = out.Prompt, ""
				return out
			})
		}
		jobs, err := conn.jobs()
		if err != nil {
			return err
		}
		j, all := r.Jobs[0], tasksOf(jobs)
		if asJSON {
			return printJSON(toJobJSON(j, all))
		}
		return printJob(os.Stdout, j, all, time.Now())
	})
}

func printJob(w io.Writer, j domain.Job, all []jobTask, now time.Time) error {
	fmt.Fprintf(w, "%s: %s, %d of %d tasks done\n", j.Title(), statusAt(j.Status(), j.RetryAt(), now), j.Done(), len(j.Tasks))
	leader := orDash(j.Leader.Name)
	if target := j.Leader.Target(); target != "" {
		leader += " (" + target + ")"
	}
	fmt.Fprintf(w, "Leader: %s\n", leader)
	if j.Check != "" {
		fmt.Fprintf(w, "Check: %s\n", j.Check)
	}
	if j.Goal != "" {
		fmt.Fprintf(w, "\nGoal:\n%s\n", j.Goal)
	}
	fmt.Fprint(w, failureText(j.Failure))
	if len(j.Tasks) == 0 {
		return nil
	}
	fmt.Fprintln(w)
	return printTasks(w, tasksOf([]domain.Job{j}), all, now)
}

// jobOutcome prints the reports of a job's tasks, and returns why the first that is
// stuck or stopped is not done. The rest of those it prints too, as whoever waited is
// not told of them again. If all are done, it is how the job's check failed.
func jobOutcome(w io.Writer, j domain.Job) error {
	var first error
	for _, t := range j.Tasks {
		err := unfinished("task", t)
		switch {
		case err != nil && first == nil:
			first = err
		case t.Report != "":
			fmt.Fprintf(w, "%s: %s\n%s\n\n", t.Name, t.State, t.Report)
		}
	}
	if first == nil && j.FailedCheck() {
		return &exitError{code: exitFailed, err: errors.New(strings.TrimRight(j.CheckReport(), "\n"))}
	}
	return first
}
