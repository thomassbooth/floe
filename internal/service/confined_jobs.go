package service

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
	"github.com/thomassbooth/floe/internal/heard"
)

var (
	errJobOutside = refusal(gate.None, "there is no such job in this sandbox")
	errNoWords    = refusal(gate.NotAllowed, "this floe cannot print jobs and tasks for a sandbox")
	errOnlyAgents = refusal(gate.NotAllowed, "only an agent can apply or change a job from inside a sandbox, and floe sees none in your window")
)

// maxOutput is how much of what a check printed goes into one reply.
const maxOutput = 128 << 10

// sees reports whether a job is one that somebody in the sandbox of caller may know of: all
// its agents are in windows that floe opened there, and it is led from there or by the user.
func (s *confinedService) sees(caller domain.PaneID, j domain.Job) bool {
	led := s.opened(caller, j.Leader) || j.Leader.IsUser() && len(j.Tasks) > 0
	return led && s.hasAgents(caller, j)
}

// jobsOf are the jobs that somebody in the sandbox of caller may know of.
func (s *Service) jobsOf(caller domain.PaneID) []domain.Job {
	return slices.DeleteFunc(s.jobs.list(), func(j domain.Job) bool { return !s.confined.sees(caller, j) })
}

// said replies with words that the server has for a sandbox.
func (c *Confined) said(say func(s *Service, all []domain.Job) (string, error)) Step {
	return reply(onActor(c, func(s *Service) (gate.Reply, error) {
		if s.words == nil {
			return nil, errNoWords
		}
		text, err := say(s, s.jobsOf(c.pane))
		return gate.Text{Text: text}, err
	}))
}

func (c *Confined) listJobs(r gate.ListJobs) Step {
	return c.said(func(s *Service, all []domain.Job) (string, error) { return s.words.Jobs(all, r.Form == gate.JSON) })
}

func (c *Confined) listTasks(r gate.ListTasks) Step {
	return c.said(func(s *Service, all []domain.Job) (string, error) { return s.words.Tasks(all, r.Form == gate.JSON) })
}

// known is the command that asks for a job, or for a task by the name of one, if that is of
// the sandbox.
func (c *Confined) known(s *Service, name string, wait bool) (domain.Command, error) {
	s.jobs.list() // brings the names up to date
	j, t, err := s.jobs.jobs.FindEither(name, c.pane)
	switch {
	case err != nil:
		return nil, errJobOutside
	case t != nil && !s.confined.sees(c.pane, j):
		return nil, errTaskOutside
	case !s.confined.sees(c.pane, j):
		return nil, errJobOutside
	}
	return domain.ShowJob{Name: name, Wait: wait, From: c.pane}, nil
}

// then carries out a command as later does, and has the reply made on the actor, where
// the jobs are.
func (c *Confined) then(what func(*Service) (domain.Command, error), tell func(s *Service, r domain.Result, in heard.Sandbox) (gate.Reply, error)) Step {
	var got domain.Result
	first := c.later(what, func(r domain.Result, _ heard.Sandbox) gate.Reply {
		got = r
		return nil
	})
	return func(ctx context.Context, send func(gate.Reply)) error {
		failed := false
		if err := first(ctx, func(r gate.Reply) {
			if r != nil {
				failed = true
				send(r)
			}
		}); err != nil || failed {
			return err
		}
		r, err := onActor(c, func(s *Service) (gate.Reply, error) { return tell(s, got, s.confined.of(c.pane)) })(ctx)
		return sendOne(ctx, send, r, err)
	}
}

func (c *Confined) showJob(r gate.ShowJob) Step {
	return c.then(func(s *Service) (domain.Command, error) {
		if r.Wait {
			s.confined.speaks(c.pane)
		}
		return c.known(s, r.Job, r.Wait)
	}, func(s *Service, res domain.Result, in heard.Sandbox) (gate.Reply, error) {
		if res.Asked != "" {
			return gate.LeaderAsked{Text: res.Asked}, nil
		}
		text := ""
		if r.Form != gate.NoForm {
			if s.words == nil {
				return nil, errNoWords
			}
			var err error
			if text, err = s.words.Job(res, s.jobsOf(c.pane), r.Form == gate.JSON); err != nil {
				return nil, err
			}
		}
		if res.Task != nil || len(res.Jobs) != 1 {
			reply := c.taskReply(res, in)
			if t, ok := reply.(gate.TaskReply); ok {
				t.Text = text
				return t, nil
			}
			return reply, nil
		}
		return gate.JobReply{Job: gateJob(res.Jobs[0], in, c.pane), Text: text}, nil
	})
}

