package lifecycle

import (
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/observed"
)

// prompt is what an agent was last asked to do.
type prompt struct {
	text, conversation string
	at                 time.Time
}

func (s *step) prompted(r *run, o observed.Observation, what observed.Prompted) error {
	id := r.id.Agent
	if what.Text != "" {
		s.took(r, Taken{At: o.At, Text: what.Text, Late: s.tookLate(id, o.At)})
	}
	if what.Text != "" && !o.At.Before(s.prompts[id].at) {
		s.prompts[id] = prompt{text: what.Text, conversation: o.Who.Conversation, at: o.At}
	}
	return nil
}

// Prompt is what a person last asked of an agent in the conversation it is in, or
// "" if its harness does not tell.
func (l *Lifecycle) Prompt(id agent.ID) string {
	p := l.prompts[id]
	if in := l.Conversation(id); p.conversation != "" && p.conversation != in {
		return ""
	}
	return p.text
}

// Taken is word that an agent was given something to do, in a turn that this started
// or that went on.
type Taken struct {
	At time.Time
	// Text is what a person asked, as far as the harness hands that on, or "" for word
	// that tells only that there was something. Many harnesses give both.
	Text string
	// Number counts them for each agent in the order that they were heard of.
	Number int
	// Late is set if it came too late to tell of a turn, which may never have shown.
	Late bool
}

// took keeps the latest of what each agent took in, in the order it happened.
func (s *step) took(r *run, t Taken) {
	all := s.taken[r.id.Agent]
	same := func(k Taken) bool { return k.At.Equal(t.At) && k.Text == t.Text }
	if r.isChild() || slices.ContainsFunc(all, same) {
		return
	}
	t.Number = s.LastTaken(r.id.Agent) + 1
	i := len(all)
	for i > 0 && all[i-1].At.After(t.At) {
		i--
	}
	all = slices.Insert(all, i, t)
	if len(all) > maxRecent {
		all = slices.Delete(all, 0, len(all)-maxRecent)
	}
	s.taken[r.id.Agent] = all
}

func (s *step) tookLate(id agent.ID, at time.Time) bool {
	return slices.ContainsFunc(s.taken[id], func(t Taken) bool { return t.Late && t.At.Equal(at) })
}

// Taken returns the latest of what an agent took in, in the order it happened.
func (l *Lifecycle) Taken(id agent.ID) []Taken { return slices.Clone(l.taken[id]) }

// LastTaken is the number of what was last heard that an agent took in, or 0. Nothing
// up to it is about a prompt that is yet to be typed.
func (l *Lifecycle) LastTaken(id agent.ID) int {
	last := 0
	for _, t := range l.taken[id] {
		last = max(last, t.Number)
	}
	return last
}

// TellsPrompts reports whether an agent's harness hands on what is asked of it, as far
// as is known by now.
func (l *Lifecycle) TellsPrompts(id agent.ID) bool { return l.prompts[id].text != "" }
