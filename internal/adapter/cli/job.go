package cli

import (
	"encoding/json"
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
	"github.com/thomassbooth/floe/internal/script"
)

const jobUsage = `usage: floe job <command> [arguments]

Gives the coding agents in floe's windows jobs, which can follow on from
each other. floe types a job into its agent once that is free, along with
the reports of the jobs before it, and tells the agent that gave it once it is
done, stuck or stopped.

Commands:
  give TARGET TASK --name NAME [--after JOB]...
        give the agent in TARGET a job, and print its NAME. It starts once
        the agent has nothing else to do and, with --after, once JOB is
        done, or each JOB if there are several --after. An agent does its jobs one at a time, in the order they were
        given, and cannot give any while it works on one. A job takes the
        place of one with the same NAME that is stuck or stopped
  done REPORT [--job JOB]
        say that this window's agent has done its job, and what whoever
        goes on from it needs to know. That is the job it was last given:
        --job names an older one that was stuck or stopped
  stuck WHY [--job JOB]
        say that this window's agent cannot go on with its job, and why
  list [--json]
        list the jobs: who does each, how far it is and for how long, the
        jobs it comes after and who gave it. One is waiting, working, stuck,
        done, needs you while its agent waits for an answer, also before
        it can start on the job, quiet while
        floe cannot tell whether it does, or stopped if it ended without
        its agent saying it is done
  show JOB [--json]
        print a job: its task, and its report once it is done or stuck
  wait JOB [--timeout D]
        wait until a job is done and print its report. Exits with 4 if it
        is stuck and 5 if it stopped, with why on stderr, and with 3 if it
        was dropped
  drop JOB
        forget a job. Its agent is not told, and goes on if it had begun
  help  show this help

An agent that comes to rest with its job open is reminded of it once. If it
rests again, its job has stopped. What comes after a job that is stuck or
stopped waits until that is done after all, or given again.
Jobs are kept when floe restarts, but those not done by then have stopped.

` + script.TargetHelp + `

` + exitCodesHelp + `
`

func (a *App) runJob(args []string) error {
	if len(args) == 0 || isHelp(args[0]) {
		fmt.Print(jobUsage)
		return nil
	}
	commands := map[string]func([]string) error{
		"give":  a.giveJob,
		"done":  func(args []string) error { return a.endJob("done", domain.JobDone, "a REPORT", args) },
		"stuck": func(args []string) error { return a.endJob("stuck", domain.JobStuck, "a reason WHY", args) },
		"list":  a.listJobs,
		"show":  a.showJob,
		"wait":  a.waitJob,
		"drop":  a.dropJob,
	}
	run, ok := commands[args[0]]
	if !ok {
		return usageErr(fmt.Errorf("unknown job command %q; floe job help lists them", args[0]))
	}
	err := run(args[1:])
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(jobUsage)
		return nil
	}
	return err
}

func (a *App) giveJob(args []string) error {
	flags := newFlags("job give")
	name := flags.String("name", "", "what to call the job")
	var before []string
	flags.Func("after", "a job that has to be done first", func(name string) error {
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
	if err := wantArgs(flags, rest, 2, 2, "a TARGET and the TASK"); err != nil {
		return err
	}
	switch {
	case strings.TrimSpace(*name) == "":
		return usageErr(errors.New("job give: name the job with --name, in a word or two"))
	case strings.TrimSpace(rest[1]) == "":
		return usageErr(errors.New("job give: the task is empty"))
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
		j, err := conn.job(domain.GiveJob{Pane: win.Pane, Name: *name, Task: rest[1], After: before, From: from})
		if err != nil {
			return err
		}
		fmt.Println(j.Name)
		return nil
	})
}

// job sends a command that answers with one job.
func (c *serverConn) job(cmd domain.Command) (domain.Job, error) {
	return oneJob(Request(c.client, cmd))
}

func oneJob(r domain.Result) (domain.Job, error) {
	switch {
	case r.Err != nil:
		return domain.Job{}, r.Err
	case len(r.Jobs) != 1:
		return domain.Job{}, errors.New("the floe server did not say which job that is")
	}
	return r.Jobs[0], nil
}

func (a *App) endJob(name string, state domain.JobState, what string, args []string) error {
	flags := newFlags("job " + name)
	job := flags.String("job", "", "the job, if not the one last given")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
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
			return fmt.Errorf("job %s only works inside a floe window (%s is not set)", name, PaneEnv)
		}
		j, err := conn.job(domain.EndJob{From: from, Name: *job, State: state, Report: rest[0]})
		if err != nil {
			return err
		}
		fmt.Printf("The job %q is %s.\n", j.Name, j.State)
		return nil
	})
}

type jobJSON struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Task   string `json:"task"`
	Agent  string `json:"agent"`
	// Target is missing once the agent's window has closed.
	Target string `json:"target,omitempty"`
	// By is missing for a job the user gave.
	By     string    `json:"by,omitempty"`
	After  []string  `json:"after,omitempty"`
	Since  time.Time `json:"since"`
	Report string    `json:"report,omitempty"`
}

