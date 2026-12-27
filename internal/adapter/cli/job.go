package cli

import (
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

Commands:
  list [--json]
        list the jobs: who leads each, how many of its tasks are done, what
        most needs someone in it, and its goal if it has one
  show JOB [--json]
        print a job: its goal, its leader and its tasks
  wait JOB [--timeout D]
        wait until every task of a job is done and print their reports.
        Exits as soon as a task is stuck, with 4, or has stopped, with 5,
        with why on stderr, and with 3 if the job was dropped. Give such a
        task again under the same name, or drop it, to wait for the rest
  drop JOB
        forget a job and its tasks. Their agents are not told, and go on
        with what they have begun
  help  show this help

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
	// Leader is missing for a job without one, and its target once its window has
	// closed.
	Leader       string     `json:"leader,omitempty"`
	LeaderTarget string     `json:"leader_target,omitempty"`
	Tasks        []taskJSON `json:"tasks"`
}

func toJobJSON(j domain.Job, all []jobTask) jobJSON {
	out := jobJSON{
		ID: int(j.ID), Name: j.Title(), Goal: j.Goal, Status: j.Status(),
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
			return printJobs(os.Stdout, jobs)
		}
		out, all := make([]jobJSON, len(jobs)), tasksOf(jobs)
		for i, j := range jobs {
			out[i] = toJobJSON(j, all)
		}
		return printJSON(out)
	})
}

func printJobs(w io.Writer, jobs []domain.Job) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "JOB\tLEADER\tTARGET\tDONE\tSTATUS\tGOAL")
	for _, j := range jobs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d of %d\t%s\t%s\n", j.Title(), orDash(j.Leader.Name), orDash(j.Leader.Target()),
			j.Done(), len(j.Tasks), j.Status(), orDash(strings.Join(strings.Fields(j.Goal), " ")))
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
	fmt.Fprintf(w, "%s: %s, %d of %d tasks done\n", j.Title(), j.Status(), j.Done(), len(j.Tasks))
	leader := orDash(j.Leader.Name)
	if target := j.Leader.Target(); target != "" {
		leader += " (" + target + ")"
	}
	fmt.Fprintf(w, "Leader: %s\n", leader)
	if j.Goal != "" {
		fmt.Fprintf(w, "\nGoal:\n%s\n", j.Goal)
	}
	if len(j.Tasks) == 0 {
		return nil
	}
	fmt.Fprintln(w)
	return printTasks(w, tasksOf([]domain.Job{j}), all, now)
}

// jobOutcome prints the reports of a job's tasks, and returns why the first that is
// stuck or stopped is not done. The rest of those it prints too, as whoever waited is
// not told of them again.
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
	return first
}
