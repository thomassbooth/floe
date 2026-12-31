package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// mousePress decides what the drag after it does (see gesture).
func (m *Model) mousePress(msg tea.MouseClickMsg) tea.Cmd {
	mouse := msg.Mouse()
	p := cellUnder(mouse)
	if m.clickedAway(p) {
		return nil
	}
	m.left = m.trip
	m.endTrip()
	m.goOn()
	_, bar := m.statusBar(m.width) // as clicked, before its message goes
	m.info, m.alert = "", nil
	m.dropSelection()
	m.cancelGesture()
	if !m.pressOnOverlay(p) {
		return nil
	}
	if p.Y == m.statusBarRow() {
		return m.statusBarClick(p, bar, mouse.Button)
	}
	if p.X < m.sessionX {
		if p.X < sidebarWidth {
			return m.sidebarClick(p, mouse.Button)
		}
		return nil
	}
	t, ok := m.targetAt(p.X, p.Y)
	if !ok {
		return nil
	}
	id := t.window.ID
	// A plain click opens a link on release, in case it turns into a drag.
	// Ctrl+click opens it at once and wins over a program that wants the
	// mouse, so links work in full-screen programs too.
	if t.part == partContent && !m.arranging() && mouse.Button == tea.MouseLeft && mouse.Mod.Contains(tea.ModCtrl) {
		if link, ok := m.linkAt(t.window, p); ok {
			m.keys.Reset()
			return m.followLink(link)
		}
	}
	if t.part == partContent && m.wantsMouse(t.window) {
		m.focus(id)
		c := &capture{of: m.refTo(t.window), content: t.window.Content, button: mouseButtons[mouse.Button]}
		m.begin(c)
		m.forward(c, domain.MousePress, mouse)
		return nil
	}
	if mouse.Button != tea.MouseLeft {
		return nil
	}
	m.focus(id)

	// Moving and resizing need arrange mode or ctrl, so a plain click never
	// moves anything by accident.
	arranging := m.arranging() || mouse.Mod.Contains(tea.ModCtrl)
	switch t.part {
	case partContent:
		if !m.arranging() {
			s := m.startSelection(t.window, p)
			// The click that brings a window forward does only that, since
			// you may not have read what is under it.
			if m.copiesIn(t.window) {
				m.clickInCopyMode(t.window, p)
			} else if link, ok := m.linkAt(t.window, p); ok && t.window.Focused {
				s.link = &link
			}
			m.begin(s)
		}
	case partClose:
		m.backend.Apply(domain.CloseWindow{Session: m.snap.Session, ID: id})
	case partMaximize:
		m.backend.Apply(domain.ToggleMaximize{Session: m.snap.Session, ID: id})
	case partMinimize:
		m.backend.Apply(domain.MinimizeWindow{Session: m.snap.Session, ID: id})
	case partTitle:
		switch {
		case arranging:
			m.begin(m.moveDrag(t.window, p))
		case m.countClick(p) == 2:
			m.promptWindowName(t.window)
		}
	case partEdge:
		if arranging {
			m.begin(m.resizeDrag(t.window, t.edges, p))
		}
	}
	return nil
}

// focus also abandons a half-typed key sequence, such as a pressed prefix.
func (m *Model) focus(id domain.WindowID) {
	if w, ok := m.snap.FocusedWindow(); ok && w.ID != id {
		m.turnFrom(w)
	}
	m.keys.Reset()
	m.backend.Apply(domain.FocusWindow{Session: m.snap.Session, ID: id})
}

func (m Model) arranging() bool {
	return m.keys.Mode() == input.Arrange
}

func (m *Model) statusBarClick(p domain.Point, spots barSpots, button tea.MouseButton) tea.Cmd {
	x := p.X
	if button == tea.MouseLeft {
		// The first click on a number or a page can move the others, so the second
		// is for the window that the first was on.
		first := m.lastClick
		if m.countClick(p) > 1 && first.onPages {
			m.lastClick.onPages = true
			if w, ok := m.windowOf(first.window); ok && m.lastClick.count == 2 {
				m.promptWindowName(w)
			}
			return nil
		}
	}
	if button == tea.MouseLeft && spots.toggle.has(x) {
		if m.copyMode != nil {
			m.leaveCopyMode(false)
			return nil
		}
		m.keys.ToggleArrange()
		return nil
	}
	if button == tea.MouseLeft && spots.agents.has(x) {
		m.keys.Reset()
		return m.openAgentList()
	}
	if button == tea.MouseLeft && spots.missed.has(x) {
		m.keys.Reset()
		return m.openPast()
	}
	if button == tea.MouseLeft && spots.answer.has(x) {
		m.keys.Reset()
		return m.openAnswerSheet()
	}
	if button == tea.MouseLeft && spots.badge.has(x) {
		m.keys.Reset()
		m.openOverlay(newSwitcher(m.sessions))
		return nil
	}
	if button == tea.MouseLeft && spots.machine.has(x) && m.machines != nil {
		m.keys.Reset()
		m.openMachineList()
		return nil
	}
	for _, tab := range spots.tabs {
		if !tab.has(x) {
			continue
		}
		switch button {
		case tea.MouseLeft:
			m.lastClick.onPages = true
			if !tab.several {
				m.lastClick.window = m.refTo(tab.window)
			}
			m.focus(tab.window.ID)
		case tea.MouseMiddle:
			if !tab.several {
				m.backend.Apply(domain.CloseWindow{Session: m.snap.Session, ID: tab.window.ID})
			}
		}
		return nil
	}
	for _, page := range spots.pages {
		if button == tea.MouseLeft && page.has(x) {
			m.lastClick.onPages = true
			m.keys.Reset()
			m.apply(domain.CyclePage{Delta: m.pageDelta(page.page)})
			return nil
		}
	}
	return nil
}

func (m Model) wantsMouse(w domain.WindowView) bool {
	if m.arranging() || m.copiesIn(w) {
		return false
	}
	st, ok := m.backend.State(w.Pane)
	return ok && st.Mouse != domain.MouseReportOff
}

// forward clamps the position to the window's content.
func (m *Model) forward(c *capture, action domain.MouseAction, mouse tea.Mouse) {
	r := c.content
	m.backend.Apply(domain.SendMouse{Session: c.of.session, Window: c.of.id, Event: domain.MouseEvent{
		Action: action,
		Button: c.button,
		X:      min(max(mouse.X-r.X, 0), max(r.W-1, 0)),
		Y:      min(max(mouse.Y-r.Y, 0), max(r.H-1, 0)),
		Mod:    toDomainMod(mouse.Mod),
	}})
}
