package cli

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/script"
)

const taskUsage = `usage: floe task <command> [arguments]

Gives the coding agents in floe's windows tasks, which can follow on from
each other. floe types a task into its agent once that is free, along with
the reports of the tasks before it, and tells the agent that gave it once it
is done, stuck or stopped. That agent leads the job that its tasks make up:
see floe job help.

Commands:
  give TARGET PROMPT --name NAME [--after TASK]...
        give the agent in TARGET a task, and print its NAME. It starts once
        the agent has nothing else to do and, with --after, once TASK is
        done, or each TASK if there are several --after. An agent does its
        tasks one at a time, in the order they were given, and cannot give
        any while it works on one. A task takes the place of one with the
        same NAME that is stuck or stopped, and keeps its touches. An agent
        in a worktree where a job has frozen paths goes on there, held to
        them and to the touches of its task there, whoever gives the task:
        floe says so, with the paths and the job that froze them.
        An agent cannot give a task that is so limited to an agent without
        a worktree: add it to the job's file. Nor can it give a task whose
        reviewer's finding counted, and that none has passed since, to an
        agent outside the worktree of that task
  done REPORT [--task TASK]
        say that this window's agent has done its task, and what whoever
        goes on from it needs to know. That is the task it was last given:
        --task names an older one that was stuck or stopped, and is needed
        while the agent has two to go on with. TASK is a name, or a number
        as floe types it: '#7'. If the task has a check, floe runs it now,
        or once those before it have ended, and tells the agent if it fails.
        If its job file says what it may change, floe looks at that first.
        If it names a reviewer, floe then has the work reviewed, as
        committed. The agent shows as at work until floe knows, and calls
        nobody
  stuck WHY [--task TASK]
        say that this window's agent cannot go on with its task, and why
  pass
        say that this window's agent, which floe opened to review a task,
        found nothing wrong with it that a command can show. The task is
        then done, and floe closes the window
  fail PROBLEM --run COMMAND | --script FILE [--path PATH]...
        say that this window's agent, which floe opened to review a task,
        found a problem: PROBLEM in a line, and a shell COMMAND that shows
        it by exiting with other than 0, or a FILE with one of more lines.
        floe runs it in a clean checkout of the commit under review, not in
        the reviewer's folder. Only if it fails there does the finding
        count: the task then goes back to its agent, with the line, the
        command and the end of what it printed, and that takes one of its
        tries. The reviewer's window stays open, and floe has it review
        the task again once its agent says that it is done. If the command
        passes, floe says so here, and the reviewer hands in another or
        passes the task.
        For a task whose job froze paths or that has touches, each --path
        names a path that the task's agent would have to change to put the
        problem right, from the root of the checkout. floe goes by the
        reviewer's word for them. It refuses a finding that names a path
        which the agent may not change: that does not count, its command is
        not run, the agent hears nothing and no try is taken
  list [--json] [--sandbox-text]
        list the tasks: who does each, how far it is and for how long, the
        tasks it comes after and who gave it. One is waiting, working,
        checking while its check runs, check queued while that waits for
        other checks to end, reviewing while another agent reviews
        it, stuck, done, asks leader while its agent waits for an answer of
        the agent that leads it, needs you while it waits for yours, also
        before it can start on the task, quiet while floe cannot tell
        whether it does, or stopped if it ended without its agent saying it
        is done. One of a job with a name is retrying while floe waits to ask its
        agent to go on after a turn that failed: type to the agent to have it
        go on now, or drop the task to have floe leave it alone
  show TASK [--json] [--sandbox-text]
        print a task: its prompt, its report once it is done or stuck, and
        how its review stands if it has one, with the last finding that counted
  wait TASK [--timeout D] [--sandbox-text]
        wait until a task is done and print its report. Exits with 4 if it
        is stuck, or an agent that you lead asks you something, and 5 if
        it stopped or its job is paused, with why or the question on
        stderr, and with 3 if it was dropped
  drop TASK
        forget a task. Its agent is not told, and goes on if it had begun
  help  show this help

TASK is a name, or a number such as '#7'. An agent outside of a sandbox is
not told what one in there can have written, such as names, prompts and
reports, unless with --sandbox-text: hostile code can be behind it.

An agent that comes to rest with its task open is reminded of it once. If it
rests again, its task has stopped. What comes after a task that is stuck or
stopped waits until that is done after all, or given again.
Tasks are kept when floe restarts, also by floe kill-server, and carry on by
themselves: an agent goes on in its old conversation if floe can bring that
back, and is started again if floe started it. Otherwise its task stops, and
so does one that was brought back 3 times and got no further.
A check that was running runs again, and so does a review, with a new
reviewer: the window of one that waited to see its finding put right closes too.

` + script.TargetHelp + `

` + exitCodesHelp + `
`

