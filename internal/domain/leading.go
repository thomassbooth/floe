package domain

import (
	"errors"
	"fmt"
	"slices"
)

// deepestLevel is how far below the top an agent can work: for one that leads, who
// works for another itself.
const deepestLevel = 2

// crews says who works for whom, for as long as both windows have an agent.
type crews []WindowInfo

func (c crews) at(pane PaneID) (WindowInfo, bool) {
	i := slices.IndexFunc(c, func(w WindowInfo) bool { return pane != 0 && w.Pane == pane })
	if i < 0 {
		return WindowInfo{}, false
	}
	return c[i], true
}

// worksFor reports whether the agent in pane has lead above it, at whatever distance.
func (c crews) worksFor(pane, lead PaneID) bool {
	for range c { // jobs of old can go in a circle
		w, ok := c.at(pane)
		if !ok || w.Leader == 0 {
			return false
		}
		if pane = w.Leader; pane == lead {
			return true
		}
	}
	return false
}

// level is how many agents the one in pane has above it.
func (c crews) level(pane PaneID) int {
	n := 0
	for w, ok := c.at(pane); ok && n < len(c); n++ {
		if w, ok = c.at(w.Leader); !ok || !w.Agent.Active() {
			break
		}
	}
	return n
}

// below is how many levels there are under the agent in pane.
func (c crews) below(pane PaneID) int {
	top, deepest := c.level(pane), 0
	for _, w := range c {
		if w.Agent.Active() && c.worksFor(w.Pane, pane) {
			deepest = max(deepest, c.level(w.Pane)-top)
		}
	}
	return deepest
}

// MayLead says why the agent in a pane cannot have others work for it, if so.
func (s *Server) MayLead(pane PaneID) error {
	if crews(s.Windows()).level(pane) >= deepestLevel {
		return errors.New("an agent two levels below the top cannot lead others: do the work yourself")
	}
	return nil
}

// MayWorkFor says why the agent in a pane cannot work for the one in the pane lead, if so.
func (s *Server) MayWorkFor(pane, lead PaneID) error {
	if err := s.MayLead(lead); err != nil {
		return err
	}
	c := crews(s.Windows())
	w, _ := c.at(pane)
	switch {
	case c.worksFor(lead, pane):
		return fmt.Errorf("the agent in %s is above you, so it cannot work for you: do it yourself, or ask it with floe agent ask", w.Target())
	case w.Leader != lead && c.level(lead)+1+c.below(pane) > deepestLevel:
		return fmt.Errorf("the agent in %s leads agents of its own, which would be too many levels below the top: give this to another agent, or do it yourself", w.Target())
	}
	return nil
}

// Assign has the agent in a pane work for the one in the pane lead, and those that it
// leads move with it. It stays where it is if MayWorkFor has something against it.
func (s *Server) Assign(pane, lead PaneID) {
	if pane == lead || s.MayWorkFor(pane, lead) != nil {
		return
	}
	for _, sess := range s.sessions {
		for _, w := range sess.windows {
			if w.Pane == pane {
				w.Leader = lead
			}
		}
	}
}
