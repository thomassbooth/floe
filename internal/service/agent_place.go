package service

import (
	"maps"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// placeService finds the window of what is said of an agent by something that
// does not know it, such as a server that runs the hooks of every window. The
// window tells which conversation it shows, and that is all that counts: what
// is said of one that no window shows is held until one does.
type placeService struct {
	panes map[domain.PaneID]*seatedAgent
	// told has the window of a conversation whose own hook knew it, unless
	// something that does not know has spoken of the conversation since.
	told map[talk]domain.PaneID
	held map[talk]*heldTalk
	// heldOrder has the conversations of held, the least recently heard first.
	heldOrder []talk
}

type talk struct{ harness, conversation string }

// heldTalk is what was said of a conversation, the oldest first, with the calls
// that came with it, as in domain.ObserveAgent.
type heldTalk struct {
	observations []observed.Observation
	calls        []domain.ToolCall
}

// seatedAgent is the agent in front in a pane.
type seatedAgent struct {
	harness string
	process observed.Process
	// shows is the conversation on its screen, or enough of the ID's beginning
	// to tell it, or "" while the window does not say.
	shows string
	// had are the conversations it had of which something was placed.
	had map[string]bool
}

const (
	// maxHeldTalks and maxHeldEach bound what is held of conversations that no
	// window may ever show, such as those outside floe.
	maxHeldTalks = 64
	maxHeldEach  = 1024
	// maxHeldCalls is lower, as a call can be long and only one still open
	// matters.
	maxHeldCalls = 32
)

func newPlaceService() *placeService {
	return &placeService{panes: make(map[domain.PaneID]*seatedAgent), told: make(map[talk]domain.PaneID), held: make(map[talk]*heldTalk)}
}

// find returns the pane that observations are about, and those of them that can
// be told now. It holds call with the rest if there are none.
func (p *placeService) find(observations []observed.Observation, call *domain.ToolCall) (domain.PaneID, []observed.Observation) {
	var pane domain.PaneID
	var out []observed.Observation
	for _, o := range observations {
		t := talk{o.Who.Harness, o.Who.Conversation}
		if t.conversation == "" {
			continue
		}
		delete(p.told, t)
		at := p.pane(func(a *seatedAgent) bool { return a.showing(t) })
		if at == 0 && o.Who.Child != "" {
			// What an agent started is still its own once it goes on to
			// another conversation.
			at = p.pane(func(a *seatedAgent) bool { return a.harness == t.harness && a.had[t.conversation] })
		}
		if at == 0 {
			p.hold(t, o)
			continue
		}
		pane = at
		out = append(out, p.panes[at].placed(at, o))
	}
	if pane == 0 && call != nil && len(observations) > 0 {
		who := observations[0].Who
		if h := p.held[talk{who.Harness, who.Conversation}]; h != nil {
			h.calls = lastOf(append(h.calls, *call), maxHeldCalls)
		}
	}
	return pane, out
}

// tell keeps the pane that a hook of a conversation knows to be its own.
func (p *placeService) tell(pane domain.PaneID, who observed.Origin) {
	if who.Conversation != "" {
		p.told[talk{who.Harness, who.Conversation}] = pane
	}
}

// of returns the pane that shows a conversation, or whose hooks say so, or 0. One that had it before does
// not count: another window may go on with it, and not say so yet.
func (p *placeService) of(t talk) domain.PaneID {
	if at := p.pane(func(a *seatedAgent) bool { return a.showing(t) }); at != 0 {
		return at
	}
	return p.told[t]
}

// pane is the first of several, so that it is always the same one.
func (p *placeService) pane(is func(*seatedAgent) bool) domain.PaneID {
	var found domain.PaneID
	for pane, a := range p.panes {
		if is(a) && (found == 0 || pane < found) {
			found = pane
		}
	}
	return found
}

func (a *seatedAgent) showing(t talk) bool {
	return a.shows != "" && a.harness == t.harness && strings.HasPrefix(t.conversation, a.shows)
}

func (a *seatedAgent) placed(pane domain.PaneID, o observed.Observation) observed.Observation {
	a.had[o.Who.Conversation] = true
	o.Who.Window, o.Who.Process, o.Who.Shared, o.Who.Outer = paneWindow(pane), a.process, false, nil
	return o
}

func (p *placeService) hold(t talk, o observed.Observation) {
	p.heldOrder = append(slices.DeleteFunc(p.heldOrder, func(h talk) bool { return h == t }), t)
	if p.held[t] == nil {
		p.held[t] = &heldTalk{}
	}
	p.held[t].observations = lastOf(append(p.held[t].observations, o), maxHeldEach)
	if len(p.heldOrder) > maxHeldTalks {
		p.drop(p.heldOrder[0])
	}
}

func lastOf[T any](s []T, n int) []T { return s[max(0, len(s)-n):] }

func (p *placeService) drop(t talk) {
	delete(p.held, t)
	p.heldOrder = slices.DeleteFunc(p.heldOrder, func(h talk) bool { return h == t })
}

// sighted returns what was held of the conversation that the pane now shows.
func (p *placeService) sighted(n domain.PaneNotice) (out heldTalk) {
	if n.Agent == domain.AgentNone || n.Process == (observed.Process{}) {
		p.forget(n.Pane)
		return out
	}
	a := p.panes[n.Pane]
	if a == nil || a.process != n.Process || a.harness != n.Text {
		a = &seatedAgent{harness: n.Text, process: n.Process, had: make(map[string]bool)}
		p.panes[n.Pane] = a
	}
	a.shows = n.Conversation
	for _, t := range slices.Clone(p.heldOrder) {
		if !a.showing(t) {
			continue
		}
		for _, o := range p.held[t].observations {
			out.observations = append(out.observations, a.placed(n.Pane, o))
		}
		out.calls = append(out.calls, p.held[t].calls...)
		p.drop(t)
	}
	return out
}

// lost reports whether what is said of the pane's agent no longer finds it, as
// it went on to a conversation that its window does not tell yet.
func (p *placeService) lost(pane domain.PaneID) bool {
	a := p.panes[pane]
	return a != nil && a.shows == "" && len(a.had) > 0
}

func (p *placeService) forget(pane domain.PaneID) {
	delete(p.panes, pane)
	maps.DeleteFunc(p.told, func(_ talk, at domain.PaneID) bool { return at == pane })
}