func (a *App) runTask(args []string) error {
	return runGroup("task", taskUsage, args, map[string]func([]string) error{
		"give":  func(args []string) error { return a.giveTask("task", args) },
		"done":  func(args []string) error { return a.endTask("task", domain.TaskDone, args) },
		"stuck": func(args []string) error { return a.endTask("task", domain.TaskStuck, args) },
		"pass":  a.passTask,
		"fail":  a.failTask,
		"list":  a.listTasks,
		"show":  a.showTask,
		"wait":  a.waitTask,
		"drop":  a.dropTask,
	})
}

// runGroup runs one of the commands of a group such as floe task.
func runGroup(name, usage string, args []string, commands map[string]func([]string) error) error {
	if len(args) == 0 || isHelp(args[0]) {
		fmt.Print(usage)
		return nil
	}
	run, ok := commands[args[0]]
	if !ok {
		return usageErr(fmt.Errorf("unknown %s command %q; floe %s help lists them", name, args[0], name))
	}
	err := run(args[1:])
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(usage)
		return nil
	}
	return err
}

// giveTask is floe task give or, with called "job", floe job give, as it was named
// before. So it is with endTask.
func (a *App) giveTask(called string, args []string) error {
	flags := newFlags(called + " give")
	name := flags.String("name", "", "what to call it")
	var before []string
	flags.Func("after", "one that has to be done first", func(name string) error {
		if name == "" {
			return errors.New("it is empty")
		}
		before = append(before, name)
		return nil
	})
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 2, 2, "a TARGET and the PROMPT"); err != nil {
		return err
	}
	switch {
	case strings.TrimSpace(*name) == "":
		return usageErr(fmt.Errorf("%s: name the %s with --name, in a word or two", flags.Name(), called))
	case strings.TrimSpace(rest[1]) == "":
		return usageErr(fmt.Errorf("%s: the prompt is empty", flags.Name()))
	}
	return a.withServer(func(conn *serverConn) error {
		win, _, err := conn.resolve(rest[0])
		if err != nil {
			return err
		}
		from, err := conn.own()
		if err != nil {
			return err
		}
		t, err := conn.task(domain.GiveTask{Pane: win.Pane, Name: *name, Prompt: rest[1], After: before, From: from})
		if err != nil {
			return err
		}
		fmt.Println(t.Name)
		if jobs, err := conn.jobs(); err == nil {
			fmt.Fprint(os.Stderr, heldText(t, domain.ScopeIn(t, jobs)))
			for _, j := range jobs {
				if j.ID == t.Job && j.Paused() {
					fmt.Fprintf(os.Stderr, "floe: the task %q waits, as its job is %s: %s\n", t.Name, j.Why, j.PausedHelp())
				}
			}
		}
		return nil
	})
}

// heldText says what a task that was given by hand is held to and why, or "" if to nothing:
// whoever gave it named no worktree, and would learn it from the agent's failure otherwise.
func heldText(t domain.Task, scope domain.Scope) string {
	if t.Worktree == "" || !scope.Limits() {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "floe: the task %q goes on in the worktree %s, where its agent works, and is held to what holds there, which floe looks at before the task is done.", t.Name, t.Worktree)
	if len(scope.Frozen) > 0 {
		fmt.Fprintf(&b, " Frozen: %s.", scope.FrozenText())
	}
	if len(scope.Touches) > 0 {
		fmt.Fprintf(&b, " It may change only: %s, the touches of the task that it goes on from.", strings.Join(scope.Touches, ", "))
	}
	b.WriteString(" For other paths, add it to a job's file with a worktree and touches of its own. What a job holds there ends with floe job drop of that job\n")
	return b.String()
}

// task sends a command that answers with one task.
func (c *serverConn) task(cmd domain.Command) (domain.Task, error) {
	return oneTask(Request(c.client, cmd))
}

func oneTask(r domain.Result) (domain.Task, error) {
	switch {
	case r.Err != nil:
		return domain.Task{}, r.Err
	case r.Task == nil:
		return domain.Task{}, errors.New("the floe server did not say which task that is")
	}
	return *r.Task, nil
}

// ofPausedJob reports whether a result is about a task whose job is paused.
func ofPausedJob(r domain.Result) bool { return len(r.Jobs) == 1 && r.Jobs[0].Paused() }

