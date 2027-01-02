package cli

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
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
	outside := flags.Bool("outside", false, "run the job outside any sandbox, in a project that has one")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "a FILE, or - for standard input"); err != nil {
		return err
	}
	spec, source, err := readJob(rest[0])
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
		if g, ok := conn.client.(GateServer); ok {
			if *outside || *session != "" {
				return usageErr(errors.New("job apply: a job that is applied from inside a sandbox is in that sandbox, beside the window that it is applied from, so --outside and --session cannot be"))
			}
			return applyInside(g, spec, source, here, *lead)
		}
		cmd := domain.ApplyJob{Spec: spec, From: from, Lead: *lead, Dir: here, Env: os.Environ(), Outside: *outside}
		if *session != "" {
			s, err := conn.session(*session)
			if err != nil {
				return err
			}
			cmd.Session = s.ID
		}
		return conn.apply(cmd, source, a.opts.Checks, a.opts.SandboxHome, a.opts.SandboxProject, func(r domain.Result, all []domain.Job) (domain.Result, []domain.Job, error) {
			return a.told(conn, false, r, all)
		})
	})
}

func readJob(file string) (domain.JobSpec, jobSource, error) {
	in, called := io.Reader(os.Stdin), "standard input"
	var source jobSource
	if file != "-" {
		f, err := os.Open(file)
		if err != nil {
			return domain.JobSpec{}, source, fmt.Errorf("job apply: %w", err)
		}
		defer f.Close()
		in, called, source.file = f, file, file
	}
	var text bytes.Buffer
	spec, err := jobfile.Read(io.TeeReader(in, &text))
	if err != nil {
		return domain.JobSpec{}, source, fmt.Errorf("job apply: nothing was started, as there are mistakes in %s:\n%s", called, indented(err))
	}
	source.text = text.Bytes()
	return spec, source, nil
}

// needsGit refuses a job whose tasks are held to what they may change where git cannot
// tell what that is, with the line that asks for it.
func needsGit(spec domain.JobSpec, dir string, inGit bool, source jobSource) error {
	var mistakes []domain.SpecMistake
	const why = "floe goes by git to tell what a task changed, and %s is in no git repository: apply the file in one, or take out %s"
	for i, t := range spec.Tasks {
		if len(t.Review) > 0 {
			mistakes = append(mistakes, domain.SpecMistake{Task: i, Field: "review", Text: fmt.Sprintf("a reviewer gets a checkout of what the task's branch has, and %s is in no git repository: apply the file in one, or take out review", dir)})
		}
	}
	if len(spec.Frozen) > 0 {
		mistakes = append(mistakes, domain.SpecMistake{Task: -1, Field: "frozen", Text: fmt.Sprintf(why, dir, "frozen")})
	}
	for i, t := range spec.Tasks {
		if len(t.Touches) > 0 {
			mistakes = append(mistakes, domain.SpecMistake{Task: i, Field: "touches", Text: fmt.Sprintf(why, dir, "touches")})
		}
	}
	if len(mistakes) == 0 || inGit {
		return nil
	}
	return fmt.Errorf("job apply: nothing was started, as there are mistakes in %s:\n%s", cmp.Or(source.file, "standard input"), indented(jobfile.Place(source.text, mistakes)))
}

func indented(err error) string { return "  " + strings.ReplaceAll(err.Error(), "\n", "\n  ") }

