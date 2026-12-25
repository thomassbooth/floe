package lifecycle

import (
	"github.com/thomassbooth/floe/internal/observed"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

// prompt is what an agent was last asked to do.
type prompt struct {
	text, conversation string
	at                 time.Time
}

func (s *step) prompted(r *run, o observed.Observation, what observed.Prompted) error {
	id := r.id.Agent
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
