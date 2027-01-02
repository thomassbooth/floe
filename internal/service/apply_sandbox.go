package service

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

var (
	errGuestApplies = errors.New("a job cannot be applied from a sandbox that was started by hand in the user's own shell: floe could tell its agents' news to nobody there. Have floe start the window in the sandbox, or apply the job outside with sandbox: true in its file")
)

// goesOn reports whether a job that is being prepared is still to be applied.
func (s *Service) goesOn(o *opening) bool { return slices.Contains(s.opening, o) && o.failed == nil }

// later has a step of preparing a job run on the actor, if the job is still to be applied.
func (s *Service) later(o *opening, do func()) {
	s.onActor(func() {
		if s.goesOn(o) {
			do()
		}
	})
}

// prepare does for a job in a sandbox what whoever applies a job outside does itself, as
// that may be someone in the sandbox: it runs the checks that the plan is to be proven by,
// inside, makes the worktrees, and finds how each agent starts in the sandbox. Then the
// windows open. Nothing of it waits on the actor.
func (s *Service) prepare(o *opening) {
	if err := s.mayBox(o); err != nil {
		o.reply(domain.Result{Err: err})
		return
	}
	s.opening = append(s.opening, o)
	run := domain.PaneID(0)
	if o.inside {
		run = s.confined.run(o.cmd.From)
	}
	dir := cmp.Or(o.plan.Dir, o.cmd.Dir)
	// What whoever applies it says came of its checks counts for nothing here.
	o.cmd.Trials = make(map[string]domain.Trial)
	go func() {
		real, root, err := s.sandbox.Folder(run, dir)
		s.later(o, func() {
			if err != nil {
				s.undo(o, fmt.Errorf("the job's folder: %w", err))
				return
			}
			// Kept with its links followed, so that one put in its place later shows.
			if o.plan.Job == 0 {
				o.cmd.Dir = real
			}
			o.root = root
			s.try(o, real, 0)
		})
	}()
}

// mayBox says why a job cannot be applied in a sandbox, if so.
func (s *Service) mayBox(o *opening) error {
	switch {
	case s.sandbox == nil:
		return errNoSandbox
	case s.jobs.checks.runner == nil && len(o.plan.Prove) > 0:
		return errors.New("this floe cannot run checks before a job's work")
	}
	if err := s.sandbox.Ready(); err != nil {
		return err
	}
	if !o.inside {
		return nil
	}
	if !s.confined.born(o.cmd.From) {
		return errGuestApplies
	}
	return s.confined.roomForJob(o.cmd.From, o.plan.Job == 0)
}

// try runs the checks that a plan is to be proven by from the i-th on, in turn as they
// share the job's folder, and goes on to the worktrees if they do what the file says.
func (s *Service) try(o *opening, dir string, i int) {
	if i >= len(o.plan.Prove) {
		if err := o.plan.Refuted(o.cmd.Spec, o.cmd.Trials); err != nil {
			s.undo(o, fmt.Errorf("what the file says of its checks does not hold:\n%w", err))
			return
		}
		s.plant(o, 0)
		return
	}
	name := o.plan.Prove[i]
	criterion, _ := o.cmd.Spec.Criterion(name)
	id := s.jobs.jobs.NewRun()
	s.jobs.trials[id] = trial{
		check: domain.Check{ID: id, Command: criterion.Check, Dir: dir, Sandbox: true},
		ended: func(end domain.CheckEnd) {
			if !s.goesOn(o) {
				return
			}
			end.Failure.Output = end.Failure.Output.Trimmed(domain.CleanOutput)
			o.cmd.Trials[name] = domain.Trial{Ran: end.Ran, Failure: end.Failure, Run: end.Run}
			s.try(o, dir, i+1)
		},
	}
	s.jobs.changed = true
}

// plant makes the worktrees of the tasks whose agents are opened, from the i-th task on,
// and then has the windows open. git starts from the root of the project, which nothing in
// the sandbox can replace, and never from a folder that someone in it names.
func (s *Service) plant(o *opening, i int) {
	opens := o.plan.Opens()
	for ; i < len(o.cmd.Spec.Tasks); i++ {
		if t := o.cmd.Spec.Tasks[i]; t.Worktree != "" && slices.Contains(opens, t.Name) {
			break
		}
	}
	if i >= len(o.cmd.Spec.Tasks) {
		s.seat(o)
		return
	}
	t := o.cmd.Spec.Tasks[i]
	if s.jobs.trees.port == nil {
		s.undo(o, fmt.Errorf("there is no worktree for the task %q: this floe cannot make one", t.Name))
		return
	}
	id := s.jobs.jobs.NewRun()
	s.jobs.asks[id] = func(r domain.TreeResult) {
		if r.Created {
			o.made = append(o.made, domain.MadeTree{Branch: t.Worktree, Path: r.Made, NewBranch: r.NewBranch})
		}
		switch {
		case !s.goesOn(o):
			// Whoever undid it did so before this was made.
			s.unmake(o)
		case r.Err != "" || r.Made == "":
			s.undo(o, fmt.Errorf("there is no worktree for the task %q: %s", t.Name, cmp.Or(r.Err, "git did not say where it is")))
		default:
			start := o.cmd.Agents[t.Name]
			start.Dir = r.Made
			o.cmd.Agents[t.Name] = start
			s.plant(o, i+1)
		}
	}
	s.jobs.trees.port.Start(domain.TreeRequest{ID: id, Kind: domain.TreeMake, Dir: o.root, Branch: t.Worktree})
}

