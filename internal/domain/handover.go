package domain

import (
	"errors"
	"fmt"
	"slices"
)

// Handover is all that a server passes on to the release that takes its place in the
// same process, while the programs in its windows run on.
type Handover struct {
	// Sessions are as they are saved for a restart, but their windows keep their panes.
	Sessions []SavedSession
	// Recent has the names of the sessions, the last used last.
	Recent []string
	Jobs   []Job
	// Bells are the panes whose windows show that they rang.
	Bells []PaneID
	// LastPane is the last pane that was opened, so that no later one gets the number
	// of one that has closed, by which its programs may still speak of it.
	LastPane PaneID
	Panes    []HeldPane
}

// HeldPane is a pane that nobody reads or writes at the moment, while its program
// runs on. Whoever has it goes on with it from there. A window without one lost its
// program meanwhile.
type HeldPane struct {
	ID PaneID
	// State is all there is to its screen and its input, as its host wrote it down.
	State []byte
	// Terminal is the open file that is floe's end of its terminal.
	Terminal int
}

// HandOver writes down all but the jobs and the panes, and with sessions, as Save returns
// them, in case the caller has added to those.
func (s *Server) HandOver(sessions []SavedSession) Handover {
	byUse := s.Sessions()
	slices.SortFunc(byUse, func(a, b *Session) int { return int(int64(s.used[a.id]) - int64(s.used[b.id])) })
	recent := make([]string, len(byUse))
	for i, sess := range byUse {
		recent[i] = sess.name
	}
	h := Handover{Sessions: sessions, Recent: recent, LastPane: s.lastPane}
	for _, sess := range s.Sessions() {
		for _, w := range sess.windows {
			if w.Bell {
				h.Bells = append(h.Bells, w.Pane)
			}
		}
	}
	slices.Sort(h.Bells)
	return h
}

// TakeOver has a new server go on with the sessions of the one before. title is what
// windows are called until their programs say otherwise. After an error the server is
// not to be used.
func (s *Server) TakeOver(h Handover, title string) error {
	taken := make(map[PaneID]bool)
	for _, saved := range h.Sessions {
		if _, err := s.restoreSession(saved, title, func(w SavedWindow) PaneID { return w.Pane }); err != nil {
			return err
		}
		for _, w := range saved.Windows {
			if w.Pane <= 0 || w.Pane > h.LastPane || taken[w.Pane] {
				return fmt.Errorf("take over session %q: bad pane number %d", saved.Name, w.Pane)
			}
			taken[w.Pane] = true
		}
	}
	for _, p := range h.Panes {
		if p.ID <= 0 || p.ID > h.LastPane {
			return errors.New("take over: a pane has a bad number")
		}
	}
	s.RestoreLeaders(h.Sessions)
	for _, name := range h.Recent {
		if sess, ok := s.SessionByName(name); ok {
			s.used[sess.id] = s.tick()
		}
	}
	for _, pane := range h.Bells {
		if sess, ok := s.SessionForPane(pane); ok {
			sess.MarkBell(pane)
		}
	}
	s.lastPane = h.LastPane
	return nil
}
