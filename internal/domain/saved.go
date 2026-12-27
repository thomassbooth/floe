package domain

import "fmt"

// SavedSession is a session written down to restore after a restart.
// Programs and titles are not saved: restored windows start fresh shells, which
// may bring back an agent's conversation.
type SavedSession struct {
	Name string
	Area Rect
	// Windows are back to front.
	Windows []SavedWindow
}

// SavedWindow is a window written down.
type SavedWindow struct {
	// ID is kept so windows come back with the numbers people know them by.
	ID    WindowID
	Frame Rect
	// Restore is where a maximized or snapped window goes back to; empty
	// for a free window.
	Restore Rect
	// Spot and RestoreSpot are what Frame and Restore were worked out from.
	// Those alone would keep windows squashed for good if the terminal was
	// small when they were saved. Both are zero in older files.
	Spot, RestoreSpot Spot

	Focused   bool
	Minimized bool
	Pinned    bool
	Name      string
	// Pane lets the caller look up details such as the directory. It means
	// nothing after a restart.
	Pane PaneID
	// Dir is where the restored window's shell starts.
	Dir string
	// Conversation is that of the agent in the window, or zero.
	Conversation Conversation
	// Leader is the window of the agent that this one's works for, or zero.
	Leader SavedPlace
}

// SavedPlace names a window for as long as its session keeps its name, also after a
// restart.
type SavedPlace struct {
	Session string
	Window  WindowID
}

// Conversation is one that an agent can be started again with.
type Conversation struct {
	// Kind names the agent, as in Agent, and ID is its own name for it.
	Kind, ID string
}

// Save writes down every session in the order they are listed, which is how
// restoring them one by one brings the order back.
func (s *Server) Save() []SavedSession {
	sessions := s.Sessions()
	out := make([]SavedSession, len(sessions))
	for i, sess := range sessions {
		out[i] = sess.save()
		for j := range out[i].Windows {
			w := &out[i].Windows[j]
			if lead, ok := s.WindowOfPane(sess.windows[w.ID].Leader); ok {
				w.Leader = SavedPlace{Session: lead.SessionName, Window: lead.Window}
			}
		}
	}
	return out
}

// RestoreLeaders says which agents work for which, once every session that could
// be restored is back.
func (s *Server) RestoreLeaders(saved []SavedSession) {
	windows := make(map[SavedPlace]*Window)
	for _, sess := range s.sessions {
		for id, w := range sess.windows {
			windows[SavedPlace{Session: sess.name, Window: id}] = w
		}
	}
	for _, ss := range saved {
		for _, sw := range ss.Windows {
			w, lead := windows[SavedPlace{Session: ss.Name, Window: sw.ID}], windows[sw.Leader]
			if w != nil && lead != nil {
				w.Leader = lead.Pane
			}
		}
	}
}

// Assign has the agent in a pane work for the one in the pane lead. One that leads
// others itself stays a lead, so that nobody else's agents move with it.
func (s *Server) Assign(pane, lead PaneID) {
	var agent *Window
	for _, sess := range s.sessions {
		for _, w := range sess.windows {
			switch {
			case w.Leader == pane:
				return
			case w.Pane == pane:
				agent = w
			}
		}
	}
	if agent != nil && pane != lead {
		agent.Leader = lead
	}
}

func (s *Session) save() SavedSession {
	focus, _ := s.focused()
	saved := SavedSession{Name: s.name, Area: s.area}
	for _, id := range s.stack.IDs() {
		w := s.windows[id]
		var restore Rect
		restoreSpot, held := s.restore[id]
		if held {
			restore = restoreSpot.in(s.area)
		}
		saved.Windows = append(saved.Windows, SavedWindow{
			ID:          id,
			Frame:       s.spots[id].in(s.area),
			Restore:     restore,
			Spot:        s.spots[id],
			RestoreSpot: restoreSpot,
			Focused:     id == focus,
			Minimized:   s.isMinimized(id),
			Pinned:      w.Pinned,
			Name:        w.Name,
			Pane:        w.Pane,
		})
	}
	return saved
}

// RestoreSession brings back a saved session with a new pane, titled title,
// per window. The caller still has to start the panes.
func (s *Server) RestoreSession(saved SavedSession, title string) (*Session, error) {
	sess, err := s.CreateSession(saved.Name)
	if err != nil {
		return nil, fmt.Errorf("restore session: %w", err)
	}
	sess.area = saved.Area
	var focus WindowID
	for _, sw := range saved.Windows {
		if _, taken := sess.windows[sw.ID]; taken || sw.ID <= 0 {
			_ = s.RemoveSession(sess.ID())
			return nil, fmt.Errorf("restore session %q: bad window number %d", saved.Name, sw.ID)
		}
		sess.lastWindow = sw.ID - 1
		w := sess.add(title, s.NewPaneID(), sw.Frame)
		sess.windows[w.ID].Pinned = sw.Pinned
		sess.windows[w.ID].Name = sw.Name
		if savedAs(sw.Spot, sw.Frame, sess.area) {
			sess.spots[w.ID] = sw.Spot
		}
		switch {
		case savedAs(sw.RestoreSpot, sw.Restore, sess.area):
			sess.restore[w.ID] = sw.RestoreSpot
		case !sw.Restore.Empty():
			sess.restore[w.ID] = spotAt(sw.Restore, sess.area)
		}
		if sw.Focused {
			focus = w.ID
		}
		if sw.Minimized {
			sess.minimized = append(sess.minimized, w.ID)
		}
	}
	// New windows are numbered after the highest restored one.
	sess.lastWindow = 0
	for id := range sess.windows {
		sess.lastWindow = max(sess.lastWindow, id)
	}
	if focus != 0 {
		sess.Focus(focus)
	}
	return sess, nil
}

// savedAs reports whether spot was saved along with frame. If they disagree,
// only the frame was kept up to date, as when someone edits the file.
func savedAs(spot Spot, frame, area Rect) bool {
	return spot != (Spot{}) && spot.in(area) == frame
}