// unmake removes the worktrees that were made for a job that does not begin. It leaves
// those alone that an agent of another job has come to work in.
func (s *Service) unmake(o *opening) {
	made := o.made
	o.made = nil
	for _, tree := range slices.Backward(made) {
		if slices.ContainsFunc(s.jobs.jobs.Tasks(), func(t domain.Task) bool { return t.Dir == tree.Path }) {
			continue
		}
		s.jobs.trees.port.Start(domain.TreeRequest{ID: s.jobs.jobs.NewRun(), Kind: domain.TreeUnmake, Dir: o.root, Branch: tree.Branch, Made: tree.Path, NewBranch: tree.NewBranch})
	}
}

// seat finds how each agent that the plan opens starts in the sandbox, and opens them. One
// in a worktree that floe made gets a run of its own there, in the same sandbox.
func (s *Service) seat(o *opening) {
	dir := cmp.Or(o.plan.Dir, o.cmd.Dir)
	type start struct {
		task string
		domain.AgentStart
	}
	var starts []start
	if o.plan.Leader {
		o.cmd.Leader.Dir = dir
		starts = append(starts, start{"", o.cmd.Leader})
	}
	for _, name := range o.plan.Opens() {
		a := o.cmd.Agents[name]
		if a.Dir == "" || !slices.ContainsFunc(o.cmd.Spec.Tasks, func(t domain.TaskSpec) bool { return t.Name == name && t.Worktree != "" }) {
			a.Dir = dir
		}
		o.cmd.Agents[name] = a
		starts = append(starts, start{name, a})
	}
	o.progs = make(map[string]domain.Program)
	if !o.inside {
		// Each starts in the sandbox of its folder's project, which for the worktrees of one
		// repository is one sandbox.
		for _, a := range starts {
			o.progs[a.task] = domain.Program{Args: a.Args, Env: o.cmd.Env, Sandbox: true}
		}
		s.open(o)
		return
	}
	run := s.confined.run(o.cmd.From)
	go func() {
		progs, err := make(map[string]domain.Program), error(nil)
		for _, a := range starts {
			if len(a.Args) == 0 {
				continue // openFor says what is missing
			}
			var prog domain.Program
			if prog, err = s.sandbox.Inside(run, a.Dir, domain.Program{Args: a.Args, Own: a.Dir != dir}); err != nil {
				break
			}
			if !prog.Sandbox || prog.Join != run {
				err = errNoWayInside
				break
			}
			progs[a.task] = prog
		}
		s.later(o, func() {
			if err != nil {
				s.undo(o, err)
				return
			}
			o.progs = progs
			s.open(o)
		})
	}()
}

// untold reports whether a window that was opened for a job in a sandbox is not yet known
// to be in the run of one.
func (s *Service) untold(o *opening) bool {
	for pane := range o.called {
		if in := s.server.SandboxOf(pane); in.Born() && in.Group == 0 {
			return true
		}
	}
	return false
}

// told goes on with the jobs that waited to know the sandboxes of their windows.
func (s *Service) told() {
	for _, o := range slices.Clone(s.opening) {
		if o.untold && o.failed == nil && len(o.starting) == 0 {
			s.settle(o)
		}
	}
}

// together says why the agents of a job in a sandbox are not all in one, if so: those that
// were opened for it now, those that it has, and whoever applies it from inside.
func (s *jobService) together(o *opening) error {
	in := heard.Nowhere
	add := func(pane domain.PaneID) bool {
		if pane == 0 {
			return true
		}
		home := s.jobs.SandboxOf(pane)
		if in == heard.Nowhere {
			in = home
		}
		return home != heard.Nowhere && home == in
	}
	ok := true
	if o.inside {
		ok = add(o.cmd.From)
	}
	ok = ok && add(o.leader)
	for _, pane := range o.tasks {
		ok = ok && add(pane)
	}
	if job, there := s.jobs.Job(o.plan.Job); there {
		ok = ok && add(job.Leader.Pane)
		for _, t := range job.Tasks {
			if !t.Over() {
				ok = ok && add(t.Agent.Pane)
			}
		}
	}
	if !ok {
		return fmt.Errorf("the agents of the job %q would not all be in one sandbox, and a job is all inside one or all outside. Apply it under another name, or close the windows of the sandbox that it was in first", o.cmd.Spec.Name)
	}
	return nil
}
