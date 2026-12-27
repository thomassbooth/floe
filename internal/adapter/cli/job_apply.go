package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/jobfile"
	"github.com/thomassbooth/floe/internal/adapter/worktree"
	"github.com/thomassbooth/floe/internal/domain"
)

// applyTimeout is generous, as it takes as long as many programs do to start.
const applyTimeout = time.Minute

func (a *App) applyJob(args []string) error {
	flags := newFlags("job apply")
	lead := flags.Bool("lead", false, "the agent in this window leads the job")
	session := flags.String("session", "", "the session to open the windows in")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "a FILE, or - for standard input"); err != nil {
		return err
	}
	spec, err := readJob(rest[0])
	if err != nil {
		return err
	}
	here, err := os.Getwd()
	if err != nil {
		return err
	}
	return a.withServer(func(conn *serverConn) error {
		from, err := conn.own()
		if err != nil {
			return err
		}
		if *lead && from == 0 {
			return usageErr(errors.New("job apply: --lead is for an agent that is to lead the job itself, and this is no floe window"))
		}
		cmd := domain.ApplyJob{Spec: spec, From: from, Lead: *lead, Dir: here, Env: os.Environ()}
		if *session != "" {
			s, err := conn.session(*session)
			if err != nil {
				return err
			}
			cmd.Session = s.ID
		}
		return conn.apply(cmd)
	})
}

func readJob(file string) (domain.JobSpec, error) {
	in, called := io.Reader(os.Stdin), "standard input"
	if file != "-" {
		f, err := os.Open(file)
		if err != nil {
			return domain.JobSpec{}, fmt.Errorf("job apply: %w", err)
		}
		defer f.Close()
		in, called = f, file
	}
	spec, err := jobfile.Read(in)
	if err != nil {
		return domain.JobSpec{}, fmt.Errorf("job apply: nothing was started, as there are mistakes in %s:\n%s", called, indented(err))
	}
	return spec, nil
}

func indented(err error) string { return "  " + strings.ReplaceAll(err.Error(), "\n", "\n  ") }

// apply asks for the plan first, as it takes programs and folders that only this side
// can find or make, and only for those tasks whose agents are still to be opened.
func (c *serverConn) apply(cmd domain.ApplyJob) error {
	dry := cmd
	dry.DryRun, dry.Env = true, nil
	r := Request(c.client, dry)
	switch {
	case r.Err != nil:
		return fmt.Errorf("job apply: %w", r.Err)
	case r.Plan == nil:
		return errors.New("the floe server did not say what there is to do")
	}
	plan, before := *r.Plan, r.Jobs
	where, err := absDir(cmp.Or(plan.Dir, cmd.Dir))
	if err != nil {
		return fmt.Errorf("job apply: the job's folder: %w", err)
	}
	if err := findPrograms(&cmd, plan, where); err != nil {
		return err
	}

	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(interrupted)
	trees := worktrees{from: where}
	if err := trees.make(&cmd, plan, interrupted); err != nil {
		trees.undo()
		return err
	}
	// An interrupt is left until it is known what came of it.
	select {
	case r = <-c.client.Request(cmd):
	case <-time.After(applyTimeout):
		return errors.New("job apply: the floe server did not answer, so the job may have begun: floe job list shows whether it has")
	}
	if r.Err != nil {
		trees.undo()
		return fmt.Errorf("job apply: nothing was applied: %w", r.Err)
	}
	if r.Plan == nil || len(r.Jobs) != 1 {
		return errors.New("the floe server did not say what came of the job")
	}
	trees.tell()
	remarks(os.Stderr, cmd.Spec, *r.Plan, before)
	fmt.Println(applied(cmd.Spec.Name, *r.Plan))
	jobs, err := c.jobs()
	if err != nil {
		return err
	}
	return printJob(os.Stdout, r.Jobs[0], tasksOf(jobs), time.Now())
}

