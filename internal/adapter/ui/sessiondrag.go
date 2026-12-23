package ui

import (
	"cmp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/thomassbooth/floe/internal/domain"
)

// sessionDrag is a press on a session's heading in the sidebar: a click
// until the mouse leaves the row, then a drag to another place in the list.
// It keeps only where the mouse is, so the list may change under it.
type sessionDrag struct {
	session domain.SessionID
	startY  int
	y       int
	moved   bool
}

func (d *sessionDrag) motion(_ *Model, mouse tea.Mouse) {
	d.y = mouse.Y
	d.moved = d.moved || mouse.Y != d.startY
}

// release switches to the session when the press turned out a click.
func (d *sessionDrag) release(m *Model, mouse tea.Mouse) tea.Cmd {
	d.motion(m, mouse)
	if !d.moved {
		if d.session != m.snap.Session {
			m.keys.Reset()
			m.apply(domain.SwitchSession{ID: d.session})
		}
		return nil
	}
	m.lastClick = click{} // a drag is not the first half of a double-click
	if m.sessionX == 0 {
		return nil // the sidebar went during the drag
	}
	if spot, ok := m.sidebarLayout().dropSpot(d); ok {
		m.apply(domain.MoveSession{ID: d.session, Before: spot.before})
	}
	return nil
}

func (d *sessionDrag) cancel() bool { return true }

func (m Model) draggingSession(id domain.SessionID) bool {
	d, ok := m.gesture.(*sessionDrag)
	return ok && d.moved && d.session == id
}

// sessionSpot is a place in the list a session can be dropped.
type sessionSpot struct {
	// before is the session it goes in front of, or zero for the end.
	before domain.SessionID
	// row is the sidebar row between the two sessions there.
	row int
}

// dropSpot returns the place between sessions nearest the mouse, or false
// when dropping there would change nothing.
func (v sidebarView) dropSpot(d *sessionDrag) (sessionSpot, bool) {
	from := slices.Index(v.sessions, d.session)
	if from < 0 {
		return sessionSpot{}, false // it has gone, or its last agent has
	}
	heading := make(map[domain.SessionID]int)
	end := 0
	for y, to := range v.rows {
		if to.window == 0 {
			heading[to.session] = y
		}
		end = max(end, y+1)
	}
	at, best := -1, sessionSpot{}
	away := func(s sessionSpot) int { return max(d.y-s.row, s.row-d.y) }
	consider := func(i int, spot sessionSpot) {
		if at < 0 || away(spot) < away(best) {
			at, best = i, spot
		}
	}
	last := -1
	for i, id := range v.sessions {
		if y, ok := heading[id]; ok {
			// The row above a heading is always blank.
			consider(i, sessionSpot{before: id, row: y - 1})
			last = i
		}
	}
	if last < 0 {
		return sessionSpot{}, false
	}
	// The place after the last session in view may still be before others
	// that did not fit.
	bottom := sessionSpot{row: min(end, len(v.lines)-1)}
	if last+1 < len(v.sessions) {
		bottom.before = v.sessions[last+1]
	}
	consider(last+1, bottom)
	return best, at != from && at != from+1
}

func (m Model) drawDropLine(scr uv.Screen, v sidebarView) {
	d, ok := m.gesture.(*sessionDrag)
	if !ok || !d.moved {
		return
	}
	spot, ok := v.dropSpot(d)
	if !ok {
		return
	}
	panel := lipgloss.NewStyle().Background(m.theme.SidebarBg)
	line := panel.Render(" ") + panel.Foreground(m.theme.Accent).Render(strings.Repeat("━", sidebarWidth-2)) + panel.Render(" ")
	uv.NewStyledString(line).Draw(scr, uv.Rect(0, spot.row, sidebarWidth, 1))
}

// compareSessions follows the server's list. A session not on it yet goes
// after those that are.
func (m Model) compareSessions(a, b domain.SessionID) int {
	place := func(id domain.SessionID) int {
		i := slices.IndexFunc(m.sessions.Sessions, func(s domain.SessionInfo) bool { return s.ID == id })
		if i < 0 {
			return len(m.sessions.Sessions)
		}
		return i
	}
	return cmp.Or(cmp.Compare(place(a), place(b)), cmp.Compare(a, b))
}
