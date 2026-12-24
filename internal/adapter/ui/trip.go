package ui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

const (
	// tripShown is how long going to another machine takes before the status bar
	// says so, and tripLimit before it is given up.
	tripShown = 400 * time.Millisecond
	tripLimit = 5 * time.Second
)

// trip is the way to a window or session of a machine that is not on the screen.
// What is there stays until the target is ready to be drawn. Meanwhile what the
// user types is held, as they mean it for the target.
type trip struct {
	to *view
	// window is 0 for whichever has focus in the session, and session 0 for the
	// one that the machine showed last.
	session domain.SessionID
	window  domain.WindowID
	// name is what the user knows the target by.
	name string
	// accepted is set once the server says that it shows the target.
	accepted bool
	held     []tea.Msg
	info     string
}

type (
	tripAnswerMsg struct {
		trip   *trip
		result domain.Result
	}
	tripTimeMsg struct {
		trip *trip
		over bool
	}
)

func (t *trip) shownBy(s domain.Snapshot) bool {
	return t.session == 0 || s.Session == t.session && (t.window == 0 || s.Focused == t.window)
}

func (m Model) goingTo(v *view) bool { return m.trip != nil && m.trip.to == v }

func (m *Model) goToAgent(a agentAt) tea.Cmd {
	return m.goTo(a.on, a.Session, a.Window, a.Target())
}

// goTo shows a session, or a window of it, on any machine.
func (m *Model) goTo(v *view, session domain.SessionID, window domain.WindowID, name string) tea.Cmd {
	m.endTrip()
	m.stopOpening()
	var cmd domain.Command = domain.ShowWindow{Session: session, Window: window}
	if window == 0 {
		cmd = domain.SwitchSession{ID: session}
	}
	if v == m.view {
		m.apply(cmd)
		return nil
	}
	if trouble := m.troubleOf(v); trouble != "" {
		m.notice = m.nameOf(v) + ": " + trouble
		return nil
	}
	return m.travel(&trip{to: v, session: session, window: window, name: name + " on " + m.nameOf(v)}, cmd)
}

// goToMachine shows a connected machine as it was left, or the session used last
// there.
func (m *Model) goToMachine(v *view) tea.Cmd {
	if v.link == v.backend {
		last := m.lastClick
		cmd := m.show(v)
		m.lastClick, m.lastClick.away = last, true
		return cmd
	}
	session := v.layout.Name
	if !slices.ContainsFunc(v.sessions.Sessions, func(s domain.SessionInfo) bool { return s.Name == session }) {
		session = ""
	}
	return m.travel(&trip{to: v, name: m.nameOf(v)}, domain.AttachSession{Name: session})
}

// travel begins a trip to where cmd leads.
func (m *Model) travel(t *trip, cmd domain.Command) tea.Cmd {
	v := t.to
	m.trip, m.opening, m.notice = t, "", ""
	m.lastClick.away = true
	m.keys.Reset()
	v.joining = joining{}
	m.sendAreaOf(v)
	reply := v.link.Request(cmd)
	// After the command, or the window that had focus there would count as seen.
	v.link.Apply(domain.TerminalFocus{Focused: !m.blurred})
	after := func(d time.Duration, over bool) tea.Cmd {
		return tea.Tick(d, func(time.Time) tea.Msg { return tripTimeMsg{trip: t, over: over} })
	}
	return tea.Batch(
		func() tea.Msg { return tripAnswerMsg{trip: t, result: <-reply} },
		after(tripShown, false), after(tripLimit, true),
	)
}

// sendAreaOf has a machine lay its windows out as they will be shown here.
func (m Model) sendAreaOf(v *view) {
	m.view = v // m is a copy
	v.areaX = m.sidebarColumn()
	v.link.Apply(domain.SetArea{Size: m.areaSize()})
}

func (m *Model) tripAnswered(msg tripAnswerMsg) tea.Cmd {
	t := msg.trip
	if t != m.trip {
		return nil
	}
	if msg.result.Err != nil {
		if t.to.link != nil && t.to.link.Connected() {
			why := t.name + " is gone"
			if t.session == 0 {
				why = t.name + ": " + msg.result.Err.Error()
			}
			m.failTrip(why)
		} else {
			m.failTrip(m.nameOf(t.to) + " does not answer")
		}
		return nil
	}
	t.accepted = true
	// Without a change there, no layout comes.
	if v := t.to; v.backend == v.link && v.incoming == nil && t.shownBy(v.layout) {
		return v.arrived(v.layout)
	}
	return m.finishTrip()
}

func (m *Model) tripTimed(msg tripTimeMsg) {
	t := msg.trip
	switch {
	case t != m.trip:
	case msg.over:
		m.failTrip(m.nameOf(t.to) + " does not answer")
	default:
		t.info = "going to " + t.name
		m.info = t.info
	}
}

// finishTrip shows the target if all of it is here.
func (m *Model) finishTrip() tea.Cmd {
	t := m.trip
	v := t.to
	if !t.accepted || v.incoming == nil || v.fetching || !t.shownBy(*v.incoming) {
		return nil
	}
	m.clearTripInfo()
	m.trip = nil
	m.adopt(v)
	last := m.lastClick
	cmds := []tea.Cmd{m.show(v)}
	m.lastClick = last
	for _, msg := range t.held {
		next, cmd := m.update(msg)
		*m = next
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

func (m *Model) clearTripInfo() {
	if m.trip.info != "" && m.info == m.trip.info {
		m.info = ""
	}
}

// endTrip leaves the user where they are.
func (m *Model) endTrip() {
	if m.trip == nil {
		return
	}
	m.clearTripInfo()
	v := m.trip.to
	m.trip = nil
	m.lastClick.away = false
	if v.incoming != nil && !v.fetching {
		m.adopt(v)
	}
	m.tellAside(v.link)
}

func (m *Model) failTrip(why string) {
	if len(m.trip.held) > 0 {
		why += ", and what you typed was dropped"
	}
	m.endTrip()
	m.notice = why
}
