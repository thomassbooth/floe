package domain

import (
	"fmt"
	"maps"
	"slices"

	"github.com/thomassbooth/floe/internal/heard"
)

// SavedSession is a session written down to restore after a restart.
// Programs and titles are not saved: restored windows start fresh shells, which
// may bring back an agent's conversation.
type SavedSession struct {
	Name string
	Area Rect
	// Page is the current one. It and those of the windows are zero in files from
	// before there were pages, which makes them all one page.
	Page PageID
	// JobPages has the pages of jobs.
	JobPages map[JobID]PageID
	// Windows are back to front.
	Windows []SavedWindow
}

// SavedWindow is a window written down.
type SavedWindow struct {
	// ID is kept so windows come back with the numbers people know them by.
	ID    WindowID
	Page  PageID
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
	// NameFrom and TitleFrom are as in Window. The title itself is not kept: the mark holds
	// for whatever the window shows until a program titles it again.
	NameFrom, TitleFrom heard.Sandbox
	// Pane lets the caller look up details such as the directory. It means
	// nothing after a restart, but does in a Handover.
	Pane PaneID
	// Dir is where the restored window's shell starts.
	Dir string
	// Conversation is that of the agent in the window, or zero.
	Conversation Conversation
	// Leader is the window of the agent that this one's works for, or zero.
	Leader SavedPlace
	// Sandboxed is set for a window that floe started in a sandbox, which it is started in
	// again, and OpenedBy is the window from which it was opened there, or zero.
	Sandboxed bool
	OpenedBy  SavedPlace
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
			if by, ok := s.WindowOfPane(sess.windows[w.ID].Sandbox.By); ok {
				w.OpenedBy = SavedPlace{Session: by.SessionName, Window: by.Window}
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
			// It counts only once both are in one run again.
			if by := windows[sw.OpenedBy]; w != nil && by != nil && w.Sandbox.Born() && by.Sandbox.Born() {
				w.Sandbox.By = by.Pane
			}
		}
	}
}

func (s *Session) save() SavedSession {
	focus, _ := s.focused()
	saved := SavedSession{Name: s.name, Area: s.area, Page: s.page, JobPages: maps.Clone(s.jobPages)}
	for _, id := range s.stack.IDs() {
		w := s.windows[id]
		var restore Rect
		restoreSpot, held := s.restore[id]
		if held {
			restore = restoreSpot.in(s.area)
		}
		saved.Windows = append(saved.Windows, SavedWindow{
			ID:          id,
			Page:        w.Page,
			Frame:       s.spots[id].in(s.area),
			Restore:     restore,
			Spot:        s.spots[id],
			RestoreSpot: restoreSpot,
			Focused:     id == focus,
			Minimized:   s.isMinimized(id),
			Pinned:      w.Pinned,
			Name:        w.Name,
			NameFrom:    w.NameFrom,
			TitleFrom:   w.TitleFrom,
			Pane:        w.Pane,
			Sandboxed:   w.Sandbox.Wanted(),
		})
	}
	return saved
}

// RestoreSession brings back a saved session with a new pane, titled title,
// per window. The caller still has to start the panes.
func (s *Server) RestoreSession(saved SavedSession, title string) (*Session, error) {
	saved.Windows = slices.Clone(saved.Windows)
	for i := range saved.Windows {
		saved.Windows[i].NameFrom = saved.Windows[i].NameFrom.AfterRestart()
		saved.Windows[i].TitleFrom = saved.Windows[i].TitleFrom.AfterRestart()
	}
	return s.restoreSession(saved, title, func(SavedWindow) PaneID { return s.NewPaneID() })
}

func (s *Server) restoreSession(saved SavedSession, title string, pane func(SavedWindow) PaneID) (*Session, error) {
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
		w := sess.add(title, pane(sw), max(sw.Page, 1), fit(sw.Frame, sess.area))
		sess.windows[w.ID].Pinned = sw.Pinned
		sess.windows[w.ID].Name, sess.windows[w.ID].NameFrom = sw.Name, sw.NameFrom
		sess.windows[w.ID].TitleFrom = sw.TitleFrom
		if sw.Sandboxed {
			sess.windows[w.ID].Sandbox = Sandbox{Kind: SandboxBorn}
		}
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
	sess.page = max(saved.Page, 1)
	maps.Copy(sess.jobPages, saved.JobPages)
	if focus != 0 {
		sess.Focus(focus)
	}
	sess.settle()
	return sess, nil
}

// savedAs reports whether spot was saved along with frame. If they disagree,
// only the frame was kept up to date, as when someone edits the file.
func savedAs(spot Spot, frame, area Rect) bool {
	return spot != (Spot{}) && spot.in(area) == frame
}
