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
	at     sidebarTarget
	startY int
	y      int
	moved  bool
}

func (d *sessionDrag) motion(_ *Model, mouse tea.Mouse) {
	d.y = mouse.Y
	d.moved = d.moved || mouse.Y != d.startY
}

// release switches to the session when the press turned out a click.
func (d *sessionDrag) release(m *Model, mouse tea.Mouse) tea.Cmd {
	d.motion(m, mouse)
	if !d.moved {
		switch {
		case d.at.on != m.view:
			return m.goTo(d.at.on, d.at.session, 0, m.targetName(d.at))
		case d.at.session != m.snap.Session:
			m.keys.Reset()
			m.apply(domain.SwitchSession{ID: d.at.session})
		}
		return nil
	}
	m.lastClick = click{} // a drag is not the first half of a double-click
	if m.sessionX == 0 {
		return nil // the sidebar went during the drag
	}
	if spot, ok := m.sidebarLayout().dropSpot(d); ok {
		move := domain.MoveSession{ID: d.at.session, Before: spot.before}
		if v := d.at.on; v == m.view {
			m.apply(move)
		} else if v.link != nil {
			v.link.Apply(move)
		}
	}
	return nil
}

func (d *sessionDrag) cancel() bool { return true }

func (m Model) draggingSession(at sidebarTarget) bool {
	d, ok := m.gesture.(*sessionDrag)
	return ok && d.moved && d.at == at
}

// sessionSpot is a place in the list a session can be dropped.
type sessionSpot struct {
	// before is the session it goes in front of, or zero for the end.
	before domain.SessionID
	// row is the sidebar row between the two sessions there.
	row int
}

// dropSpot returns the place between sessions nearest the mouse, or false
// when dropping there would change nothing. Sessions stay on their machine.
func (v sidebarView) dropSpot(d *sessionDrag) (sessionSpot, bool) {
	var sessions []domain.SessionID
	for _, to := range v.sessions {
		if to.on == d.at.on {
			sessions = append(sessions, to.session)
		}
	}
	from := slices.Index(sessions, d.at.session)
	if from < 0 {
		return sessionSpot{}, false // it has gone, or its last agent has
	}
	heading := make(map[domain.SessionID]int)
	end := 0
	for y, to := range v.rows {
		if to.on != d.at.on || to.session == 0 {
			continue
		}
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
	for i, id := range sessions {
		if y, ok := heading[id]; ok {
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
	if last+1 < len(sessions) {
		bottom.before = sessions[last+1]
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
func (v *view) compareSessions(a, b domain.SessionID) int {
	place := func(id domain.SessionID) int {
		i := slices.IndexFunc(v.sessions.Sessions, func(s domain.SessionInfo) bool { return s.ID == id })
		if i < 0 {
			return len(v.sessions.Sessions)
		}
		return i
	}
	return cmp.Or(cmp.Compare(place(a), place(b)), cmp.Compare(a, b))
}