func (a *App) endTask(called string, state domain.TaskState, args []string) error {
	flags := newFlags(called + " " + state.String())
	name := flags.String(called, "", "the one meant, if not the one last given")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	what := "a REPORT"
	if state == domain.TaskStuck {
		what = "a reason WHY"
	}
	if err := wantArgs(flags, rest, 1, 1, what); err != nil {
		return err
	}
	return a.withServer(func(conn *serverConn) error {
		from, err := conn.own()
		if err != nil {
			return err
		}
		if from == 0 {
			return fmt.Errorf("%s only works inside a floe window (%s is not set)", flags.Name(), PaneEnv)
		}
		r := Request(conn.client, domain.EndTask{From: from, Name: *name, State: state, Report: rest[0]})
		t, err := oneTask(r)
		if err != nil {
			return err
		}
		if t.Awaiting() && ofPausedJob(r) {
			fmt.Printf("The job of the %s %q is paused, so floe keeps what you said and looks at the %s once the job goes on. End your turn: if it is not done then, floe tells you here.\n", called, t.Name, called)
			return nil
		}
		if t.State == domain.TaskChecking && t.Scoping && len(t.Review) > 0 {
			then := ""
			if t.Check != "" {
				then = ", runs its check"
			}
			fmt.Printf("floe now looks at what the %s %q changed and committed%s, and then has another agent review it. End your turn: the %s is done if nothing is found, and if not floe tells you here.\n", called, t.Name, then, called)
			return nil
		}
		if t.State == domain.TaskChecking && t.Scoping {
			then := ""
			if t.Check != "" {
				then = " and its check passes"
			}
			fmt.Printf("floe now looks at what the %s %q changed. End your turn: the %s is done if all of that may change%s, and if not floe tells you here.\n", called, t.Name, called, then)
			return nil
		}
		if t.State == domain.TaskChecking {
			fmt.Printf("floe runs the check of the %s %q now, or once the checks before it have ended. End your turn: the %s is done if that passes, and if not floe tells you here.\n", called, t.Name, called)
			return nil
		}
		if t.State == domain.TaskReviewing {
			fmt.Printf("floe now has another agent review what the %s %q committed. End your turn: the %s is done if that finds nothing, and if not floe tells you here.\n", called, t.Name, called)
			return nil
		}
		fmt.Printf("The %s %q is %s.\n", called, t.Name, t.State)
		return nil
	})
}

func (a *App) passTask(args []string) error {
	flags := newFlags("task pass")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments"); err != nil {
		return err
	}
	return a.review(flags.Name(), domain.Verdict{Pass: true})
}

func (a *App) failTask(args []string) error {
	flags := newFlags("task fail")
	run := flags.String("run", "", "a shell command that shows the problem by failing")
	script := flags.String("script", "", "a file with such a command, of any number of lines")
	var paths []string
	flags.Func("path", "a path that the task's agent would have to change to put the problem right", func(p string) error {
		paths = append(paths, p)
		return nil
	})
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "the PROBLEM in a line, and --run COMMAND or --script FILE"); err != nil {
		return err
	}
	command := *run
	switch {
	case (*run == "") == (*script == ""):
		return usageErr(fmt.Errorf("%s: a finding counts only with a command that shows the problem by failing: give it with --run COMMAND, or with --script FILE", flags.Name()))
	case *script != "":
		text, err := os.ReadFile(*script)
		if err != nil {
			return fmt.Errorf("%s: %w", flags.Name(), err)
		}
		command = string(text)
	}
	return a.review(flags.Name(), domain.Verdict{Problem: rest[0], Command: command, Paths: paths})
}

// review hands in what the agent in this window, which reviews a task, says of it.
func (a *App) review(name string, v domain.Verdict) error {
	return a.withServer(func(conn *serverConn) error {
		from, err := conn.own()
		if err != nil {
			return err
		}
		if from == 0 {
			return fmt.Errorf("%s only works inside a floe window (%s is not set)", name, PaneEnv)
		}
		r := Request(conn.client, domain.ReviewTask{From: from, Verdict: v})
		t, err := oneTask(r)
		switch {
		case err != nil:
			return fmt.Errorf("%s: %w", name, err)
		case !v.Pass && ofPausedJob(r):
			fmt.Printf("The job of the task %q is paused, so floe keeps your finding and runs its command once the job goes on. End your turn, and leave this window open: floe tells you here what comes of it.\n", t.Name)
		case v.Pass:
			fmt.Printf("The task %q passed its review. floe closes this window now.\n", t.Name)
		default:
			fmt.Printf("floe runs the command in a clean checkout of the commit now, or once the checks before it have ended. End your turn: if it fails there, the finding counts and the task %q goes back to its agent. This window stays open: once that agent says again that the task is done, floe tells you here, to see whether it is put right. If the command does not fail, floe tells you here too.\n", t.Name)
		}
		return nil
	})
}

