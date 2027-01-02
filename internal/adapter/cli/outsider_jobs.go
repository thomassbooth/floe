package cli

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// leftOut stands where a job or a task has something that is from a sandbox.
const leftOut = "(left out, as it is from inside a sandbox)"

// sieve makes jobs as an agent outside is told of them. left is set once there was
// anything that it is not told.
type sieve struct{ left bool }

// withoutSandboxJobs is every job as an agent outside is told of it. It goes by what a
// program in a sandbox can have written, whoever did: all of a job that is in one, as its
// file is in the project, a task that was given from inside, and what came of any task
// whose agent or reviewer is in there. Jobs and tasks whose names are left out go by their
// numbers, which floe takes for the names.
func withoutSandboxJobs(jobs []domain.Job) (out []domain.Job, left bool) {
	var s sieve
	out = make([]domain.Job, len(jobs))
	for i, j := range jobs {
		out[i] = s.job(j)
	}
	return out, s.left
}

// told is what the server said of jobs, r, and all the jobs there are, as whoever runs this
// command is to read them. It says on standard error if anything is left out.
func (a *App) told(conn *serverConn, sandboxText bool, r domain.Result, all []domain.Job) (domain.Result, []domain.Job, error) {
	if sandboxText || a.opts.Gate {
		return r, all, nil
	}
	windows, _, err := conn.windows()
	if err != nil {
		return r, all, err
	}
	if !a.forAgentOutside(conn, windows, startedByAgent) {
		return r, all, nil
	}
	r, all, left := toldOutside(r, all)
	if left {
		fmt.Fprintln(os.Stderr, leftOutNote)
	}
	return r, all, nil
}

func toldOutside(r domain.Result, all []domain.Job) (domain.Result, []domain.Job, bool) {
	if r.Task != nil {
		of := func(j domain.Job) bool { return j.Sandbox && j.ID == r.Task.Job }
		var s sieve
		t := s.task(*r.Task, slices.ContainsFunc(r.Jobs, of) || slices.ContainsFunc(all, of), nil)
		r.Task = &t
		jobs, _ := withoutSandboxJobs(r.Jobs)
		others, _ := withoutSandboxJobs(all)
		r.Jobs = jobs
		return r, others, s.left || slices.ContainsFunc(r.Jobs, func(j domain.Job) bool { return j.Sandbox })
	}
	jobs, left := withoutSandboxJobs(r.Jobs)
	others, more := withoutSandboxJobs(all)
	r.Jobs = jobs
	return r, others, left || more && len(r.Jobs) == 0
}

// word is v, or with boxed what stands for it.
func (s *sieve) word(boxed bool, v string) string { return s.as(boxed, v, leftOut) }

func (s *sieve) as(boxed bool, v, instead string) string {
	if !boxed || v == "" {
		return v
	}
	s.left = true
	return instead
}

// words keeps only that there are any.
func (s *sieve) words(boxed bool, all []string) []string {
	if !boxed || len(all) == 0 {
		return all
	}
	s.left = true
	return []string{leftOut}
}

func (s *sieve) heard(t heard.Text) heard.Text {
	if _, ok := t.Within(heard.Nowhere); ok {
		return t
	}
	s.left = true
	return heard.Outside(leftOut)
}

func (s *sieve) party(p domain.Party) domain.Party {
	if _, ok := p.Name.Within(heard.Nowhere); !ok {
		s.left = true
		p.Name = heard.Outside(cmp.Or(p.Target(), "a window that has closed"))
	}
	return p
}

// run has no file with what a check printed, which is not told either. How one ended that
// did not exit can have a program's own words.
func (s *sieve) run(boxed bool, r domain.CheckRun) domain.CheckRun {
	boxed = boxed || r.Sandbox
	r.Output = s.as(boxed, r.Output, "")
	if !r.Exited {
		r.How = s.word(boxed, r.How)
	}
	return r
}

func (s *sieve) failure(boxed bool, f domain.CheckFailure) domain.CheckFailure {
	f.Output = s.heard(f.Output)
	if boxed && !strings.HasPrefix(f.How, "with exit code ") {
		f.How = s.word(true, f.How)
	}
	return f
}

func (s *sieve) reviews(boxed bool, r domain.Reviews) domain.Reviews {
	r.Why = s.word(boxed, r.Why) // commits are as git names them, which nobody can make up
	r.Findings = slices.Clone(r.Findings)
	for i := range r.Findings {
		f := &r.Findings[i]
		f.By = s.party(f.By)
		f.Problem, f.Command, f.Output = s.word(boxed, f.Problem), s.word(boxed, f.Command), s.word(boxed, f.Output)
		f.Paths, f.Run = s.words(boxed, f.Paths), s.run(boxed, f.Run)
	}
	r.Refusals = slices.Clone(r.Refusals)
	for i := range r.Refusals {
		f := &r.Refusals[i]
		f.Problem, f.Paths = s.word(boxed, f.Problem), s.words(boxed, f.Paths)
	}
	return r
}

