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
  apply FILE [--lead] [--session S] [--outside]
        begin the job that FILE describes, or - for standard input: open an
        agent for each task, tiled on a page of the job, and hand each its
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
        then on, also if an agent wrote it. So it is with the check and the
        review of a task, once a finding of its reviewer counted and until a
        reviewer passes it.
        A job with "sandbox: true", or that is applied from inside a
        sandbox, is all in that sandbox, with its checks and reviewers, and
        stays there under its name. --outside runs a new job outside any
        sandbox, whatever your setting says. floe asks for it in a project
        where programs have run in one.
        Either all of it is done or, if anything is wrong, nothing.
        A job from standard input is then saved as .floe/jobs/JOB.yaml at
        the root of the project: edit and apply that to change the job. If
        that file is there and differs, nothing is applied
  pause JOB
        have floe hand out, check and review nothing for a job, and tell its
        leader and its agents nothing, until floe job resume. An agent in the
        middle of a turn ends it, and what it then says with floe task done or
        floe task stuck is kept. A check or review that runs is ended, and
        begins anew once the job goes on. Tasks can be added meanwhile, and
        wait. The job stays paused when floe restarts, while one that is not
        paused carries on by itself, also after floe kill-server. Only you and its
        leader can pause or resume a job, and not one that is over
  resume JOB
        have a paused job go on, from how its tasks are by now
  list [--json] [--sandbox-text]
        list the jobs: who leads each, how many of its tasks are done, what
        most needs someone in it, and its goal if it has one. It is checking
        while the job's check runs, check queued while that waits for others
        to end, failed if that did not pass, and retrying
        while floe waits to have the agent of a task go on after a failed turn.
        One that is paused says by whom.
        While floe checks a task or has it reviewed, its agent shows as at
        work everywhere
  show JOB [--json] [--sandbox-text]
        print a job: its goal, its leader and its receipt, and then its
        tasks. The receipt is what floe itself knows of how the job went,
        always in the same form: each criterion with what its check did
        before the work and after it, what is frozen and which task changed
        it how often, for each task how its check went, how many paths
        it changed and what came of its review, with the command and exit
        code of each finding that counted and what became of it since: a
        reviewer passed a later commit, or it was not acted on, with what
        floe saw happen. Then who set the criteria, the frozen
        paths and the decisions, those decisions, and each question that an
        agent answered in place of you, with the answer, and what an agent
        did for a task that was stuck: gave it again, dropped it or applied
        the job's file, with why it was stuck in its agent's words. No agent
        writes any of it: what agents report is in floe task show.
        "So far" above it is what a job from a file has taken: the tasks it
        began with and has now, those dropped, the agents it opened or took
        in, how often a task was given again, and how long it has run.
        --json has it as cost. Its leader is told the same with each
        report, once the job has had more tasks than it began with.
        floe goes by the window that a command is run from: "Set by the
        user" is what was applied from a window without an agent
  proof JOB [--markdown] [--sandbox-text]
        print the proof of a job, the short form of its receipt to show when
        the job is over: how much of what it is held to floe saw itself, and
        then each criterion and task. "shown" is what has a check that floe
        ran and that passed, and it says whether that failed before the
        work. The check of a task ran when that was done, and not again at
        the end. A task must also have been passed by its reviewer, if it
        has one or ever had a finding that counted, and have kept to what it
        may change. What has no check is "on someone's
        word", and what "failed", is "not done" or was "dropped" is never
        counted as shown. A job that is not over has one too, which says so.
        --markdown prints it as a block of code for a pull request or a
        leader's report, in which nothing that someone wrote in the job can
        act as Markdown
  output JOB [CRITERION] [--before] [--task TASK [--finding N]]
        [--sandbox-text]
        print all that a check printed when it last ran: the job's own
        check, that of CRITERION, or that of TASK. --before is the run
        before any of the work, of a criterion that says what it does then.
        --finding N is the command of the Nth finding of TASK's reviewers
        that counted, as the receipt numbers them.
        Of more than 2 MiB floe keeps the first and the last MiB, with a
        line between them that says so. It is printed as text, without
        what only a terminal understands: floe job show --json has the
        file as output. floe keeps it as long as it has the job, and for
        the last run only
  wait JOB [--timeout D] [--sandbox-text]
        wait until every task of a job is done, and its check passed if it
        has one, and print their reports. Exits as soon as a task is stuck,
        or an agent that you lead asks you something, with 4, or a task has
        stopped, the job's check failed or the job is paused, with 5, with why on
        stderr, and with 3 if the job was dropped. Give such a task again
        under the same name, or drop it, to wait for the rest
  drop JOB
        forget a job and its tasks. Their agents are not told, and go on
        with what they have begun. No agent can drop a job whose criteria,
        frozen paths or decisions are not an agent's own
  help  show this help

