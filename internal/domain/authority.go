package domain

import (
	"fmt"
	"slices"
	"strings"
)

// maxDecisions is far more than anyone settles before the work.
const maxDecisions = 40

// Author is who last set something of a job.
type Author int

const (
	// NoAuthor is for what a job does not have, and for what one has from before floe
	// kept who set it.
	NoAuthor Author = iota
	ByUser
	ByAgent
)

var authors = map[Author]string{ByUser: "user", ByAgent: "agent"}

func (a Author) String() string { return authors[a] }

// ParseAuthor is the inverse of String.
func ParseAuthor(s string) (Author, bool) {
	for a, name := range authors {
		if name == s {
			return a, true
		}
	}
	return NoAuthor, s == ""
}

// Authors says who last set each of what a job is held to. Once the job is there, only
// the user can change any of them: gates that the agents under them can rewrite are
// worth nothing.
type Authors struct {
	Criteria, Frozen, Decisions Author
}

// each has them in the order that held names them.
func (a *Authors) each() [3]*Author { return [3]*Author{&a.Criteria, &a.Frozen, &a.Decisions} }

func (p Party) author() Author {
	if p.IsUser() {
		return ByUser
	}
	return ByAgent
}

// Guarded reports whether any of what the job is held to is not an agent's, so that no
// agent may be rid of the job, and begin it again without that. What nobody is known
// to have set, in a job from before floe kept that, counts as the user's.
func (j Job) Guarded() bool {
	has := [3]bool{len(j.Criteria) > 0, len(j.Frozen) > 0, len(j.Decisions) > 0}
	for i, by := range j.Authors.each() {
		if has[i] && *by != ByAgent {
			return true
		}
	}
	return false
}

// DecisionField is what SpecMistake calls the decision at index i.
func DecisionField(i int) string { return fmt.Sprintf("decisions[%d]", i) }

// decisions are those of the spec as a job keeps them.
func (s JobSpec) decisions() []string {
	out := make([]string, len(s.Decisions))
	for i, d := range s.Decisions {
		out[i] = CleanAnswer(d)
	}
	return out
}

// held names what of a job only the user can change, and says which of it spec has and
// has otherwise than the job. A spec that leaves one out says nothing of it, so that
// stays as it is.
func (j Job) held(spec JobSpec) (names [3]string, has, differs [3]bool) {
	names = [3]string{"criteria", "frozen paths", "decisions"}
	if spec.Check != "" {
		names[0] = "check"
	}
	has = [3]bool{len(spec.criteria()) > 0, len(spec.Frozen) > 0, len(spec.Decisions) > 0}
	differs = [3]bool{
		has[0] && !sameCriteria(spec.criteria(), j.Criteria),
		has[1] && !slices.Equal(spec.Frozen, j.Frozen),
		has[2] && !slices.Equal(spec.decisions(), j.Decisions),
	}
	return names, has, differs
}

// overreach says what of a job an agent that applies spec would change and may not.
// Adding one that the job lacks is a change as well.
func (j Job) overreach(spec JobSpec) error {
	names, _, differs := j.held(spec)
	var changed []string
	for i, name := range names {
		if differs[i] {
			changed = append(changed, name)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	return fmt.Errorf("this file would change the %s of the job %q, which no agent can: what the work is held to is the user's to set, and not theirs who do it. To change tasks, leave that out of the file or have it as floe job show %s prints it, and apply the file again. For the change itself the user has to apply it, in a window without an agent: floe job apply FILE",
		strings.Join(changed, " and "), j.Name, shellQuote(j.Name))
}

// settled is what a job's agents are told was decided before their work.
func (j Job) settled() string {
	if len(j.Decisions) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("These are settled already. Go by them, and do not reopen them:\n")
	for _, d := range j.Decisions {
		b.WriteString("- " + strings.ReplaceAll(d, "\n", "\n  ") + "\n")
	}
	return b.String()
}

func decisionsMistakes(decisions []string, add func(field, text string)) {
	if len(decisions) > maxDecisions {
		add("decisions", fmt.Sprintf("the job has %d decisions: use %d at most, and put the rest in a file that one of them points to", len(decisions), maxDecisions))
	}
	for i, d := range decisions {
		add(DecisionField(i), textMistake(fmt.Sprintf("decision %d of the job", i+1), d, true))
	}
}
