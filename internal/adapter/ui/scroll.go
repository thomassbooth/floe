package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

const wheelLines = 3

// mouseWheel sends a full-screen program, which has no history, up and
// down arrows instead, as most terminals do.
func (m *Model) mouseWheel(msg tea.MouseWheelMsg) {
	if m.overlay != nil && !m.overlay.wheel(*m, cellUnder(msg.Mouse())) {
		switch msg.Button {
		case tea.MouseWheelUp:
			m.keyToOverlay(domain.Key{Code: domain.KeyUp})
		case tea.MouseWheelDown:
			m.keyToOverlay(domain.Key{Code: domain.KeyDown})
		}
		return
	}
	mouse := msg.Mouse()
	w, ok := m.snap.WindowAt(mouse.X, mouse.Y)
	if !ok {
		return
	}
	if w.Content.Contains(mouse.X, mouse.Y) && m.wantsMouse(w) {
		c := &capture{of: m.refTo(w), content: w.Content, button: mouseButtons[mouse.Button]}
		m.forward(c, domain.MouseWheel, mouse)
		return
	}
	st, ok := m.backend.State(w.Pane)
	if !ok {
		return
	}
	var up bool
	switch mouse.Button {
	case tea.MouseWheelUp:
		up = true
	case tea.MouseWheelDown:
	default:
		return
	}

	if m.copiesIn(w) {
		if up {
			m.wheelCopyMode(-wheelLines)
		} else {
			m.wheelCopyMode(wheelLines)
		}
		return
	}

	if st.AltScreen {
		key := domain.Key{Code: domain.KeyDown}
		if up {
			key.Code = domain.KeyUp
		}
		for range wheelLines {
			m.backend.Apply(domain.SendKey{Key: key, Session: m.snap.Session, Window: w.ID})
		}
		return
	}

	if !m.backend.Connected() {
		return // the history stays with the server
	}
	top := min(m.topOf(w.Pane), st.LiveTop())
	if up {
		top = max(top-wheelLines, st.Dropped)
	} else {
		top += wheelLines
	}
	if top >= st.LiveTop() {
		top = domain.Live
	}
	m.setTop(w.Pane, top)
}

// topOf is the first line shown of a pane, or domain.Live.
func (v *view) topOf(pane domain.PaneID) int {
	if top, held := v.top[pane]; held {
		return top
	}
	return domain.Live
}

// scrolled is how many lines up from its live screen a pane is shown.
func (m Model) scrolled(pane domain.PaneID) int {
	top, held := m.top[pane]
	if !held {
		return 0
	}
	st, _ := m.backend.State(pane)
	return max(st.LiveTop()-max(top, st.Dropped), 0)
}

// setTop shows a pane from line top on whatever it prints, also if that is the
// first of its live screen now, or with domain.Live follows what it prints. It
// drops a selection in that pane, since its cells no longer line up.
func (m *Model) setTop(pane domain.PaneID, top int) {
	if s := m.selection; s != nil && s.pane == pane && s.top != top {
		m.dropSelection()
	}
	if top == domain.Live {
		delete(m.top, pane)
		return
	}
	m.top[pane] = top
}

// clampTops moves the views of lines that are gone.
func (m *Model) clampTops() {
	for pane, top := range m.top {
		st, ok := m.backend.State(pane)
		switch {
		// A line that is yet to come was one of a server before this one.
		case !ok, st.AltScreen, top > st.LiveTop():
			m.setTop(pane, domain.Live)
		case top >= st.Dropped:
		case st.Scrollback == 0: // cleared
			m.setTop(pane, domain.Live)
		default:
			m.setTop(pane, st.Dropped)
		}
	}
}

// unscrollOnInput jumps back to the bottom on typing, like a terminal.
func (m *Model) unscrollOnInput(cmd domain.Command) {
	var target domain.WindowID
	switch c := cmd.(type) {
	case domain.SendKey:
		target = c.Window
	case domain.Paste:
		target = c.Window
	default:
		return
	}
	for _, w := range m.snap.Windows {
		if (target == 0 && w.Focused && w.Pane != m.turnedFrom) || w.ID == target {
			m.setTop(w.Pane, domain.Live)
		}
	}
}

// shownGrid is what a window shows of a pane.
func (m Model) shownGrid(pane domain.PaneID) (domain.Grid, bool) {
	return m.backend.Grid(pane, m.topOf(pane))
}