type taskJSON struct {
	ID int `json:"id"`
	// Job is missing for one whose job has no name.
	Job    string `json:"job,omitempty"`
	Name   string `json:"name"`
	Status string `json:"status"`
	// Task is Prompt as floe job show printed it when a task was called a job.
	Prompt string `json:"prompt,omitempty"`
	Task   string `json:"task,omitempty"`
	Agent  string `json:"agent"`
	// Target is missing once the agent's window has closed.
	Target string `json:"target,omitempty"`
	// By is missing for a task the user gave.
	By     string    `json:"by,omitempty"`
	After  []string  `json:"after,omitempty"`
	Since  time.Time `json:"since"`
	Report string    `json:"report,omitempty"`
	// The rest are of a task from a job file.
	Check    string `json:"check,omitempty"`
	Retry    *int   `json:"retry,omitempty"`
	Worktree string `json:"worktree,omitempty"`
	// Touches are the paths that it may change, and Base the commit that it began from.
	Touches []string `json:"touches,omitempty"`
	Base    string   `json:"base,omitempty"`
	// First is the commit that what is frozen is told against, if not Base.
	First string `json:"first,omitempty"`
	// Tip is the commit that its branch was at when floe found it done.
	Tip string `json:"tip,omitempty"`
	// Tries is how often it failed, and CheckFailure how its check did last, if it has
	// not passed since.
	Tries        int           `json:"tries,omitempty"`
	CheckFailure *checkFailure `json:"check_failure,omitempty"`
	// CheckRun is the last run of Check that ended. Changed is how many paths the task was
	// charged with when floe last looked, at Looked, and both are missing if it never did.
	// The breaches count the looks that found what it may not change, of each kind.
	// GivenAgain is how often it was given again under its name, and EarlierTries how many
	// tries failed before that.
	CheckRun        *runJSON   `json:"check_run,omitempty"`
	Changed         *int       `json:"changed,omitempty"`
	Looked          *time.Time `json:"looked,omitempty"`
	GivenAgain      int        `json:"given_again,omitempty"`
	EarlierTries    int        `json:"earlier_tries,omitempty"`
	FrozenBreaches  int        `json:"frozen_breaches,omitempty"`
	TouchesBreaches int        `json:"touches_breaches,omitempty"`
	OthersBreaches  int        `json:"others_breaches,omitempty"`
	LinkBreaches    int        `json:"link_breaches,omitempty"`
	// TurnFailure is why its agent's last turn failed, and RetryAt when floe asks it to go
	// on, for one that is retrying.
	TurnFailure string     `json:"turn_failure,omitempty"`
	RetryAt     *time.Time `json:"retry_at,omitempty"`
	// Review is the command that starts its reviewer, and Reviewed what came of that. Both
	// are missing for a task that is not reviewed.
	Review   string      `json:"review,omitempty"`
	Reviewed *reviewJSON `json:"reviewed,omitempty"`
}

// reviewJSON is how the review of a task stands. Status is "pending" before the first has
// ended, "running", "passed", "found" if a finding counted, "waived" if the task passed as
// none of the findings counted, or "missed" if it is done without a review, of which Why
// says the reason. Ended is when the last review did. Reviews counts those for which a reviewer was opened. Reviewer is the
// window of the one at work, and Findings the last that counted.
type reviewJSON struct {
	Status    string     `json:"status"`
	Why       string     `json:"why,omitempty"`
	Ended     *time.Time `json:"ended,omitempty"`
	Commit    string     `json:"commit,omitempty"`
	Reviews   int        `json:"reviews"`
	Counted   int        `json:"counted"`
	Dismissed int        `json:"dismissed"`
	// CheckLeft is how many paths the task's check left that are in no commit.
	CheckLeft int           `json:"check_left,omitempty"`
	Reviewer  string        `json:"reviewer,omitempty"`
	Findings  []findingJSON `json:"findings,omitempty"`
	// Refused is how many of Dismissed floe refused, and Refusals the last of them.
	Refused  int           `json:"refused,omitempty"`
	Refusals []refusalJSON `json:"refusals,omitempty"`
}

// findingJSON is a finding that counted: its command failed when floe ran it. Paths are
// what its reviewer said the task's agent would have to change, and Since what became of it.
type findingJSON struct {
	Problem string     `json:"problem"`
	Command string     `json:"command"`
	Commit  string     `json:"commit"`
	Run     *runJSON   `json:"run,omitempty"`
	Paths   []string   `json:"paths,omitempty"`
	Since   *sinceJSON `json:"since,omitempty"`
}

