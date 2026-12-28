package service

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/thomassbooth/floe/internal/domain"
)

var errPlanChanged = errors.New("the job changed while the windows of its agents opened, so nothing was applied: try again")

// opening is a job to apply whose windows are open, but whose programs may yet turn
// out not to start. Nobody else knows of it until all of them run. Should one not,
// the others are closed as well.
type opening struct {
	cmd  domain.ApplyJob
	plan domain.JobPlan
	// leader is 0 if the plan opens none, and tasks are by name.
	leader domain.PaneID
	tasks  map[string]domain.PaneID
	// page is the one that the windows of tasks opened on, or 0.
	page domain.PageID
	// called says of each window that is open what it is for.
	called map[domain.PaneID]string
	// starting are those whose program is not known to run.
	starting map[domain.PaneID]bool
	// failed is why it is being undone.
	failed error
	reply  func(domain.Result)
}

func (s *Service) applyJob(c domain.ApplyJob, reply func(domain.Result)) {
	var plan domain.JobPlan
	var err error
	if s.agentWork("planning a job", func() { plan, err = s.jobs.plan(c) }) {
		err = errAgentsFailed
	}
	switch {
	case err != nil:
		reply(domain.Result{Err: err})
		return
	case c.DryRun:
		r := domain.Result{Plan: &plan}
		if job, ok := s.jobs.jobs.Job(plan.Job); ok {
			r.Jobs = []domain.Job{job}
		}
		reply(r)
		return
	}
	// Before any window opens, as only whoever applies it can put this right.
	if err := plan.Refuted(c.Spec, c.Trials); err != nil {
		reply(domain.Result{Err: err})
		return
	}
	o := &opening{
		cmd: c, plan: plan, reply: reply,
		tasks: make(map[string]domain.PaneID), called: make(map[domain.PaneID]string), starting: make(map[domain.PaneID]bool),
	}
	if err := s.openFor(o); err != nil {
		s.undo(o, err)
		return
	}
	if len(o.starting) == 0 {
		s.settle(o)
	}
}

// openFor opens a window for each agent that a plan takes.
func (s *Service) openFor(o *opening) error {
	names := o.plan.Opens()
	if !o.plan.Leader && len(names) == 0 {
		return nil
	}
	sess, _, err := s.scriptPlace(domain.Scripted{Pane: o.cmd.From, Session: o.cmd.Session})
	if err != nil {
		return err
	}
	open := func(what, name string, start domain.AgentStart, c domain.CreateWindow) (domain.WindowInfo, error) {
		// The plan has changed since whoever applies it asked for one.
		if len(start.Args) == 0 {
			return domain.WindowInfo{}, errPlanChanged
		}
		if !filepath.IsAbs(start.Args[0]) {
			return domain.WindowInfo{}, errNoProgram
		}
		c.Dir, c.Program, c.Name = start.Dir, domain.Program{Args: start.Args, Env: o.cmd.Env}, name
		c.Background = true
		w, err := s.createWindow(sess, c)
		if err != nil {
			return domain.WindowInfo{}, fmt.Errorf("the window for %s could not be opened: %w", what, err)
		}
		o.called[w.Pane], o.starting[w.Pane] = what, true
		return w, nil
	}
	s.opening = append(s.opening, o)
	if o.plan.Leader {
		// The user talks to the leader, so its window is on the page they are on.
		w, err := open("the job's leader", o.cmd.Spec.Name, o.cmd.Leader, domain.CreateWindow{})
		if err != nil {
			return err
		}
		o.leader = w.Pane
	}
	page := sess.PageOfJob(o.plan.Job)
	for _, name := range names {
		w, err := open(fmt.Sprintf("the task %q", name), name, o.cmd.Agents[name], domain.CreateWindow{Page: page, Tiled: true})
		if err != nil {
			return err
		}
		o.tasks[name], o.page = w.Pane, w.Page
		page = domain.ToPage{Of: w.Window}
	}
	return nil
}

// paneStarted goes on with the job that a window was opened for, once it was the last.
func (s *Service) paneStarted(pane domain.PaneID) {
	for _, o := range slices.Clone(s.opening) {
		if !o.starting[pane] {
			continue
		}
		delete(o.starting, pane)
		if len(o.starting) == 0 && o.failed == nil {
			s.settle(o)
		}
	}
}

// openedExited undoes the job that a window was opened for, as that has closed.
func (s *Service) openedExited(exit domain.PaneExit) {
	for _, o := range slices.Clone(s.opening) {
		what, ok := o.called[exit.Pane]
		if !ok {
			continue
		}
		delete(o.called, exit.Pane)
		err := fmt.Errorf("the agent for %s ended as it started", what)
		if exit.Err != nil {
			err = fmt.Errorf("the agent for %s could not start: %w", what, exit.Err)
		}
		s.undo(o, err)
	}
}

