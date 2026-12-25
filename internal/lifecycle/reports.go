package lifecycle

import (
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

// Reports is what an agent has been known to tell of itself. What it never told
// of may well happen without a word.
type Reports struct {
	// Events is set for one that is followed by its events, whichever came so
	// far: whoever turns those into claims knows all that it tells.
	Events bool
	// EndsUnsaid is set for one of those that may not tell of the end of a turn.
	EndsUnsaid bool
	// Work, Rest and Requests are set once it said by NowIs that it does so. One
	// that says states chooses which, so each stands for itself alone.
	Work, Rest, Requests bool
}

func (r Reports) states() bool { return r.Work || r.Rest || r.Requests }

// note takes in what an observation shows of the agent that leads it.
func (r *Reports) note(o Observation) {
	if _, ok := o.What.(Prompted); ok {
		return // which says nothing of what else it tells
	}
	what, says := o.What.(NowIs)
	switch {
	case !says:
		r.Events = r.Events || !o.Who.fromWindow()
		prompt, _ := o.What.(PromptTaken)
		r.EndsUnsaid = r.EndsUnsaid || prompt.EndUnsaid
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
func (o Origin) fromWindow() bool { return !o.Process.known() && o.Conversation == "" }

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