JOB is a name, or a number such as '#3'. An agent outside of a sandbox is not
told what one in there can have written, such as the goal of a job there and
the reports of its tasks, unless with --sandbox-text: hostile code can be
behind it. output is refused to it then.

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
      review: claude               # optional: an agent that reviews it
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

"review: COMMAND" on a task has floe open that agent once the task's check has
passed, in a checkout of its own of what the task's branch has committed. It
is told the goal, the criteria, the decisions, the task and what changed, and
passes the task with floe task pass or hands in a finding with floe task fail:
a line, and a shell command that shows the problem. floe runs that command in
a clean checkout, and only if it fails does the task go back to its agent, as
after a failed check. The task needs a worktree for that. The reviewer is told
what is frozen for the task and what it touches, and names with --path what
the task's agent would have to change: floe refuses a finding that names what
the agent may not change, and goes by the reviewer's word for that. The
reviewer whose finding counted stays, and reviews the task again once its
agent says that it is done: floe opens another only if that one is gone.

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
		"give":   func(args []string) error { return a.giveTask("job", args) },
		"done":   func(args []string) error { return a.endTask("job", domain.TaskDone, args) },
		"stuck":  func(args []string) error { return a.endTask("job", domain.TaskStuck, args) },
		"apply":  a.applyJob,
		"list":   a.listJobs,
		"show":   a.showJob,
		"proof":  a.proveJob,
		"output": a.jobOutput,
		"wait": func(args []string) error {
			return a.wait("job", args, func(name string, from domain.PaneID) domain.Command {
				return domain.ShowJob{Name: name, Wait: true, From: from}
			})
		},
		"pause": func(args []string) error {
			return a.switchJob("pause", args, func(name string, from domain.PaneID) domain.Command {
				return domain.PauseJob{Name: name, From: from}
			})
		},
		"resume": func(args []string) error {
			return a.switchJob("resume", args, func(name string, from domain.PaneID) domain.Command {
				return domain.ResumeJob{Name: name, From: from}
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
	// Paused is why the job is paused, and PausedSince since when. Both are missing for one
	// that is not.
	Paused      string     `json:"paused,omitempty"`
	PausedSince *time.Time `json:"paused_since,omitempty"`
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
	// CheckRun is the last run of Check, if floe kept how it went.
	CheckRun *runJSON `json:"check_run,omitempty"`
	// Answers are the questions of its agents that another agent answered in place of the
	// user, oldest first, and AnswersLost how many older ones floe no longer has.
	Answers     []answeredJSON `json:"answers,omitempty"`
	AnswersLost int            `json:"answers_lost,omitempty"`
	// Dropped are its tasks that were dropped, with what floe had found of each.
	Dropped     []droppedJSON `json:"dropped,omitempty"`
	DroppedLost int           `json:"dropped_lost,omitempty"`
	// Leader is missing for a job without one, and its target once its window has
	// closed.
	Leader       string `json:"leader,omitempty"`
	LeaderTarget string `json:"leader_target,omitempty"`
	// Cost is missing for a job without a name, of which floe counts nothing.
	Cost  *costJSON  `json:"cost,omitempty"`
	Tasks []taskJSON `json:"tasks"`
}

// costJSON is what a job has taken so far. Tasks is how many it has now, which the
// list of them repeats, and Seconds how long it has run, until its last task was done.
type costJSON struct {
	PlannedTasks int `json:"planned_tasks"`
	Tasks        int `json:"tasks"`
	Dropped      int `json:"dropped"`
	Agents       int `json:"agents"`
	GivenAgain   int `json:"given_again"`
	Seconds      int `json:"seconds"`
}

// runJSON is a run of a check that ended. ExitCode is missing for one that did not run
// to its end, of which How says why. Output is the file with all that it printed, of
// Printed bytes, and is missing if floe kept none. Cut says that the file lacks the
// middle of them.
type runJSON struct {
	Ended    time.Time `json:"ended"`
	TookMS   int64     `json:"took_ms"`
	Passed   bool      `json:"passed"`
	ExitCode *int      `json:"exit_code,omitempty"`
	How      string    `json:"how,omitempty"`
	Output   string    `json:"output,omitempty"`
	Printed  int64     `json:"printed"`
	Cut      bool      `json:"cut,omitempty"`
}

func toRunJSON(r domain.CheckRun) *runJSON {
	if !r.Known() {
		return nil
	}
	out := &runJSON{Ended: r.Ended, TookMS: r.Took.Milliseconds(), Passed: r.Passed(), Output: r.Output, Printed: r.Printed, Cut: r.Cut}
	if r.Exited {
		out.ExitCode = &r.Code
	} else {
		out.How = r.How
	}
	return out
}

// droppedJSON is a task that was dropped: what it was in then, how many of its tries had
// failed, and how often floe had found each kind of breach.
type droppedJSON struct {
	At              time.Time `json:"at"`
	Name            string    `json:"name"`
	Status          string    `json:"status"`
	Tries           int       `json:"tries"`
	FrozenBreaches  int       `json:"frozen_breaches,omitempty"`
	TouchesBreaches int       `json:"touches_breaches,omitempty"`
	OthersBreaches  int       `json:"others_breaches,omitempty"`
	LinkBreaches    int       `json:"link_breaches,omitempty"`
	// Reviewed is missing for one that no reviewer was opened for.
	Reviewed *reviewJSON `json:"reviewed,omitempty"`
}

// answeredJSON is a question that one agent asked about its task and another answered,
// or with Did what the agent By did for a task whose agent had said that it was stuck:
// "gave again", "dropped" or "applied", which is the job's file, with the tasks that this
// Added and Changed. Stuck is then why, in the words of the task's agent, since StuckAt.
type answeredJSON struct {
	At      time.Time          `json:"at"`
	Task    string             `json:"task"`
	Asker   string             `json:"asker"`
	By      string             `json:"by"`
	Items   []answeredItemJSON `json:"items"`
	Did     string             `json:"did,omitempty"`
	Added   []string           `json:"added,omitempty"`
	Changed []string           `json:"changed,omitempty"`
	Stuck   string             `json:"stuck,omitempty"`
	StuckAt *time.Time         `json:"stuck_at,omitempty"`
}

// answeredItemJSON has the options as "1. Label", and MoreOptions if floe kept only the
// first of them.
type answeredItemJSON struct {
	Question    string   `json:"question"`
	Options     []string `json:"options,omitempty"`
	MoreOptions int      `json:"more_options,omitempty"`
	Answer      string   `json:"answer"`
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
	// BeforeRun is the run before any of the work, and CheckRun the last one after it.
	BeforeRun *runJSON `json:"before_run,omitempty"`
	CheckRun  *runJSON `json:"check_run,omitempty"`
}

func toJobJSON(j domain.Job, all []jobTask, now time.Time) jobJSON {
	out := jobJSON{
		ID: int(j.ID), Name: j.Title(), Goal: j.Goal, Status: j.Status(), Dir: j.Dir,
		Leader: j.Leader.Name.ForUser(), LeaderTarget: j.Leader.Target(), Tasks: []taskJSON{}, Frozen: j.Frozen, Decisions: j.Decisions,
	}
	if j.Paused() {
		out.Paused, out.PausedSince = j.Why, &j.Since
	}
	if j.Authors != (domain.Authors{}) {
		out.SetBy = &setByJSON{Criteria: j.Authors.Criteria.String(), Frozen: j.Authors.Frozen.String(), Decisions: j.Authors.Decisions.String()}
	}
	if c := j.Cost(now); c.Counted() {
		out.Cost = &costJSON{PlannedTasks: c.Planned, Tasks: c.Tasks, Dropped: c.Dropped, Agents: c.Agents, GivenAgain: c.Regiven, Seconds: int(c.For.Seconds())}
	}
	for _, c := range j.Criteria {
		if c.Name == "" {
			out.Check, out.CheckFailure, out.CheckRun = c.Check, toCheckFailure(c.Failure), toRunJSON(c.Run)
			continue
		}
		out.Criteria = append(out.Criteria, criterionJSON{
			Name: c.Name, Says: c.Says, Check: c.Check, Before: c.Before.String(), Status: c.Status(), CheckFailure: toCheckFailure(c.Failure),
			BeforeRun: toRunJSON(c.Trial), CheckRun: toRunJSON(c.Run),
		})
	}
	out.AnswersLost, out.DroppedLost = j.AnswersLost, j.DroppedLost
	for _, d := range j.Dropped {
		dropped := droppedJSON{At: d.At, Name: d.Name, Status: d.State.String(), Tries: d.Tries,
			FrozenBreaches: d.Breaches.Frozen, TouchesBreaches: d.Breaches.Touches, OthersBreaches: d.Breaches.Others, LinkBreaches: d.Breaches.Links}
		if d.Reviews.Known() {
			dropped.Reviewed = reviewsJSON(d.Reviews)
		}
		out.Dropped = append(out.Dropped, dropped)
	}
	for _, a := range j.Answers {
		answered := answeredJSON{At: a.At, Task: a.Task, Asker: a.Asker, By: a.By, Items: []answeredItemJSON{}}
		if did := a.Decided; did.How != domain.NoDecision {
			answered.Did = map[domain.Decision]string{domain.GaveAgain: "gave again", domain.DroppedIt: "dropped", domain.AppliedFile: "applied"}[did.How]
			answered.Added, answered.Changed, answered.Stuck, answered.StuckAt = did.Added, did.Changed, a.Stuck, &a.StuckAt
		}
		for _, it := range a.Items {
			answered.Items = append(answered.Items, answeredItemJSON{Question: it.Text, Options: it.Options, MoreOptions: it.More, Answer: it.Answer})
		}
		out.Answers = append(out.Answers, answered)
	}
	for _, t := range j.Tasks {
		out.Tasks = append(out.Tasks, toTaskJSON(jobTask{Task: t, job: j}, all))
	}
	return out
}

func (a *App) listJobs(args []string) error {
	asJSON, sandboxText, err := listFlags("job list", args)
	if err != nil {
		return err
	}
	return a.withServer(func(conn *serverConn) error {
		if inside, err := conn.said("jobs", "", asJSON); inside {
			return err
		}
		jobs, err := conn.jobs()
		if err != nil {
			return err
		}
		if _, jobs, err = a.told(conn, sandboxText, domain.Result{}, jobs); err != nil {
			return err
		}
		if !asJSON {
			return printJobs(os.Stdout, jobs, time.Now())
		}
		out, all := make([]jobJSON, len(jobs)), tasksOf(jobs)
		for i, j := range jobs {
			out[i] = toJobJSON(j, all, time.Now())
		}
		return printJSON(out)
	})
}

func printJobs(w io.Writer, jobs []domain.Job, now time.Time) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "JOB\tLEADER\tTARGET\tDONE\tSTATUS\tGOAL")
	for _, j := range jobs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d of %d\t%s\t%s\n", j.Title(), orDash(j.Leader.Name.ForUser()), orDash(j.Leader.Target()),
			j.Done(), len(j.Tasks), jobStatus(j, now), orDash(strings.Join(strings.Fields(j.Goal), " ")))
	}
	return tw.Flush()
}