// apply asks for the plan first, as it takes programs and folders that only this side
// can find or make, and only for those tasks whose agents are still to be opened. told is
// App.told, for what there was of the job before.
func (c *serverConn) apply(cmd domain.ApplyJob, source jobSource, checks func() Checks, home func(dir string) (string, bool), project func(dir string) (SandboxProject, bool), told func(domain.Result, []domain.Job) (domain.Result, []domain.Job, error)) error {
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
	at := placeOf(where, plan.Sandbox || cmd.Spec.Sandbox, project)
	if err := needsGit(cmd.Spec, where, at.inGit, source); err != nil {
		return err
	}
	saveAs, err := source.saveAs(at.top, cmd.Spec.Name)
	if err != nil {
		return err
	}
	if err := needsOutside(cmd, plan, source.folders(where), home); err != nil {
		return err
	}
	if err := findPrograms(&cmd, plan, where); err != nil {
		return err
	}

	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(interrupted)
	trees := worktrees{from: where}
	// The server runs the checks before the work of a job in a sandbox itself, in there, so
	// its answer takes as long as they do.
	proves := plan.Sandbox && len(plan.Prove) > 0
	if proves {
		fmt.Fprintln(os.Stderr, "floe: before any work, floe runs the checks of the job's criteria in the sandbox, which takes as long as they do")
	}
	if !plan.Sandbox {
		if err := try(&cmd, plan, where, checks, interrupted); err != nil {
			return err
		}
		if err := trees.make(&cmd, plan, interrupted); err != nil {
			if jobs, lost := c.jobs(); lost == nil {
				trees.undo(jobs)
			}
			return err
		}
	}
	// The time to answer begins with the request, not with the checks and worktrees before it.
	var timeout <-chan time.Time
	if !proves {
		timeout = time.After(applyTimeout)
	}
	// An interrupt is left until it is known what came of it.
	select {
	case r = <-c.client.Request(cmd):
	case <-timeout:
		trees.tell()
		return errors.New("job apply: the floe server did not answer, so the job may have begun: floe job list shows whether it has")
	}
	if r.Err != nil {
		jobs, lost := c.jobs()
		if lost != nil {
			trees.tell()
			return fmt.Errorf("job apply: %w, so the job may have begun: floe job list shows whether it has", r.Err)
		}
		trees.undo(jobs)
		return fmt.Errorf("job apply: nothing was applied: %w", r.Err)
	}
	if r.Plan == nil || len(r.Jobs) != 1 {
		return errors.New("the floe server did not say what came of the job")
	}
	trees.tell()
	for _, tree := range r.Made {
		fmt.Fprintln(os.Stderr, madeText(tree))
	}
	if err := source.keep(saveAs); err != nil {
		fmt.Fprintf(os.Stderr, "floe: the job was applied, but floe could not write it down in the project: %v\n", err)
	}
	jobs, err := c.jobs()
	if err == nil && r.Plan.Job != 0 { // all of a new one is from the file, which whoever applies it has
		if r, jobs, err = told(r, jobs); err != nil {
			return err
		}
	}
	remarks(os.Stderr, *r.Plan, before, jobs, r.Jobs[0])
	fmt.Println(applied(r.Jobs[0], *r.Plan))
	if err != nil {
		return err
	}
	return printHeld(os.Stdout, r.Jobs[0], tasksOf(jobs), time.Now())
}

// findPrograms fills in how to start the agents of a plan, and names all that are not
// to be found.
func findPrograms(cmd *domain.ApplyJob, plan domain.JobPlan, dir string) error {
	var reviewers []string
	for _, t := range cmd.Spec.Tasks {
		if len(t.Review) > 0 && (slices.Contains(plan.Added, t.Name) || slices.Contains(plan.Changed, t.Name)) {
			reviewers = append(reviewers, t.Name)
		}
	}
	return findNamed(cmd, plan.Leader, plan.Opens(), reviewers, dir)
}