// sinceJSON is what became of a finding that counted. Status is "open" until a review of
// the task has ended since, "passed later" if a reviewer then passed a later commit, "not
// acted on" if one passed the same commit, or "never passed" if the task was done without
// a reviewer passing it. Commit is the one that the task was done at.
type sinceJSON struct {
	Status string     `json:"status"`
	Commit string     `json:"commit,omitempty"`
	At     *time.Time `json:"at,omitempty"`
	// SameReviewer is set if the reviewer that handed the finding in passed the task.
	SameReviewer bool `json:"same_reviewer,omitempty"`
	// GivenAgain is how often the task was given again before that, and Stuck is set if
	// its agent said that it was stuck.
	GivenAgain int  `json:"given_again,omitempty"`
	Stuck      bool `json:"stuck,omitempty"`
}

// refusalJSON is a finding that floe refused, as it named paths that the task may not
// change: each of Paths is one, with why.
type refusalJSON struct {
	Problem string    `json:"problem"`
	Paths   []string  `json:"paths"`
	Commit  string    `json:"commit,omitempty"`
	At      time.Time `json:"at"`
}

func toSinceJSON(f domain.Fate) *sinceJSON {
	out := &sinceJSON{
		Status: map[domain.Settling]string{
			domain.Unsettled: "open", domain.PassedLater: "passed later", domain.PassedAsItWas: "not acted on", domain.NeverPassed: "never passed",
		}[f.How],
		Commit: f.Commit, SameReviewer: f.Same, GivenAgain: f.Regiven, Stuck: f.Stuck,
	}
	if !f.At.IsZero() {
		out.At = &f.At
	}
	return out
}

func toReviewJSON(t domain.Task) *reviewJSON {
	if len(t.Review) == 0 && !t.Reviews.Known() {
		return nil
	}
	out := reviewsJSON(t.Reviews)
	if len(t.Review) > 0 {
		out.CheckLeft = t.CheckLeft()
	}
	// The one whose finding counted waits to review the task again.
	out.Reviewer = t.Finder.Target()
	if t.State == domain.TaskReviewing {
		out.Status, out.Why, out.Ended, out.Commit, out.Reviewer = "running", "", nil, t.Round.Commit, t.Round.Reviewer.Target()
	}
	return out
}

// reviewsJSON is what floe keeps of the reviews of a task, also of one that is no more.
func reviewsJSON(r domain.Reviews) *reviewJSON {
	status := map[domain.ReviewOutcome]string{
		domain.ReviewOpen: "pending", domain.ReviewPassed: "passed", domain.ReviewFound: "found",
		domain.ReviewWaived: "waived", domain.ReviewMissed: "missed",
	}[r.Outcome]
	out := &reviewJSON{Status: status, Why: r.Why, Commit: r.Commit, Reviews: r.Rounds, Counted: r.Counted, Dismissed: r.Dismissed, Refused: r.Refused}
	if !r.At.IsZero() {
		out.Ended = &r.At
	}
	for _, f := range r.Findings {
		out.Findings = append(out.Findings, findingJSON{Problem: f.Problem, Command: f.Command, Commit: f.Commit, Run: toRunJSON(f.Run), Paths: f.Paths, Since: toSinceJSON(f.Fate)})
	}
	for _, f := range r.Refusals {
		out.Refusals = append(out.Refusals, refusalJSON(f))
	}
	return out
}

// checkFailure has Scope set if no command failed, and Output has the paths that the
// task may not change.
type checkFailure struct {
	How    string `json:"how"`
	Output string `json:"output"`
	Scope  bool   `json:"scope,omitempty"`
	// Review is set if the command of a reviewer's finding failed, and not the task's check.
	Review bool `json:"review,omitempty"`
}

func toCheckFailure(f domain.CheckFailure) *checkFailure {
	if !f.Failed() {
		return nil
	}
	return &checkFailure{How: f.How, Output: f.Output.ForUser(), Scope: f.Scope, Review: f.Review}
}

// jobTask is a task with the job it is part of.
type jobTask struct {
	domain.Task
	job domain.Job
	// scope is what it may change, which other jobs in its worktree have a say in.
	scope domain.Scope
}