// settle has the job be there, with its agents.
func (s *Service) settle(o *opening) {
	var job domain.Job
	var err error
	if s.agentWork("applying a job", func() { job, err = s.jobs.apply(o) }) {
		err = errAgentsFailed
	}
	if err != nil {
		s.undo(o, err)
		return
	}
	s.done(o)
	if o.plan.Job == 0 {
		s.server.ForgetJobPages(job.ID)
	}
	for _, pane := range o.tasks {
		if sess, ok := s.server.SessionForPane(pane); ok {
			sess.SetJobPage(job.ID, o.page)
		}
	}
	for pane := range o.called {
		if w, ok := s.server.WindowOfPane(pane); ok {
			s.markDirty(w.Session) // it may have a leader now
		}
	}
	o.reply(domain.Result{Jobs: []domain.Job{job}, Plan: &o.plan})
}

// undo closes what was opened for a job, and answers once all of that has ended, so
// that nothing is at work any more in a folder that may be removed.
func (s *Service) undo(o *opening, err error) {
	if o.failed == nil {
		o.failed = err
		for pane := range maps.Keys(o.called) {
			s.host.Kill(pane)
		}
	}
	if len(o.called) == 0 {
		s.done(o)
		o.reply(domain.Result{Err: o.failed})
	}
}

func (s *Service) done(o *opening) {
	s.opening = slices.DeleteFunc(s.opening, func(other *opening) bool { return other == o })
}

func (s *Service) refuseOpening() {
	for _, o := range s.opening {
		o.reply(domain.Result{Err: errStopped})
	}
	s.opening = nil
}

func (s *jobService) plan(c domain.ApplyJob) (domain.JobPlan, error) {
	from := s.giver(c.From)
	plan, err := s.jobs.Plan(c.Spec, from, c.Lead)
	if err != nil {
		return domain.JobPlan{}, err
	}
	job, _ := s.jobs.Job(plan.Job)
	if leads := c.Lead || job.Leader.Pane == from.Pane; !from.IsUser() && leads && plan.Changes() {
		if err := s.server.MayLead(from.Pane); err != nil {
			return domain.JobPlan{}, err
		}
	}
	for _, t := range s.jobs.Tasks() {
		if t.Job == plan.Job && t.State == domain.TaskWaiting && s.driver.isTyping(t.Agent.Pane) && slices.Contains(plan.Changed, t.Name) {
			return domain.JobPlan{}, fmt.Errorf("floe is just handing the task %q to its agent, so it cannot change any more", t.Name)
		}
	}
	return plan, nil
}

// apply carries out the plan of o, unless something has come in between.
func (s *jobService) apply(o *opening) (domain.Job, error) {
	c := o.cmd
	now, err := s.plan(c)
	if err != nil {
		return domain.Job{}, err
	}
	if !now.Equal(o.plan) {
		return domain.Job{}, errPlanChanged
	}
	seat := func(pane domain.PaneID, start domain.AgentStart) domain.Seat {
		w, ok := s.server.WindowOfPane(pane)
		if !ok {
			return domain.Seat{}
		}
		return domain.Seat{Agent: partyOf(w), Dir: start.Dir}
	}
	seats := domain.Seats{Dir: c.Dir, Leader: seat(o.leader, c.Leader), Tasks: make(map[string]domain.Seat), Reviewers: make(map[string][]string)}
	for name, start := range c.Reviewers {
		seats.Reviewers[name] = start.Args
	}
	for name, pane := range o.tasks {
		seats.Tasks[name] = seat(pane, c.Agents[name])
	}
	by := s.giver(c.From)
	job, err := s.jobs.Apply(c.Spec, by, c.Lead, seats, c.Trials, s.now())
	if err != nil {
		return domain.Job{}, err
	}
	s.changed = true
	// An agent could have a check pass by what it finds on its own PATH.
	if by.IsUser() || !job.Guarded() {
		s.checks.applied(job.ID, c.Env)
	}
	if o.leader != 0 {
		s.driver.keepFirst(o.leader, job.Charge(by))
	}
	if lead := job.Leader.Pane; lead != 0 {
		for _, t := range job.Tasks {
			if t.Agent.Pane != 0 && (o.leader != 0 || o.plan.Lead || o.tasks[t.Name] == t.Agent.Pane) {
				s.server.Assign(t.Agent.Pane, lead)
			}
		}
	}
	return s.shown(job)[0], nil
}