// findNamed is findPrograms for the leader, and the agents and reviewers of the tasks that
// are named.
func findNamed(cmd *domain.ApplyJob, leader bool, opens, reviewers []string, dir string) error {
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
	if leader && len(cmd.Spec.Leader) > 0 {
		cmd.Leader = start("the leader", cmd.Spec.Leader)
	}
	cmd.Agents = make(map[string]domain.AgentStart)
	for _, t := range cmd.Spec.Tasks {
		if slices.Contains(opens, t.Name) {
			cmd.Agents[t.Name] = start(fmt.Sprintf("the agent of the task %q", t.Name), t.Agent)
		}
	}
	// floe opens these later, when it can no longer ask where a program is.
	cmd.Reviewers = make(map[string]domain.AgentStart)
	for _, t := range cmd.Spec.Tasks {
		if len(t.Review) > 0 && slices.Contains(reviewers, t.Name) {
			cmd.Reviewers[t.Name] = start(fmt.Sprintf("the reviewer of the task %q", t.Name), t.Review)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("job apply: nothing was started, as these programs cannot be run:\n%s", indented(errors.Join(missing...)))
	}
	return nil
}

// try runs the checks that a plan is to be proven by, in turn as they share the job's
// folder, and refuses a job whose checks do not do there what its file says. Nothing has
// been opened or made by then, and nobody has worked in the folder.
func try(cmd *domain.ApplyJob, plan domain.JobPlan, dir string, checks func() Checks, interrupted <-chan os.Signal) error {
	if len(plan.Prove) == 0 {
		return nil
	}
	if checks == nil {
		return errors.New("job apply: this floe cannot run checks before a job's work")
	}
	runner := checks()
	defer runner.Close()
	cmd.Trials = make(map[string]domain.Trial)
	for i, name := range plan.Prove {
		c, _ := cmd.Spec.Criterion(name)
		does := map[domain.Before]string{domain.BeforeFails: "fail", domain.BeforePasses: "pass"}[c.Before]
		fmt.Fprintf(os.Stderr, "floe: before any work, %s has to %s: running it in %s\n", c.Called(), does, dir)
		runner.Start(domain.Check{ID: domain.CheckID(i + 1), Command: c.Check, Dir: dir}, cmd.Env)
		select {
		case <-runner.Ended():
		case <-interrupted:
			return errInterrupted
		}
		for _, end := range runner.TakeEnded() {
			end.Failure.Output = end.Failure.Output.Trimmed(domain.CleanOutput)
			cmd.Trials[name] = domain.Trial{Ran: end.Ran, Failure: end.Failure, Run: end.Run}
		}
	}
	if err := plan.Refuted(cmd.Spec, cmd.Trials); err != nil {
		return fmt.Errorf("job apply: nothing was started, as what the file says of its checks does not hold:\n%s", indented(err))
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

// undo leaves those alone that an agent of another job has come to work in.
func (w *worktrees) undo(jobs []domain.Job) {
	for _, t := range slices.Backward(w.made) {
		if slices.ContainsFunc(tasksOf(jobs), func(o jobTask) bool { return o.Dir == t.Path }) {
			continue
		}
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
	fmt.Fprintln(os.Stderr, madeText(domain.MadeTree{Branch: branch, Path: tree.Path, NewBranch: tree.NewBranch}))
}

// needsOutside refuses to begin a job outside any sandbox where programs have run in one,
// unless the user asks for just that: what ran in there can have written the job's file,
// and outside its agents and checks reach all that the user can. dirs are the folders that
// such a program could have written the job from, nearest first.
func needsOutside(cmd domain.ApplyJob, plan domain.JobPlan, dirs []string, home func(dir string) (string, bool)) error {
	if plan.Sandbox || cmd.Outside || plan.Job != 0 || home == nil {
		return nil
	}
	for _, dir := range dirs {
		if kept, ok := home(dir); ok {
			return fmt.Errorf("job apply: nothing was started. Programs have run in a sandbox in %s, which keeps its files in %s, and this job would run outside it, where its agents and checks reach all that you can. To have the job in the sandbox, put sandbox: true in its file. To run it outside all the same, read the file and add --outside", dir, kept)
		}
	}
	return nil
}

// folders returns the folder of a job, that of its file, by its name and by where that
// leads, and the folders above each: a sandbox of any of them can have written the file,
// whichever folder the job is applied from.
func (s jobSource) folders(where string) []string {
	starts := []string{where}
	if s.file != "" {
		if named, err := filepath.Abs(s.file); err == nil {
			starts = append(starts, filepath.Dir(named))
			if real, err := filepath.EvalSymlinks(named); err == nil {
				starts = append(starts, filepath.Dir(real))
			}
		}
	}
	var all []string
	for _, dir := range starts {
		for dir = filepath.Clean(dir); ; dir = filepath.Dir(dir) {
			if !slices.Contains(all, dir) {
				all = append(all, dir)
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
	}
	return all
}

// applyInside applies a job from inside a sandbox, where the server runs the checks before
// the work and makes the worktrees itself, and only the programs are looked up here.
func applyInside(g GateServer, spec domain.JobSpec, source jobSource, here string, lead bool) error {
	where := here
	text, err := g.Apply(spec, here, lead, func(dir string, leader bool, agents, reviewers []string) (domain.ApplyJob, error) {
		cmd := domain.ApplyJob{Spec: spec}
		if dir != "" {
			where = dir
		}
		// This git is the sandbox's own, and so is all that it can lead to.
		if err := needsGit(spec, where, worktree.Inside(where), source); err != nil {
			return cmd, err
		}
		return cmd, findNamed(&cmd, leader, agents, reviewers, where)
	})
	if err != nil {
		return fmt.Errorf("job apply: %w", err)
	}
	if saveAs, err := source.saveAs(worktree.Root(where), spec.Name); err != nil {
		fmt.Fprintf(os.Stderr, "floe: the job was applied, but floe could not write it down in the project: %v\n", err)
	} else if err := source.keep(saveAs); err != nil {
		fmt.Fprintf(os.Stderr, "floe: the job was applied, but floe could not write it down in the project: %v\n", err)
	}
	fmt.Print(text)
	return nil
}

// applied says in a line what became of the job.
func applied(j domain.Job, plan domain.JobPlan) string {
	name := j.Name
	switch {
	case plan.Job == 0:
		return fmt.Sprintf("The job %q has begun.", name)
	case plan.Recheck && !plan.Reworded && !plan.Refrozen && !plan.Decided && len(plan.Adopted) == 0 && !plan.Leader && !plan.Lead:
		return fmt.Sprintf("All tasks of the job %q are done already, and nothing in the file is new: floe runs the job's check again. To run all of it again from the start, drop it first: floe job drop %q", name, name)
	case !plan.Changes() && j.AllDone():
		return fmt.Sprintf("The job %q is done already, and nothing in the file is new. To run it again from the start, drop it first: floe job drop %q", name, name)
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
	if plan.Refrozen {
		did = append(did, "changed what is frozen")
	}
	if plan.Decided {
		did = append(did, "changed what is settled")
	}
	if len(plan.Adopted) > 0 {
		did = append(did, "set by you from now on: "+strings.Join(plan.Adopted, ", "))
	}
	if plan.Leader {
		did = append(did, "opened its leader")
	}
	if plan.Lead {
		did = append(did, "this window's agent leads it now")
	}
	if plan.Recheck {
		did = append(did, "floe runs its check again")
	}
	return fmt.Sprintf("The job %q is updated: %s.", name, strings.Join(did, "; "))
}

// remarks says what whoever applied a file may not expect. before has the job as it
// was, if there was one, now as it is, and all every job there is now.
func remarks(w io.Writer, plan domain.JobPlan, before, all []domain.Job, now domain.Job) {
	if now.Orphaned() {
		fmt.Fprintf(w, "floe: the window of the job's leader has closed, so its news is for you. An agent that applies the file with --lead takes over, or floe job drop %q lets you begin it again\n", now.Name)
	}
	var stopped []string
	for _, t := range now.Tasks {
		if t.State == domain.TaskStopped {
			stopped = append(stopped, t.Name)
		}
	}
	if len(stopped) > 0 {
		fmt.Fprintf(w, "floe: stopped, which applying the same again does not change: %s. floe task give with the same --name gives one again\n", strings.Join(stopped, ", "))
	}
	if unheld := now.Unheld(); len(unheld) > 0 {
		fmt.Fprintf(w, "floe: not held to what is frozen, as floe does not know what their worktrees were like when they began: %s. To hold one to it, give it again in a worktree with nothing uncommitted\n", strings.Join(unheld, ", "))
	}
	for _, t := range now.Tasks {
		if others := domain.ScopeIn(t, all).Others; len(others) > 0 && (plan.Job == 0 || slices.Contains(plan.Added, t.Name)) {
			var whose []string
			for _, o := range others {
				whose = append(whose, fmt.Sprintf("%s by the job %q", strings.Join(o.Globs, ", "), o.Job))
			}
			fmt.Fprintf(w, "floe: the task %q works in the worktree %s, where a task of another job works or did, so what that job froze holds for it too: %s. It is told so. floe job drop of that job ends it\n", t.Name, t.Worktree, strings.Join(whose, "; "))
		}
	}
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
}
