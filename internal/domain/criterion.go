package domain

import (
	"fmt"
	"slices"

	"github.com/thomassbooth/floe/internal/heard"
)

// Before is what the check of a criterion has to do before any of the job's work is done.
type Before int

const (
	// BeforeAny asks nothing of it.
	BeforeAny Before = iota
	// BeforeFails is for a check of what the job is to bring about, which cannot pass yet.
	BeforeFails
	// BeforePasses is for a check of what the job is to leave as it is.
	BeforePasses
)

var befores = map[Before]string{BeforeFails: "fails", BeforePasses: "passes"}

func (b Before) String() string { return befores[b] }

// ParseBefore is the inverse of String.
func ParseBefore(s string) (Before, bool) {
	for b, name := range befores {
		if name == s {
			return b, true
		}
	}
	return BeforeAny, false
}

// CriterionSpec is one of the things that have to hold for a job to be done, as someone
// wrote it down.
type CriterionSpec struct {
	// Name is "" for the check of a job that names no criteria.
	Name string
	// Says is what has to hold, in words, or "".
	Says string
	// Check is the shell command that shows it, or "" if only someone can judge it.
	Check  string
	Before Before
}

// Criterion is one of a job, and how its check last went.
type Criterion struct {
	CriterionSpec
	State   CheckState
	Failure CheckFailure
	// Trial is the run of its check before any of the work, if it has a Before, and Run
	// the last one after it.
	Trial, Run CheckRun
	// Queued is set while its check is CheckRunning, but waits for others to end. It is
	// worked out for whoever lists jobs, and not kept.
	Queued bool
}

// Status is how its check last went, in a word or two.
func (c Criterion) Status() string {
	switch {
	case c.Check == "":
		return "no check"
	case c.Queued:
		return "queued"
	case c.State == CheckRunning:
		return "running"
	case c.State == CheckFailed:
		return "failed"
	case c.State == CheckOver:
		return "passed"
	}
	return "not run"
}

// Called names its check in a sentence.
func (c CriterionSpec) Called() string {
	if c.Name == "" {
		return "the check"
	}
	return fmt.Sprintf("the check %q", c.Name)
}

// CriterionField is what SpecMistake calls a field of the criterion at index i, or
// with "" all of it.
func CriterionField(i int, field string) string {
	if field == "" {
		return fmt.Sprintf("criteria[%d]", i)
	}
	return fmt.Sprintf("criteria[%d].%s", i, field)
}

// criteria are those of the spec as a job keeps them, of which its check is one without
// a name.
func (s JobSpec) criteria() []CriterionSpec {
	if s.Check != "" {
		return []CriterionSpec{{Check: s.Check}}
	}
	out := slices.Clone(s.Criteria)
	for i := range out {
		out[i].Says = CleanAnswer(out[i].Says)
	}
	return out
}

// Criterion returns the one of that name.
func (s JobSpec) Criterion(name string) (CriterionSpec, bool) {
	all := s.criteria()
	i := slices.IndexFunc(all, func(c CriterionSpec) bool { return c.Name == name })
	if i < 0 {
		return CriterionSpec{}, false
	}
	return all[i], true
}

// Trial is what came of running the check of a criterion before the job's work.
type Trial struct {
	// Ran is set if the check ran to its end and said itself whether it passed. It is
	// not if floe ended it or could not start it, which shows nothing.
	Ran     bool
	Failure CheckFailure
	// Run is what whoever ran it kept of it.
	Run CheckRun
}

// Refuted says why a trial does not bear out what the criterion says of before, or
// is "" if it does.
func (c CriterionSpec) Refuted(t Trial) string {
	failure := t.Failure.clean()
	switch {
	case c.Before == BeforeAny:
		return ""
	case !t.Ran && failure.Failed():
		return fmt.Sprintf("%s did not run to its end, %s, so floe cannot tell what it does before the work: make sure that it runs here\n%s",
			c.Called(), failure.How, failure.printed(heard.Nowhere))
	case !t.Ran:
		return fmt.Sprintf("%s was not run before the work", c.Called())
	case c.Before == BeforeFails && !failure.Failed():
		return fmt.Sprintf(`%s passes already, before any work, so it cannot show that the work was done: correct it, or take out its "before: fails" if that is as it should be`, c.Called())
	case c.Before == BeforePasses && failure.Failed():
		return fmt.Sprintf("%s fails already, before any work, %s, so it cannot show that the work broke nothing: put that right first, or take out its \"before: passes\"\n%s",
			c.Called(), failure.How, failure.printed(heard.Nowhere))
	}
	return ""
}

// sameCheck reports whether what a trial showed of one holds for the other.
func (c CriterionSpec) sameCheck(o CriterionSpec) bool {
	return c.Name == o.Name && c.Check == o.Check && c.Before == o.Before
}

func sameCriteria(specs []CriterionSpec, have []Criterion) bool {
	return slices.EqualFunc(specs, have, func(s CriterionSpec, c Criterion) bool { return s == c.CriterionSpec })
}

// HasChecks reports whether any check has to pass for the job to be done.
func (j Job) HasChecks() bool {
	return slices.ContainsFunc(j.Criteria, func(c Criterion) bool { return c.Check != "" })
}

// Failed returns the criteria whose checks failed when they last ran.
func (j Job) Failed() []Criterion {
	var out []Criterion
	for _, c := range j.Criteria {
		if c.Check != "" && c.State == CheckFailed {
			out = append(out, c)
		}
	}
	return out
}

// Judged returns the criteria that no check shows, which are for someone to judge.
func (j Job) Judged() []Criterion {
	var out []Criterion
	for _, c := range j.Criteria {
		if c.Check == "" {
			out = append(out, c)
		}
	}
	return out
}

// pending is the first criterion whose check has yet to end, or -1. They run in turn,
// as they share the job's folder.
func (j Job) pending() int {
	return slices.IndexFunc(j.Criteria, func(c Criterion) bool {
		return c.Check != "" && (c.State == CheckDue || c.State == CheckRunning)
	})
}

// setCriterion changes one in a copy, as copies of the job share them.
func (j *Job) setCriterion(i int, state CheckState, failure CheckFailure) {
	j.Criteria = slices.Clone(j.Criteria)
	j.Criteria[i].State, j.Criteria[i].Failure = state, failure
}