// tasksOf returns the tasks of all jobs, oldest first.
func tasksOf(jobs []domain.Job) []jobTask {
	var out []jobTask
	for _, j := range jobs {
		for _, t := range j.Tasks {
			out = append(out, jobTask{t, j, domain.ScopeIn(t, jobs)})
		}
	}
	slices.SortFunc(out, func(a, b jobTask) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

func toTaskJSON(t jobTask, all []jobTask) taskJSON {
	out := taskJSON{
		ID: int(t.ID), Job: t.job.Name, Name: t.Name, Status: t.Status(), Prompt: t.Prompt,
		Agent: t.Agent.Name.ForUser(), Target: t.Agent.Target(), By: t.job.Leader.Name.ForUser(),
		After: namesBefore(t, all), Since: t.Since, Report: t.Report.ForUser(),
		Check: t.Check, Worktree: t.Worktree, Touches: t.Touches, Base: t.Base, First: t.First, Tip: t.Tip, Tries: t.Tries, CheckFailure: toCheckFailure(t.Failure),
	}
	if t.Retry.Set {
		out.Retry = &t.Retry.Times
	}
	out.CheckRun, out.FrozenBreaches, out.TouchesBreaches = toRunJSON(t.Run), t.Breaches.Frozen, t.Breaches.Touches
	out.OthersBreaches, out.LinkBreaches = t.Breaches.Others, t.Breaches.Links
	out.GivenAgain, out.EarlierTries = t.Past.Times, t.Past.Tries
	if !t.Looked.At.IsZero() {
		out.Changed, out.Looked = &t.Looked.Changed, &t.Looked.At
	}
	if t.Retrying() {
		out.TurnFailure, out.RetryAt = t.TurnFailure.ForUser(), &t.RetryAt
	}
	out.Review, out.Reviewed = strings.Join(t.Review, " "), toReviewJSON(t.Task)
	return out
}

// namesBefore has the names of the tasks that one comes after.
func namesBefore(t jobTask, all []jobTask) []string {
	var out []string
	for _, o := range all {
		if slices.Contains(t.After, o.ID) {
			out = append(out, o.Name)
		}
	}
	return out
}

func (c *serverConn) jobs() ([]domain.Job, error) {
	r := Request(c.client, domain.ListJobs{})
	return r.Jobs, r.Err
}

func printJSON(v any) error { return writeJSON(os.Stdout, v) }

func (a *App) listTasks(args []string) error {
	asJSON, sandboxText, err := listFlags("task list", args)
	if err != nil {
		return err
	}
	return a.withServer(func(conn *serverConn) error {
		if inside, err := conn.said("tasks", "", asJSON); inside {
			return err
		}
		jobs, err := conn.jobs()
		if err != nil {
			return err
		}
		if _, jobs, err = a.told(conn, sandboxText, domain.Result{}, jobs); err != nil {
			return err
		}
		tasks := tasksOf(jobs)
		if !asJSON {
			return printTasks(os.Stdout, tasks, tasks, time.Now())
		}
		out := make([]taskJSON, len(tasks))
		for i, t := range tasks {
			out[i] = toTaskJSON(t, tasks)
		}
		return printJSON(out)
	})
}

// listFlags parses the arguments of a command that takes nothing but --json and
// --sandbox-text.
func listFlags(name string, args []string) (asJSON, sandboxText bool, err error) {
	flags := newFlags(name)
	flags.BoolVar(&asJSON, "json", false, "print JSON")
	flags.BoolVar(&sandboxText, sandboxTextFlag, false, sandboxTextHelp)
	rest, err := parseArgs(flags, args)
	if err != nil {
		return false, false, err
	}
	return asJSON, sandboxText, wantArgs(flags, rest, 0, 0, "no arguments")
}

// printTasks lists some of all tasks.
func printTasks(w io.Writer, tasks, all []jobTask, now time.Time) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TASK\tAGENT\tTARGET\tSTATUS\tFOR\tAFTER\tBY")
	for _, t := range tasks {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.Name, orDash(t.Agent.Name.ForUser()), orDash(t.Agent.Target()),
			statusAt(t.Status(), t.RetryAt, now), ago(now.Sub(t.Since)), orDash(strings.Join(namesBefore(t, all), ", ")), nameOrYou(t.job.Leader))
	}
	return tw.Flush()
}

// statusAt adds to the status of a task or job that is retrying when that is.
func statusAt(status string, retry, now time.Time) string {
	if status != "retrying" {
		return status
	}
	if left := retry.Sub(now); left >= time.Second {
		return "retrying in " + ago(left)
	}
	return "retrying soon"
}

func nameOrYou(p domain.Party) string {
	if p.IsUser() {
		return "you"
	}
	return p.Name.ForUser()
}

func (a *App) showTask(args []string) error {
	name, asJSON, sandboxText, err := showFlags("task show", "a TASK", args)
	if err != nil {
		return err
	}
	return a.withServer(func(conn *serverConn) error {
		if inside, err := conn.said("task", name, asJSON); inside {
			return err
		}
		from, err := conn.own()
		if err != nil {
			return err
		}
		r := Request(conn.client, domain.ShowTask{Name: name, From: from})
		if r.Err != nil {
			return r.Err
		}
		return a.printTask(conn, r, asJSON, sandboxText, toTaskJSON)
	})
}

