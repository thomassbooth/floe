package lifecycle

import (
	"github.com/thomassbooth/floe/internal/observed"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

// Reports is what an agent has been known to tell of itself. What it never told
// of may well happen without a word.
type Reports struct {
	// Events is set for one that is followed by its events, whichever came so
	// far: whoever turns those into claims knows all that it tells.
	Events bool
	// EndsUnsaid is set for one of those that may not tell of the end of the
	// turn it is in.
	EndsUnsaid bool
	// AnswersUnsaid is set for one that may not tell when what it asked is
	// answered.
	AnswersUnsaid bool
	// Work, Rest and Requests are set once it said by NowIs that it does so. One
	// that says states chooses which, so each stands for itself alone.
	Work, Rest, Requests bool
}

func (r Reports) states() bool { return r.Work || r.Rest || r.Requests }

// note takes in what an observation shows of the agent that leads it.
func (r *Reports) note(o observed.Observation) {
	if _, ok := o.What.(observed.Prompted); ok {
		return // which says nothing of what else it tells
	}
	what, says := o.What.(observed.NowIs)
	switch {
	case !says:
		r.Events = r.Events || !fromWindow(o.Who)
		// Each turn says so anew, as a harness may only learn it part of the way.
		if prompt, taken := o.What.(observed.PromptTaken); taken && !fromWindow(o.Who) {
			r.EndsUnsaid = prompt.EndUnsaid
		}
		asked, _ := o.What.(observed.Asked)
		r.AnswersUnsaid = r.AnswersUnsaid || asked.AnswerUnsaid
	case o.Who.Child != "":
	case what.Status == agent.StatusWorking:
		r.Work = true
	case what.Status == agent.StatusIdle:
		r.Rest = true
	default:
		r.Requests = true
	}
}

// fromWindow reports whether only the window tells whose news it is, so that it
// can be from someone who looks at that.
func fromWindow(o observed.Origin) bool { return !o.Process.Known() && o.Conversation == "" }

// Reports returns what an agent has been known to tell of itself.
func (l *Lifecycle) Reports(id agent.ID) Reports {
	if r := l.whose.runs[id]; r != nil {
		return r.reports
	}
	return Reports{}
}

// LastAsked is when the newest request that is open in an agent or a child of it
// was last made, or zero.
func (l *Lifecycle) LastAsked(lead agent.ID) time.Time {
	var last time.Time
	for _, id := range append(l.Children(lead), lead) {
		if t := l.turns[id]; t != nil {
			for _, a := range t.asks {
				if a.at.After(last) {
					last = a.at
				}
			}
		}
	}
	return last
}

// OnlySeenToAsk reports whether an agent or a child of it has open requests, but
// none that any of them told of.
func (l *Lifecycle) OnlySeenToAsk(lead agent.ID) bool {
	asks := false
	for _, id := range append(l.Children(lead), lead) {
		if t := l.turns[id]; t != nil {
			for _, a := range t.asks {
				if !a.seen {
					return false
				}
				asks = true
			}
		}
	}
	return asks
}