// jobStatus is the status of a job, with why if it is paused.
func jobStatus(j domain.Job, now time.Time) string {
	switch status := statusAt(j.Status(), j.RetryAt(), now); {
	case !j.Paused():
		return status
	case j.Over():
		return status + ", " + j.Why
	}
	return j.Why
}

// switchJob pauses or resumes a job, as called says.
func (a *App) switchJob(called string, args []string, command func(name string, from domain.PaneID) domain.Command) error {
	flags := newFlags("job " + called)
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "a JOB"); err != nil {
		return err
	}
	return a.withServer(func(conn *serverConn) error {
		from, err := conn.own()
		if err != nil {
			return err
		}
		return Request(conn.client, command(rest[0], from)).Err
	})
}

func (a *App) showJob(args []string) error {
	name, asJSON, sandboxText, err := showFlags("job show", "a JOB", args)
	if err != nil {
		return err
	}
	return a.withServer(func(conn *serverConn) error {
		if inside, err := conn.said("job", name, asJSON); inside {
			return err
		}
		from, err := conn.own()
		if err != nil {
			return err
		}
		r := Request(conn.client, domain.ShowJob{Name: name, From: from})
		if r.Err != nil {
			return r.Err
		}
		if r.Task != nil || len(r.Jobs) != 1 {
			return a.printTask(conn, r, asJSON, sandboxText, func(t jobTask, all []jobTask) taskJSON {
				out := toTaskJSON(t, all)
				out.Task, out.Prompt = out.Prompt, ""
				return out
			})
		}
		jobs, err := conn.jobs()
		if err != nil {
			return err
		}
		if r, jobs, err = a.told(conn, sandboxText, r, jobs); err != nil {
			return err
		}
		j, all := r.Jobs[0], tasksOf(jobs)
		if asJSON {
			return printJSON(toJobJSON(j, all, time.Now()))
		}
		return printJob(os.Stdout, j, all, time.Now())
	})
}