func showFlags(command, what string, args []string) (name string, asJSON, sandboxText bool, err error) {
	flags := newFlags(command)
	flags.BoolVar(&asJSON, "json", false, "print JSON")
	flags.BoolVar(&sandboxText, sandboxTextFlag, false, sandboxTextHelp)
	rest, err := parseArgs(flags, args)
	if err != nil {
		return "", false, false, err
	}
	if err := wantArgs(flags, rest, 1, 1, what); err != nil {
		return "", false, false, err
	}
	return rest[0], asJSON, sandboxText, nil
}

func (a *App) printTask(c *serverConn, r domain.Result, asJSON, sandboxText bool, toJSON func(jobTask, []jobTask) taskJSON) error {
	if _, err := oneTask(r); err != nil {
		return err
	}
	jobs, err := c.jobs()
	if err != nil {
		return err
	}
	if r, jobs, err = a.told(c, sandboxText, r, jobs); err != nil {
		return err
	}
	return writeTask(os.Stdout, r, jobs, asJSON, toJSON)
}

func taskText(t jobTask, after string, now time.Time) string {
	var b strings.Builder
	if status := t.Status(); status == "retrying" {
		fmt.Fprintf(&b, "%s: %s, as its turn failed: %s\n", t.Name, statusAt(status, t.RetryAt, now), t.TurnFailure.ForUser())
	} else {
		fmt.Fprintf(&b, "%s: %s for %s\n", t.Name, status, ago(now.Sub(t.Since)))
	}
	fmt.Fprintf(&b, "Agent: %s", t.Agent.Name.ForUser())
	if target := t.Agent.Target(); target != "" {
		fmt.Fprintf(&b, " (%s)", target)
	}
	b.WriteString("\n")
	if t.job.Name != "" {
		fmt.Fprintf(&b, "Job: %s\n", t.job.Name)
	}
	if t.job.Paused() {
		fmt.Fprintf(&b, "Its job is %s: %s\n", t.job.Why, t.job.PausedHelp())
	}
	if t.job.Name == "" {
		fmt.Fprintf(&b, "Given by: %s\n", nameOrYou(t.job.Leader))
	} else if !t.job.Leader.IsUser() {
		fmt.Fprintf(&b, "Leader: %s\n", t.job.Leader.Name.ForUser())
	}
	if after != "" {
		fmt.Fprintf(&b, "After: %s\n", after)
	}
	if t.Check != "" {
		fmt.Fprintf(&b, "Check: %s\n", t.Check)
	}
	if len(t.Touches) > 0 {
		fmt.Fprintf(&b, "Touches: %s\n", strings.Join(t.Touches, ", "))
	}
	if len(t.scope.Frozen) > 0 && t.Worktree != "" {
		fmt.Fprintf(&b, "Frozen: %s\n", t.scope.FrozenText())
	}
	if len(t.Review) > 0 {
		fmt.Fprintf(&b, "Review: %s\nIts last review: %s\n", strings.Join(t.Review, " "), t.ReviewText())
	}
	if left := t.CheckLeftText(); left != "" {
		fmt.Fprintf(&b, "Outside its review: %s\n", left)
	}
	if target := t.Round.Reviewer.Target(); target != "" {
		fmt.Fprintf(&b, "Reviewer: %s (%s)\n", t.Round.Reviewer.Name.ForUser(), target)
	} else if target := t.Finder.Target(); target != "" {
		fmt.Fprintf(&b, "Reviewer: %s (%s), which waits to see its finding put right\n", t.Finder.Name.ForUser(), target)
	}
	fmt.Fprintf(&b, "\nTask:\n%s\n", t.Prompt)
	b.WriteString(decisionsText("Settled already, for all of its job", t.job))
	if t.Report.Any() {
		title := "Report"
		if t.State == domain.TaskStuck || t.State == domain.TaskStopped {
			title = "Why it is " + t.State.String()
		}
		fmt.Fprintf(&b, "\n%s:\n%s\n", title, t.Report.ForUser())
	}
	b.WriteString(failureText(t.Failure))
	if n := len(t.Reviews.Findings); n > 0 {
		f := t.Reviews.Findings[n-1]
		fmt.Fprintf(&b, "\nThe last finding of a reviewer that counted, at commit %s:\n%s\nIts command, which %s:\n%s\n", f.Commit, f.Problem, f.Run.Verdict(), f.Command)
	}
	return b.String()
}