// findPrograms fills in how to start the agents of a plan, and names all that are not
// to be found.
func findPrograms(cmd *domain.ApplyJob, plan domain.JobPlan, dir string) error {
	var missing []error
	start := func(whose string, command []string) domain.AgentStart {
		if _, err := exec.LookPath(command[0]); err != nil {
			missing = append(missing, fmt.Errorf("%s: %w", whose, err))
			return domain.AgentStart{}
		}
		// Each says itself when its task is done, so floe has to know its window.
		program, err := programFor(alone(command))
		if err != nil {
			missing = append(missing, fmt.Errorf("%s: %w", whose, err))
		}
		return domain.AgentStart{Args: program.Args, Dir: dir}
	}
	if plan.Leader {
		cmd.Leader = start("the leader", cmd.Spec.Leader)
	}
	cmd.Agents = make(map[string]domain.AgentStart)
	opens := plan.Opens()
	for _, t := range cmd.Spec.Tasks {
		if slices.Contains(opens, t.Name) {
			cmd.Agents[t.Name] = start(fmt.Sprintf("the agent of the task %q", t.Name), t.Agent)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("job apply: nothing was started, as these programs cannot be run:\n%s", indented(errors.Join(missing...)))
	}
	return nil
}

// worktrees are those made for a job, to be removed again if it does not begin.
type worktrees struct {
	from string
	made []madeTree
}

type madeTree struct {
	branch string
	worktree.Result
}

// make has each task whose agent is opened work where the spec says.
func (w *worktrees) make(cmd *domain.ApplyJob, plan domain.JobPlan, interrupted <-chan os.Signal) error {
	opens := plan.Opens()
	for _, t := range cmd.Spec.Tasks {
		if t.Worktree == "" || !slices.Contains(opens, t.Name) {
			continue
		}
		tree, err := worktree.Ensure(w.from, t.Worktree)
		if tree.Created {
			w.made = append(w.made, madeTree{t.Worktree, tree})
		}
		select {
		case <-interrupted:
			return errInterrupted
		default:
		}
		if err != nil {
			return fmt.Errorf("job apply: nothing was started, as there is no worktree for the task %q: %w", t.Name, err)
		}
		start := cmd.Agents[t.Name]
		start.Dir = tree.Path
		cmd.Agents[t.Name] = start
	}
	return nil
}

func (w *worktrees) undo() {
	for _, t := range slices.Backward(w.made) {
		if err := worktree.Undo(w.from, t.branch, t.Result); err != nil {
			fmt.Fprintf(os.Stderr, "floe: the worktree made for branch %s in %s is still there: %v\n", t.branch, t.Path, err)
		}
	}
}

func (w *worktrees) tell() {
	for _, t := range w.made {
		madeWorktree(t.branch, t.Result)
	}
}

func madeWorktree(branch string, tree worktree.Result) {
	what := "branch " + branch
	if tree.NewBranch {
		what = "new " + what
	}
	fmt.Fprintf(os.Stderr, "floe: made a worktree for %s in %s\n", what, tree.Path)
}

// applied says in a line what became of the job.
func applied(name string, plan domain.JobPlan) string {
	switch {
	case plan.Job == 0:
		return fmt.Sprintf("The job %q has begun.", name)
	case !plan.Changes():
		return fmt.Sprintf("The job %q is as the file says already.", name)
	}
	var did []string
	if len(plan.Added) > 0 {
		did = append(did, "added "+strings.Join(plan.Added, ", "))
	}
	if len(plan.Changed) > 0 {
		did = append(did, "changed "+strings.Join(plan.Changed, ", "))
	}
	if plan.Reworded {
		did = append(did, "changed its goal or check")
	}
	if plan.Leader {
		did = append(did, "opened its leader")
	}
	return fmt.Sprintf("The job %q is updated: %s.", name, strings.Join(did, "; "))
}

// remarks says what whoever applied a file may not expect. before has the job as it
// was, if there was one.
func remarks(w io.Writer, spec domain.JobSpec, plan domain.JobPlan, before []domain.Job) {
	if len(plan.Left) > 0 {
		fmt.Fprintf(w, "floe: not in the file any more, but still part of the job: %s. floe task drop forgets one\n", strings.Join(plan.Left, ", "))
	}
	for _, j := range before {
		for _, t := range j.Tasks {
			if target := t.Agent.Target(); target != "" && slices.Contains(plan.Moved, t.Name) {
				fmt.Fprintf(w, "floe: the task %q has a new agent, and the one opened for it before is still in %s\n", t.Name, target)
			}
		}
	}
	if spec.Check != "" || slices.ContainsFunc(spec.Tasks, func(t domain.TaskSpec) bool { return t.Check != "" }) {
		fmt.Fprintln(w, "floe: this floe keeps each check but does not run it yet: a task is done once its agent says so")
	}
	if slices.ContainsFunc(spec.Tasks, func(t domain.TaskSpec) bool { return t.Retry.Set }) {
		fmt.Fprintln(w, "floe: this floe keeps retry but does not try a task again by itself yet")
	}
}