// gateJob puts a job in the words of the gate, for a reader in a sandbox.
func gateJob(j domain.Job, in heard.Sandbox, caller domain.PaneID) gate.Job {
	out := gate.Job{Name: j.Title(), Status: j.Status(), Over: j.Over(), Yours: j.Leader.Pane == caller && caller != 0}
	if j.Paused() {
		out.Paused = cmp.Or(j.Why, "paused")
	}
	if j.FailedCheck() {
		out.Failure = strings.TrimRight(j.CheckReport(), "\n")
	}
	for _, t := range j.Tasks {
		out.Tasks = append(out.Tasks, gate.Task{
			Name: t.Name, State: t.State.String(), Status: t.Status(), Report: t.Report.Or(in, ""),
			Failure: t.Failure.How, Agent: t.Agent.Name.Or(in, t.Agent.Target()), Paused: out.Paused,
		})
	}
	return out
}

func (c *Confined) switchJob(name string, cmd func(from domain.PaneID) domain.Command) Step {
	return c.later(func(s *Service) (domain.Command, error) {
		if me, err := s.confined.inside(c.pane, 0); err != nil || !me.Agent.Active() {
			return nil, errOnlyAgents
		}
		if _, err := c.known(s, name, false); err != nil {
			return nil, err
		}
		return cmd(c.pane), nil
	}, func(domain.Result, heard.Sandbox) gate.Reply { return gate.Done{} })
}

func (c *Confined) jobProof(r gate.JobProof) Step {
	return c.then(func(s *Service) (domain.Command, error) { return c.known(s, r.Job, false) },
		func(s *Service, res domain.Result, _ heard.Sandbox) (gate.Reply, error) {
			if s.words == nil {
				return nil, errNoWords
			}
			text, err := s.words.Proof(res)
			return gate.Text{Text: text}, err
		})
}

// jobOutput replies with what a check printed, which is in a file of the server's, a part
// at a time.
func (c *Confined) jobOutput(r gate.JobOutput) Step {
	type found struct{ what, file string }
	var at found
	first := c.then(func(s *Service) (domain.Command, error) { return c.known(s, r.Job, false) },
		func(s *Service, res domain.Result, _ heard.Sandbox) (gate.Reply, error) {
			if s.words == nil {
				return nil, errNoWords
			}
			what, file, err := s.words.Output(res, r.Criterion, r.Task, r.Before, r.Finding)
			at = found{what, file}
			return nil, err
		})
	return func(ctx context.Context, send func(gate.Reply)) error {
		failed := false
		if err := first(ctx, func(r gate.Reply) {
			if r != nil {
				failed = true
				send(r)
			}
		}); err != nil || failed {
			return err
		}
		text, next, err := readOutput(at.file, r.From)
		if err != nil {
			return sendOne(ctx, send, nil, errors.New(at.what+", but floe no longer has what it printed"))
		}
		return sendOne(ctx, send, gate.Output{What: at.what, Text: text, Next: next}, nil)
	}
}

// readOutput reads a part of a file from a byte on, to the end of a line where it can, and
// says where the rest begins, or 0 if that was all.
func readOutput(file string, from int) (text string, next int, err error) {
	f, err := os.Open(file)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	buf := make([]byte, maxOutput+1)
	n, err := f.ReadAt(buf, int64(from))
	if err != nil && !errors.Is(err, io.EOF) {
		return "", 0, err
	}
	if n <= maxOutput {
		return domain.PlainOutput(string(buf[:n])), 0, nil
	}
	n = maxOutput
	if line := strings.LastIndexByte(string(buf[:n]), '\n'); line >= 0 {
		n = line + 1
	}
	return domain.PlainOutput(string(buf[:n])), from + n, nil
}

// reviewTask hands in what the reviewer in the sender's window says of its task.
func (c *Confined) reviewTask(v domain.Verdict) Step {
	return c.later(func(s *Service) (domain.Command, error) {
		if !s.confined.born(c.pane) {
			return nil, errGuestLeads
		}
		// A finding is typed to the task's agent and to whoever leads it.
		for _, t := range s.jobs.jobs.Tasks() {
			if t.Round.Reviewer.Pane != c.pane && t.Finder.Pane != c.pane {
				continue
			}
			if j, _ := s.jobs.jobs.Job(t.Job); !s.confined.sees(c.pane, j) {
				return nil, refusal(gate.NotAllowed, "the task that you review is led from outside this sandbox, and floe types nothing from a sandbox into an agent outside it. Say what you found in your last message: whoever leads the task can read that")
			}
		}
		s.confined.speaks(c.pane)
		return domain.ReviewTask{From: c.pane, Verdict: v}, nil
	}, c.taskReply)
}

