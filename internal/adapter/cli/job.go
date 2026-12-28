package cli

import (
	"cmp"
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
        If all tasks are done, the job's checks run again.
        With frozen or touches it has to be in a git repository.
        A check with "before: fails" or "before: passes" is run first, in
        this folder: if it does not do that, nothing is started.
        --lead also takes over a job whose leader's window has closed.
        An agent changes the tasks of a job this way, but not its criteria
        or check, its frozen paths or its decisions, nor does it add any:
        only you can, by applying the file yourself, in a window without an
        agent. A file from an agent that has them otherwise is refused, and
        one that leaves them out keeps them. What you apply is yours from
        then on, also if an agent wrote it.
        Either all of it is done or, if anything is wrong, nothing.
        A job from standard input is then saved as .floe/jobs/JOB.yaml at
        the root of the project: edit and apply that to change the job. If
        that file is there and differs, nothing is applied
  list [--json]
        list the jobs: who leads each, how many of its tasks are done, what
        most needs someone in it, and its goal if it has one. It is checking
        while the job's check runs, failed if that did not pass, and retrying
        while floe waits to have the agent of a task go on after a failed turn.
        While floe checks a task, its agent shows as at work everywhere
  show JOB [--json]
        print a job: its goal, its leader, what is settled, its criteria
        with how the check of each went, who set those, and its tasks.
        floe goes by the window that a command is run from: "Set by the
        user" is what was applied from a window without an agent
  wait JOB [--timeout D]
        wait until every task of a job is done, and its check passed if it
        has one, and print their reports. Exits as soon as a task is stuck,
        or an agent that you lead asks you something, with 4, or a task has stopped or the job's check failed, with 5, with why on
        stderr, and with 3 if the job was dropped. Give such a task again
        under the same name, or drop it, to wait for the rest
  drop JOB
        forget a job and its tasks. Their agents are not told, and go on
        with what they have begun. No agent can drop a job whose criteria,
        frozen paths or decisions are not an agent's own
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
      touches: [api/**, go.mod]    # optional: all that it may change there
    button:
      agent: claude --model opus
      after: [api]                 # optional: tasks to be done first
      prompt: |
        Add an export button to the report page that calls GET /export.

With "leader: COMMAND" in place of --lead, floe opens that agent to lead the
job, and the tasks can be left for it to plan. In place of the one check,
criteria say what has to hold in the end, each with a check of its own:

  criteria:
    export:
      says: GET /export returns the report as CSV
      check: go test ./api/... -run Export
      before: fails                # optional: fails or passes, before the work

"frozen: [e2e/**, Makefile]" for the job names what no task may change. When
an agent says that its task is done, floe looks first at what changed in the
task's worktree since it began, committed or not, and the agent has to put
back what is frozen or not in its touches before the task's check runs.
Each task needs a worktree of its own for that. * and ? stay in one
folder, ** stands for any number of them, and a folder is all in it.

"decisions:" for the job is a list of what is settled already. Each agent is
told them with its task, and the leader when it is opened:

  decisions:
    - The export is CSV, not Excel
    - Dates are in UTC

All of the format is in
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
	// check failed when it last ran. Check is that of a job that names no criteria.
	Check        string          `json:"check,omitempty"`
	CheckFailure *checkFailure   `json:"check_failure,omitempty"`
	Criteria     []criterionJSON `json:"criteria,omitempty"`
	Frozen       []string        `json:"frozen,omitempty"`
	Decisions    []string        `json:"decisions,omitempty"`
	// SetBy is missing unless floe knows who last set the criteria, what is frozen or
	// the decisions.
	SetBy *setByJSON `json:"set_by,omitempty"`
	Dir   string     `json:"dir,omitempty"`
	// Leader is missing for a job without one, and its target once its window has
	// closed.
	Leader       string     `json:"leader,omitempty"`
	LeaderTarget string     `json:"leader_target,omitempty"`
	Tasks        []taskJSON `json:"tasks"`
}

// setByJSON has "user" or "agent" for each that the job has and floe knows of.
type setByJSON struct {
	Criteria  string `json:"criteria,omitempty"`
	Frozen    string `json:"frozen,omitempty"`
	Decisions string `json:"decisions,omitempty"`
}

// criterionJSON has no check for one that is for someone to judge, and no failure
// unless its check failed when it last ran.
type criterionJSON struct {
	Name         string        `json:"name"`
	Says         string        `json:"says,omitempty"`
	Check        string        `json:"check,omitempty"`
	Before       string        `json:"before,omitempty"`
	Status       string        `json:"status"`
	CheckFailure *checkFailure `json:"check_failure,omitempty"`
}

func toJobJSON(j domain.Job, all []jobTask) jobJSON {
	out := jobJSON{
		ID: int(j.ID), Name: j.Title(), Goal: j.Goal, Status: j.Status(), Dir: j.Dir,
		Leader: j.Leader.Name, LeaderTarget: j.Leader.Target(), Tasks: []taskJSON{}, Frozen: j.Frozen, Decisions: j.Decisions,
	}
	if j.Authors != (domain.Authors{}) {
		out.SetBy = &setByJSON{Criteria: j.Authors.Criteria.String(), Frozen: j.Authors.Frozen.String(), Decisions: j.Authors.Decisions.String()}
	}
	for _, c := range j.Criteria {
		if c.Name == "" {
			out.Check, out.CheckFailure = c.Check, toCheckFailure(c.Failure)
			continue
		}
		out.Criteria = append(out.Criteria, criterionJSON{
			Name: c.Name, Says: c.Says, Check: c.Check, Before: c.Before.String(), Status: c.Status(), CheckFailure: toCheckFailure(c.Failure),
		})
	}
	for _, t := range j.Tasks {
		out.Tasks = append(out.Tasks, toTaskJSON(jobTask{Task: t, job: j}, all))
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
	for _, c := range j.Criteria {
		if c.Name == "" {
			fmt.Fprintf(w, "Check: %s\n", c.Check)
		}
	}
	if len(j.Frozen) > 0 {
		fmt.Fprintf(w, "Frozen: %s\n", strings.Join(j.Frozen, ", "))
	}
	fmt.Fprint(w, setBy(j))
	if j.Goal != "" {
		fmt.Fprintf(w, "\nGoal:\n%s\n", j.Goal)
	}
	fmt.Fprint(w, decisionsText("Decisions", j))
	printCriteria(w, j)
	if len(j.Tasks) == 0 {
		return nil
	}
	fmt.Fprintln(w)
	return printTasks(w, tasksOf([]domain.Job{j}), all, now)
}

// setBy has a line for the user and one for agents, with what each last set of the job.
func setBy(j domain.Job) string {
	criteria := "criteria"
	if len(j.Criteria) == 1 && j.Criteria[0].Name == "" {
		criteria = "check"
	}
	var out string
	for _, who := range []domain.Author{domain.ByUser, domain.ByAgent} {
		var set []string
		for i, by := range []domain.Author{j.Authors.Criteria, j.Authors.Frozen, j.Authors.Decisions} {
			if by == who {
				set = append(set, []string{criteria, "frozen paths", "decisions"}[i])
			}
		}
		if len(set) > 0 {
			out += fmt.Sprintf("Set by %s: %s\n", map[domain.Author]string{domain.ByUser: "the user", domain.ByAgent: "an agent"}[who], strings.Join(set, ", "))
		}
	}
	return out
}

// decisionsText lists what a job has as settled, below a title, or is "" if nothing is.
func decisionsText(title string, j domain.Job) string {
	if len(j.Decisions) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n%s:\n", title)
	for _, d := range j.Decisions {
		fmt.Fprintf(&b, "  - %s\n", strings.ReplaceAll(d, "\n", "\n    "))
	}
	return b.String()
}

// printCriteria says of each what has to hold, the check that shows it and how that
// went, and then what those that failed printed.
func printCriteria(w io.Writer, j domain.Job) {
	named := false
	for _, c := range j.Criteria {
		if c.Name == "" {
			continue
		}
		if !named {
			fmt.Fprint(w, "\nCriteria:\n")
			named = true
		}
		status := c.Status()
		switch {
		case c.Check == "":
			status = "no check, so for its leader or you to judge"
		case c.State == domain.CheckFailed:
			status += ", " + c.Failure.How
		}
		fmt.Fprintf(w, "  %s: %s\n", c.Name, status)
		if c.Says != "" {
			fmt.Fprintf(w, "    %s\n", strings.ReplaceAll(c.Says, "\n", "\n    "))
		}
		if c.Check != "" {
			before := map[domain.Before]string{
				domain.BeforeFails: " (it failed before the work, as it had to)", domain.BeforePasses: " (it passed before the work, as it had to)",
			}[c.Before]
			fmt.Fprintf(w, "    check: %s%s\n", strings.ReplaceAll(c.Check, "\n", "\n    "), before)
		}
	}
	for _, c := range j.Failed() {
		if c.Name == "" {
			fmt.Fprint(w, failureText(c.Failure))
			continue
		}
		fmt.Fprintf(w, "\nWhen %s last failed, %s, the end of what it printed was:\n%s\n", c.Called(), c.Failure.How, cmp.Or(c.Failure.Output, "(nothing)"))
	}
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
