package ui

import (
	"errors"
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

	typedDropped = ", and what you typed was dropped"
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
	// heard is set once a layout of the session came on the way, and gone once
	// one came without the window, or a list of sessions without the session.
	heard, gone bool
	held        []tea.Msg
	info        string
}

// delivery is what was typed on the way, on its way on to the target. It names
// the window, as another can have the focus there by now, and the session.
type delivery struct {
	trip    *trip
	session domain.SessionID
	replies []<-chan domain.Result
	// typed has the replies to what the user typed.
	typed []<-chan domain.Result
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
	// deliveredMsg says what came of a delivery.
	deliveredMsg struct {
		trip *trip
		err  error
		// typed is set if some of what was typed did not arrive.
		typed bool
	}
)

func (t *trip) leadsTo(s domain.Snapshot) bool { return t.session == 0 || s.Session == t.session }

func (t *trip) sameAs(o *trip) bool {
	return t.to == o.to && t.session == o.session && t.window == o.window
}

// hears takes note of what the machine tells on the way.
func (t *trip) hears(ev domain.Event) {
	switch ev := ev.(type) {
	case domain.LayoutChanged:
		if !t.leadsTo(ev.Snapshot) {
			return
		}
		t.heard = true
		if t.window != 0 && !slices.ContainsFunc(ev.Snapshot.Windows, func(w domain.WindowView) bool { return w.ID == t.window }) {
			t.gone = true
		}
	case domain.SessionsChanged:
		if t.session != 0 && !slices.ContainsFunc(ev.Sessions, func(s domain.SessionInfo) bool { return s.ID == t.session }) {
			t.gone = true
		}
	}
}

// endsAt reports whether the trip can end at s, the newest layout here. Another
// window may have the focus only in one that came on the way: in an older one it
// had it before the server showed the target, so a newer one is still to come.
func (t *trip) endsAt(s domain.Snapshot) bool {
	switch {
	case t.session == 0:
		return t.heard
	case !t.leadsTo(s):
		return false
	}
	return t.window == 0 || s.Focused == t.window || t.heard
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
	if m.left != nil && m.left.sameAs(t) {
		t.held = m.left.held
	}
	m.left = nil
	// The server sends no other layout if nothing changes there.
	v.joining = joining{incoming: v.incoming, fetching: v.fetching}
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
		m.failTrip(m.whyRefused(t, msg.result.Err))
		return nil
	}
	t.accepted = true
	// Without a change there, no layout comes.
	if v := t.to; v.backend == v.link && v.incoming == nil && !t.gone && t.endsAt(v.layout) {
		return v.arrived(v.layout)
	}
	return m.finishTrip()
}

func (m Model) whyRefused(t *trip, err error) string {
	switch {
	case t.to.link == nil || !t.to.link.Connected():
		return m.nameOf(t.to) + " does not answer"
	case t.session == 0:
		return t.name + ": " + err.Error()
	}
	return t.name + " is gone"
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

// finishTrip shows the target if all of it is here, or says that it is gone.
func (m *Model) finishTrip() tea.Cmd {
	t := m.trip
	v := t.to
	switch {
	case !t.accepted:
		return nil
	case t.gone:
		m.failTrip(t.name + " is gone")
		return nil
	case v.incoming == nil || v.fetching || !t.endsAt(*v.incoming):
		return nil
	}
	m.clearTripInfo()
	m.trip = nil
	next := *v.incoming
	d := &delivery{trip: t, session: next.Session}
	if t.window != 0 && next.Focused != t.window {
		// Someone turned to another window there after the user went to this one.
		// First of all, or that one would count as seen.
		d.replies = append(d.replies, v.link.Request(domain.ShowWindow{Session: t.session, Window: t.window}))
		// What the user types is for their window from here on.
		next = next.WithFocus(t.window)
		v.incoming = &next
	}
	var cmds []tea.Cmd
	if v == m.view { // it came on the screen otherwise, as the machine before ended
		v.joining = joining{}
		cmds = append(cmds, m.event(domain.LayoutChanged{Snapshot: next}))
	} else {
		m.adopt(v)
		last := m.lastClick
		cmds = append(cmds, m.show(v))
		m.lastClick = last
	}
	m.delivery = d
	for _, msg := range t.held {
		next, cmd := m.update(msg)
		*m = next
		cmds = append(cmds, cmd)
	}
	m.delivery = nil
	return tea.Batch(append(cmds, d.wait())...)
}

// send has a command that was typed on a trip be for where the trip went, and
// not for what has the focus by the time that it arrives.
func (d *delivery) send(cmd domain.Command) {
	link := d.trip.to.link
	if kill, ok := cmd.(domain.KillSession); ok && kill.ID == 0 {
		cmd = domain.KillSession{ID: d.session}
	}
	cmd = domain.ForWindow(cmd, d.session, d.trip.window)
	if _, _, ok := domain.WindowOf(cmd); ok {
		d.typed = append(d.typed, link.Request(cmd))
		return
	}
	link.Apply(cmd)
}

// wait returns nil with nothing to wait for.
func (d *delivery) wait() tea.Cmd {
	if len(d.replies)+len(d.typed) == 0 {
		return nil
	}
	return func() tea.Msg {
		out := deliveredMsg{trip: d.trip}
		for _, reply := range d.replies {
			if r := <-reply; r.Err != nil {
				out.err = r.Err
			}
		}
		for _, reply := range d.typed {
			if r := <-reply; r.Err != nil {
				out.err, out.typed = r.Err, true
			}
		}
		return out
	}
}

func (m *Model) delivered(msg deliveredMsg) {
	if msg.err == nil {
		return
	}
	if to := msg.trip.to.link; to != nil && to.Connected() && !errors.Is(msg.err, domain.ErrUnknownWindow) &&
		!errors.Is(msg.err, domain.ErrUnknownSession) && !errors.Is(msg.err, domain.ErrOtherSession) {
		m.notice = msg.err.Error() // of what a key does, such as a split without the room
		return
	}
	m.notice = m.whyRefused(msg.trip, msg.err)
	if msg.typed {
		m.notice += typedDropped
	}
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
		why += typedDropped
	}
	m.endTrip()
	m.notice = why
}