// applyJob applies a job from inside a sandbox, which is then in that sandbox for good: the
// server runs its checks and makes its worktrees itself, in there.
func (c *Confined) applyJob(r gate.ApplyJob) Step {
	type applied struct {
		res    domain.Result
		before []domain.Job
	}
	came := make(chan applied, 1)
	begun := onActor(c, func(s *Service) (any, error) {
		me, err := s.confined.inside(c.pane, 0)
		switch {
		case err != nil:
			return nil, refused(errGuestApplies)
		case !me.Agent.Active():
			return nil, errOnlyAgents
		}
		cmd := domain.ApplyJob{
			Spec: specOf(r.Job), From: c.pane, Lead: r.Lead, Dir: r.Dir, DryRun: r.Plan,
			Leader: domain.AgentStart{Args: r.Programs.Leader},
			Agents: make(map[string]domain.AgentStart), Reviewers: make(map[string]domain.AgentStart),
		}
		for _, p := range r.Programs.Agents {
			cmd.Agents[p.Task] = domain.AgentStart{Args: p.Command}
		}
		for _, p := range r.Programs.Reviewers {
			cmd.Reviewers[p.Task] = domain.AgentStart{Args: p.Command}
		}
		before := s.jobsOf(c.pane)
		s.confined.speaks(c.pane)
		s.applyFrom(cmd, true, func(res domain.Result) { came <- applied{res, before} })
		return nil, nil
	})
	return func(ctx context.Context, send func(gate.Reply)) error {
		if _, err := begun(ctx); err != nil {
			return sendOne(ctx, send, nil, err)
		}
		var got applied
		select {
		case got = <-came:
		case <-ctx.Done():
			return ctx.Err()
		}
		res := got.res
		switch {
		case res.Err != nil:
			return sendOne(ctx, send, nil, res.Err)
		case res.Plan == nil:
			return sendOne(ctx, send, nil, errors.New("floe did not say what came of the job"))
		case r.Plan:
			out := gate.Planned{New: res.Plan.Job == 0, Dir: res.Plan.Dir, Leader: res.Plan.Leader, Agents: res.Plan.Opens()}
			for _, t := range r.Job.Tasks {
				if len(t.Review) > 0 && (slices.Contains(res.Plan.Added, t.Name) || slices.Contains(res.Plan.Changed, t.Name)) {
					out.Reviewers = append(out.Reviewers, t.Name)
				}
			}
			return sendOne(ctx, send, out, nil)
		case len(res.Jobs) != 1:
			return sendOne(ctx, send, nil, errors.New("floe did not say what came of the job"))
		}
		reply, err := onActor(c, func(s *Service) (gate.Reply, error) {
			out := gate.JobReply{Job: gateJob(res.Jobs[0], s.confined.of(c.pane), c.pane)}
			if s.words != nil {
				var err error
				if out.Text, err = s.words.Applied(res.Jobs[0], *res.Plan, got.before, s.jobsOf(c.pane), res.Made); err != nil {
					return nil, err
				}
			}
			return out, nil
		})(ctx)
		return sendOne(ctx, send, reply, err)
	}
}

// specOf is a job that came by a gate as the domain has it. Whoever wrote it is in a
// sandbox, so the job is too, whatever it says of that.
func specOf(j gate.JobSpec) domain.JobSpec {
	out := domain.JobSpec{Name: j.Name, Goal: j.Goal, Leader: j.Leader, Check: j.Check, Frozen: j.Frozen, Decisions: j.Decisions, Sandbox: true}
	for _, c := range j.Criteria {
		before := domain.Before(0)
		switch c.Before {
		case "fails":
			before = domain.BeforeFails
		case "passes":
			before = domain.BeforePasses
		}
		out.Criteria = append(out.Criteria, domain.CriterionSpec{Name: c.Name, Says: c.Says, Check: c.Check, Before: before})
	}
	for _, t := range j.Tasks {
		spec := domain.TaskSpec{Name: t.Name, Agent: t.Agent, Prompt: t.Prompt, After: t.After, Check: t.Check, Worktree: t.Worktree, Touches: t.Touches, Review: t.Review}
		if t.Retry != nil {
			spec.Retry = domain.Retry{Set: true, Times: *t.Retry}
		}
		out.Tasks = append(out.Tasks, spec)
	}
	return out
}
