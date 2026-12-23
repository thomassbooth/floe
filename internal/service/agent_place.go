package service

import (
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// placeService finds the window of what is said of an agent by something that
// does not know it, such as a server that runs the hooks of every window. The
// window tells which conversation it shows, and that is all that counts: what
// is said of one that no window shows is held until one does.
type placeService struct {
	panes map[domain.PaneID]*seatedAgent
	held  map[talk][]lifecycle.Observation
	// heldOrder has the conversations of held, the least recently heard first.
	heldOrder []talk
}

type talk struct{ harness, conversation string }

// seatedAgent is the agent in front in a pane.
type seatedAgent struct {
	harness string
	process lifecycle.Process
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
)

func newPlaceService() *placeService {
	return &placeService{panes: make(map[domain.PaneID]*seatedAgent), held: make(map[talk][]lifecycle.Observation)}
}

// find returns the pane that observations are about, and those of them that can
// be told now.
func (p *placeService) find(observations []lifecycle.Observation) (domain.PaneID, []lifecycle.Observation) {
	var pane domain.PaneID
	var out []lifecycle.Observation
	for _, o := range observations {
		t := talk{o.Who.Harness, o.Who.Conversation}
		if t.conversation == "" {
			continue
		}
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
	return pane, out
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

func (a *seatedAgent) placed(pane domain.PaneID, o lifecycle.Observation) lifecycle.Observation {
	a.had[o.Who.Conversation] = true
	o.Who.Window, o.Who.Process, o.Who.Shared, o.Who.Outer = paneWindow(pane), a.process, false, nil
	return o
}

func (p *placeService) hold(t talk, o lifecycle.Observation) {
	p.heldOrder = append(slices.DeleteFunc(p.heldOrder, func(h talk) bool { return h == t }), t)
	held := append(p.held[t], o)
	p.held[t] = held[max(0, len(held)-maxHeldEach):]
	if len(p.heldOrder) > maxHeldTalks {
		p.drop(p.heldOrder[0])
	}
}

func (p *placeService) drop(t talk) {
	delete(p.held, t)
	p.heldOrder = slices.DeleteFunc(p.heldOrder, func(h talk) bool { return h == t })
}

// sighted returns what was held of the conversation that the pane now shows.
func (p *placeService) sighted(n domain.PaneNotice) []lifecycle.Observation {
	if n.Agent == domain.AgentNone || n.Process == (lifecycle.Process{}) {
		p.forget(n.Pane)
		return nil
	}
	a := p.panes[n.Pane]
	if a == nil || a.process != n.Process || a.harness != n.Text {
		a = &seatedAgent{harness: n.Text, process: n.Process, had: make(map[string]bool)}
		p.panes[n.Pane] = a
	}
	a.shows = n.Conversation
	var out []lifecycle.Observation
	for _, t := range slices.Clone(p.heldOrder) {
		if !a.showing(t) {
			continue
		}
		for _, o := range p.held[t] {
			out = append(out, a.placed(n.Pane, o))
		}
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

func (p *placeService) forget(pane domain.PaneID) { delete(p.panes, pane) }