func toJobJSON(j domain.Job, all []domain.Job) jobJSON {
	return jobJSON{
		ID: int(j.ID), Name: j.Name, Status: j.Status(), Task: j.Task,
		Agent: j.Agent.Name, Target: j.Agent.Target(), By: j.Giver.Name,
		After: namesBefore(j, all), Since: j.Since, Report: j.Report,
	}
}

// namesBefore has the names of the jobs that one comes after.
func namesBefore(j domain.Job, all []domain.Job) []string {
	var out []string
	for _, o := range all {
		if slices.Contains(j.After, o.ID) {
			out = append(out, o.Name)
		}
	}
	return out
}

func (c *serverConn) jobs() ([]domain.Job, error) {
	r := Request(c.client, domain.ListJobs{})
	return r.Jobs, r.Err
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (a *App) listJobs(args []string) error {
	flags := newFlags("job list")
	asJSON := flags.Bool("json", false, "print JSON")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments"); err != nil {
		return err
	}
	return a.withServer(func(conn *serverConn) error {
		jobs, err := conn.jobs()
		if err != nil {
			return err
		}
		if !*asJSON {
			return printJobs(os.Stdout, jobs, time.Now())
		}
		out := make([]jobJSON, len(jobs))
		for i, j := range jobs {
			out[i] = toJobJSON(j, jobs)
		}
		return printJSON(out)
	})
}

func printJobs(w io.Writer, jobs []domain.Job, now time.Time) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "JOB\tAGENT\tTARGET\tSTATUS\tFOR\tAFTER\tBY")
	for _, j := range jobs {
		by := "you"
		if !j.Giver.IsUser() {
			by = j.Giver.Name
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", j.Name, orDash(j.Agent.Name), orDash(j.Agent.Target()),
			j.Status(), ago(now.Sub(j.Since)), orDash(strings.Join(namesBefore(j, jobs), ", ")), by)
	}
	return tw.Flush()
}

func (a *App) showJob(args []string) error {
	flags := newFlags("job show")
	asJSON := flags.Bool("json", false, "print JSON")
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
		j, err := conn.job(domain.ShowJob{Name: rest[0], From: from})
		if err != nil {
			return err
		}
		all, err := conn.jobs()
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(toJobJSON(j, all))
		}
		fmt.Print(jobText(j, strings.Join(namesBefore(j, all), ", "), time.Now()))
		return nil
	})
}

func jobText(j domain.Job, after string, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s for %s\n", j.Name, j.Status(), ago(now.Sub(j.Since)))
	fmt.Fprintf(&b, "Agent: %s", j.Agent.Name)
	if target := j.Agent.Target(); target != "" {
		fmt.Fprintf(&b, " (%s)", target)
	}
	by := "you"
	if !j.Giver.IsUser() {
		by = j.Giver.Name
	}
	fmt.Fprintf(&b, "\nGiven by: %s\n", by)
	if after != "" {
		fmt.Fprintf(&b, "After: %s\n", after)
	}
	fmt.Fprintf(&b, "\nTask:\n%s\n", j.Task)
	if j.Report != "" {
		title := "Report"
		if j.State != domain.JobDone {
			title = "Why it is " + j.State.String()
		}
		fmt.Fprintf(&b, "\n%s:\n%s\n", title, j.Report)
	}
	return b.String()
}

func (a *App) waitJob(args []string) error {
	flags := newFlags("job wait")
	timeout := flags.Duration("timeout", 0, "how long to wait at most")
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
		interrupted := make(chan os.Signal, 1)
		signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer signal.Stop(interrupted)
		var r domain.Result
		select {
		case r = <-conn.client.Request(domain.ShowJob{Name: rest[0], Wait: true, From: from}):
		case <-after(*timeout):
			return &exitError{code: exitTimeout, err: fmt.Errorf("timed out waiting for the job %q to be done", rest[0])}
		case <-interrupted:
			return errInterrupted
		}
		j, err := oneJob(r)
		switch {
		case errors.Is(err, domain.ErrJobDropped):
			return &exitError{code: exitGone, err: err}
		case err != nil:
			return err
		case j.State == domain.JobStuck:
			return &exitError{code: exitBlocked, err: fmt.Errorf("the job %q is stuck: %s", j.Name, j.Report)}
		case j.State == domain.JobStopped:
			return &exitError{code: exitFailed, err: fmt.Errorf("the job %q stopped: %s", j.Name, j.Report)}
		}
		fmt.Println(j.Report)
		return nil
	})
}

func (a *App) dropJob(args []string) error {
	flags := newFlags("job drop")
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
		j, err := conn.job(domain.DropJob{Name: rest[0], From: from})
		if err != nil {
			return err
		}
		if j.State == domain.JobWorking {
			fmt.Fprintf(os.Stderr, "floe: %s was not told, and may still work on it\n", j.Agent.Name)
		}
		return nil
	})
}