func printJob(w io.Writer, j domain.Job, all []jobTask, now time.Time) error {
	fmt.Fprintf(w, "%s: %s, %d of %d tasks done\n", j.Title(), jobStatus(j, now), j.Done(), len(j.Tasks))
	leader := orDash(j.Leader.Name.ForUser())
	if target := j.Leader.Target(); target != "" {
		leader += " (" + target + ")"
	}
	fmt.Fprintf(w, "Leader: %s\n", leader)
	if j.Paused() {
		fmt.Fprintf(w, "Paused for %s: %s\n", ago(now.Sub(j.Since)), j.PausedHelp())
	}
	if c := j.Cost(now); c.Counted() {
		fmt.Fprintf(w, "So far: %s\n", c)
	}
	if j.Goal != "" {
		fmt.Fprintf(w, "\nGoal:\n%s\n", j.Goal)
	}
	fmt.Fprintln(w)
	printReceipt(w, j)
	for _, c := range j.Failed() {
		if c.Name == "" {
			fmt.Fprint(w, failureText(c.Failure))
			continue
		}
		fmt.Fprintf(w, "\nWhen %s last failed, %s, the end of what it printed was:\n%s\n", c.Called(), c.Failure.How, cmp.Or(c.Failure.Output.ForUser(), "(nothing)"))
	}
	for _, t := range j.Tasks {
		if t.State == domain.TaskStopped {
			fmt.Fprintf(w, "\nWhy %q stopped:\n%s\n", t.Name, t.Report.ForUser())
		}
	}
	if len(j.Tasks) == 0 {
		return nil
	}
	fmt.Fprintln(w)
	return printTasks(w, tasksOf([]domain.Job{j}), all, now)
}