func (s *sieve) task(t domain.Task, inJob bool, globs map[string]string) domain.Task {
	given := inJob || t.Inside
	boxed := given || t.Sandbox
	t.Name = s.as(given, t.Name, fmt.Sprintf("#%d", t.ID))
	t.Prompt, t.Filed, t.Check = s.word(given, t.Prompt), s.word(given, t.Filed), s.word(given, t.Check)
	// What is frozen in a worktree is found by these two, so those of two tasks still differ.
	t.Worktree, t.Dir = s.word(given, t.Worktree), s.as(given, t.Dir, fmt.Sprintf("%s #%d", leftOut, t.ID))
	t.Touches, t.Review = s.words(given, t.Touches), s.words(given, t.Review)
	t.Command, t.CommandArgs, t.ReviewArgs = s.words(given, t.Command), s.words(given, t.CommandArgs), s.words(given, t.ReviewArgs)
	t.Agent, t.Finder, t.Round.Reviewer = s.party(t.Agent), s.party(t.Finder), s.party(t.Round.Reviewer)
	t.Report, t.TurnFailure = s.heard(t.Report), s.heard(t.TurnFailure)
	t.Failure, t.Run, t.Reviews = s.failure(boxed, t.Failure), s.run(boxed, t.Run), s.reviews(boxed, t.Reviews)
	t.Looked.Frozen = renamed(t.Looked.Frozen, globs)
	t.Looked.Others = slices.Clone(t.Looked.Others)
	for i := range t.Looked.Others {
		o := &t.Looked.Others[i]
		o.Job, o.Globs = s.word(given, o.Job), s.words(given, o.Globs)
	}
	return t
}

func (s *sieve) job(j domain.Job) domain.Job {
	boxed := j.Sandbox
	// Names of its tasks are in other places of it too.
	names, globs := make(map[string]string), make(map[string]string)
	j.Tasks = slices.Clone(j.Tasks)
	if boxed {
		for i, glob := range j.Frozen {
			globs[glob] = s.as(true, glob, fmt.Sprintf("%s %d", leftOut, i+1))
		}
	}
	for i, t := range j.Tasks {
		j.Tasks[i] = s.task(t, boxed, globs)
		names[t.Name] = j.Tasks[i].Name
	}
	named := func(name string) string {
		if now, ok := names[name]; ok {
			return now
		}
		return s.word(boxed, name)
	}
	j.Dropped = slices.Clone(j.Dropped)
	for i := range j.Dropped {
		d := &j.Dropped[i]
		d.Name, d.Reviews = s.word(boxed || d.Sandbox, d.Name), s.reviews(boxed || d.Sandbox, d.Reviews)
	}
	j.Answers = slices.Clone(j.Answers)
	for i := range j.Answers {
		a := &j.Answers[i]
		a.Task, a.Asker, a.By, a.Stuck = named(a.Task), s.word(boxed, a.Asker), s.word(boxed, a.By), s.word(boxed, a.Stuck)
		a.Decided.Added, a.Decided.Changed = s.words(boxed, a.Decided.Added), s.words(boxed, a.Decided.Changed)
		a.Items = slices.Clone(a.Items)
		for k := range a.Items {
			it := &a.Items[k]
			it.Text, it.Options, it.Answer = s.word(boxed, it.Text), s.words(boxed, it.Options), s.word(boxed, it.Answer)
		}
	}
	j.Criteria = slices.Clone(j.Criteria)
	for i := range j.Criteria {
		c := &j.Criteria[i]
		c.Name = s.as(boxed, c.Name, fmt.Sprintf("%s %d", leftOut, i+1))
		c.Says, c.Check = s.word(boxed, c.Says), s.word(boxed, c.Check)
		c.Failure, c.Trial, c.Run = s.failure(boxed, c.Failure), s.run(boxed, c.Trial), s.run(boxed, c.Run)
	}
	j.Name, j.Goal, j.Dir = s.as(boxed, j.Name, j.Number()), s.word(boxed, j.Goal), s.word(boxed, j.Dir)
	j.Frozen, j.Decisions = renamed(j.Frozen, globs), s.words(boxed, j.Decisions)
	j.Leader = s.party(j.Leader)
	return j
}

func renamed(all []string, as map[string]string) []string {
	out := slices.Clone(all)
	for i, v := range out {
		if now, ok := as[v]; ok {
			out[i] = now
		}
	}
	return out
}