// failureText is how a check failed and the end of its output, or "" if it did not.
func failureText(f domain.CheckFailure) string {
	if !f.Failed() {
		return ""
	}
	if f.Scope {
		return fmt.Sprintf("\nWhen its check last failed, %s:\n%s\n", f.How, f.Output.ForUser())
	}
	if f.Review {
		return fmt.Sprintf("\nWhen it was last reviewed, a finding counted: its command failed, %s, and the end of what it printed was:\n%s\n", f.How, cmp.Or(f.Output.ForUser(), "(nothing)"))
	}
	return fmt.Sprintf("\nWhen its check last failed, %s, the end of what it printed was:\n%s\n", f.How, cmp.Or(f.Output.ForUser(), "(nothing)"))
}

func (a *App) waitTask(args []string) error {
	return a.wait("task", args, func(name string, from domain.PaneID) domain.Command {
		return domain.ShowTask{Name: name, Wait: true, From: from}
	})
}

// wait waits for what a command about a task or a job, as called says, answers.
func (a *App) wait(called string, args []string, command func(name string, from domain.PaneID) domain.Command) error {
	flags := newFlags(called + " wait")
	timeout := flags.Duration("timeout", 0, "how long to wait at most")
	sandboxText := flags.Bool(sandboxTextFlag, false, sandboxTextHelp)
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "a "+strings.ToUpper(called)); err != nil {
		return err
	}
	return a.withServer(func(conn *serverConn) error {
		from, err := conn.own()
		if err != nil {
			return err
		}
		interrupted := make(chan os.Signal, 1)
		signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer signal.Stop(interrupted)
		var r domain.Result
		select {
		case r = <-conn.client.Request(command(rest[0], from)):
		case <-after(*timeout):
			return &exitError{code: exitTimeout, err: fmt.Errorf("timed out waiting for the %s %q to be done", called, rest[0])}
		case <-interrupted:
			return errInterrupted
		}
		if r, _, err = a.told(conn, *sandboxText, r, nil); err != nil {
			return err
		}
		switch {
		case errors.Is(r.Err, domain.ErrTaskDropped), errors.Is(r.Err, domain.ErrJobDropped):
			return &exitError{code: exitGone, err: r.Err}
		case r.Asked != "":
			return &exitError{code: exitBlocked, err: errors.New(r.Asked)}
		case r.Err == nil && r.Task == nil && len(r.Jobs) == 1:
			err := jobOutcome(os.Stdout, r.Jobs[0])
			// It is not told again what came of the job.
			if j := r.Jobs[0]; j.Name != "" && j.Over() && from != 0 && j.Leader.Pane == from {
				fmt.Println(j.Outcome())
			}
			return err
		}
		t, err := oneTask(r)
		if err != nil {
			return err
		}
		if err := unfinished(called, t); err != nil {
			return err
		}
		if !t.Ended() && ofPausedJob(r) {
			return pausedError(r.Jobs[0], nil)
		}
		fmt.Println(t.Report.ForUser())
		return nil
	})
}

// unfinished is why a task that is stuck or stopped is not done, or nil.
func unfinished(called string, t domain.Task) error {
	switch t.State {
	case domain.TaskStuck:
		return &exitError{code: exitBlocked, err: fmt.Errorf("the %s %q is stuck: %s", called, t.Name, t.Report.ForUser())}
	case domain.TaskStopped:
		return &exitError{code: exitFailed, err: fmt.Errorf("the %s %q stopped: %s%s", called, t.Name, t.Report.ForUser(), strings.TrimRight(failureText(t.Failure), "\n"))}
	}
	return nil
}

func (a *App) dropTask(args []string) error {
	return a.drop("task", args, func(name string, from domain.PaneID) domain.Command {
		return domain.DropTask{Name: name, From: from}
	})
}

func (a *App) drop(called string, args []string, command func(name string, from domain.PaneID) domain.Command) error {
	flags := newFlags(called + " drop")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "a "+strings.ToUpper(called)); err != nil {
		return err
	}
	return a.withServer(func(conn *serverConn) error {
		from, err := conn.own()
		if err != nil {
			return err
		}
		r := Request(conn.client, command(rest[0], from))
		if r.Err != nil {
			return r.Err
		}
		var dropped []domain.Task
		if r.Task != nil {
			dropped = append(dropped, *r.Task)
		} else {
			for _, j := range r.Jobs {
				dropped = append(dropped, j.Tasks...)
			}
		}
		for _, t := range dropped {
			// Who reads this is not worth asking for so little: floe's own words do for all.
			who := t.Agent.Name.Or(heard.Nowhere, cmp.Or(t.Agent.Target(), "its agent"))
			if t.State == domain.TaskWorking && !t.Retrying() {
				fmt.Fprintf(os.Stderr, "floe: %s was not told, and may still work on it\n", who)
			}
		}
		return nil
	})
}