// printHeld prints what a job is held to and how far it is, for whoever applied it. Its
// receipt is longer, and what floe job show prints.
func printHeld(w io.Writer, j domain.Job, all []jobTask, now time.Time) error {
	fmt.Fprintf(w, "%s: %s, %d of %d tasks done\n", j.Title(), jobStatus(j, now), j.Done(), len(j.Tasks))
	leader := orDash(j.Leader.Name.ForUser())
	if target := j.Leader.Target(); target != "" {
		leader += " (" + target + ")"
	}
	fmt.Fprintf(w, "Leader: %s\n", leader)
	if j.Paused() {
		fmt.Fprintf(w, "Paused for %s: %s\n", ago(now.Sub(j.Since)), j.PausedHelp())
	}
	if c := j.Cost(now); c.Counted() {
		fmt.Fprintf(w, "So far: %s\n", c)
	}
	for _, c := range j.Criteria {
		if c.Name == "" {
			fmt.Fprintf(w, "Check: %s\n", c.Check)
		}
	}
	if len(j.Frozen) > 0 {
		fmt.Fprintf(w, "Frozen: %s\n", strings.Join(j.Frozen, ", "))
	}
	for _, line := range j.SetBy() {
		fmt.Fprintln(w, line)
	}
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
		fmt.Fprintf(w, "\nWhen %s last failed, %s, the end of what it printed was:\n%s\n", c.Called(), c.Failure.How, cmp.Or(c.Failure.Output.ForUser(), "(nothing)"))
	}
}

// printReceipt prints what floe itself knows of how a job went, in the form that
// domain.Job.Receipt gives it, with times as they are here.
func printReceipt(w io.Writer, j domain.Job) { fmt.Fprint(w, receiptText(j.Receipt(time.Local))) }

func receiptText(lines []domain.ReceiptLine) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(strings.TrimRight(strings.Repeat("  ", l.Indent)+l.Text, " ") + "\n")
	}
	return b.String()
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

// jobOutcome prints the reports of a job's tasks, and returns why the first that is
// stuck or stopped is not done, or that the job is paused. The rest of those it prints too,
// as whoever waited is not told of them again. If all are done, it is how the job's check failed.
func jobOutcome(w io.Writer, j domain.Job) error {
	var first error
	for _, t := range j.Tasks {
		err := unfinished("task", t)
		switch {
		case err != nil && first == nil:
			first = err
		case t.Report.Any():
			fmt.Fprintf(w, "%s: %s\n%s\n\n", t.Name, t.State, t.Report.ForUser())
		}
	}
	if j.Paused() && !j.Over() {
		return pausedError(j, first)
	}
	if first == nil && j.FailedCheck() {
		return &exitError{code: exitFailed, err: errors.New(strings.TrimRight(j.CheckReport(), "\n"))}
	}
	return first
}

// pausedError ends the wait for a job that is paused, or for a task of it. also is what
// else keeps it from being done, or nil.
func pausedError(j domain.Job, also error) error {
	text := fmt.Sprintf("the job %q is %s, and %s", j.Title(), j.Why, j.PausedHelp())
	if also != nil {
		text += "\nAlso, " + also.Error()
	}
	return &exitError{code: exitFailed, err: errors.New(text)}
}
