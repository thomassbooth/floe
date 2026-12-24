package ui

import (
	"maps"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// view is one machine as this terminal shows it, or last did: its sessions and
// agents, and where the user was in them. Each machine numbers its sessions,
// windows and panes for itself, so none of this may mix. The Model shows one
// view, and events reach the others too.
type view struct {
	// id is that of the SavedMachine, or "" for the server floe started with,
	// whose end is floe's.
	id      string
	machine Machine
	// backend is where the screens shown come from and what the user does goes
	// to. After the connection is lost it still has the last screens.
	backend Backend
	// link is the newest connection, or nil without one. It becomes the
	// backend once a session of its own is there to show (see join).
	link Backend
	// gone is a connection that ended, which the list of machines can still
	// have for a moment.
	gone Backend
	joining

	placement
	sessions domain.SessionsChanged
	// agentsKnown is set once the server's first AgentsChanged arrives,
	// which it sends on connect even when there are none.
	agents      []domain.WindowInfo
	agentsKnown bool
	// scroll is how far each pane is scrolled into its history, and seen
	// how long that history was, so new output does not move the view.
	scroll map[domain.PaneID]int
	seen   map[domain.PaneID]int
	// listening is off from hearing that a pane changed until the next draw,
	// which shows whatever else changes before it. So a view that is not drawn
	// hears no more than once.
	listening bool
}

// joining is how far link is on its way to being the backend.
type joining struct {
	asked bool
	// incoming is the newest layout of the session it joined, and fetching set
	// while its screens are fetched.
	incoming *domain.Snapshot
	fetching bool
	// missing is the session that was to be shown, once it is known to be gone.
	missing string
}

func newView(id string, backend Backend, machine Machine) *view {
	return &view{
		id: id, backend: backend, machine: machine, listening: true,
		scroll: make(map[domain.PaneID]int), seen: make(map[domain.PaneID]int),
	}
}

// nowhere is the backend of a machine that was never shown.
type nowhere struct{}

func (nowhere) Apply(domain.Command)        {}
func (nowhere) Events() <-chan domain.Event { return nil }
func (nowhere) Changed() <-chan struct{}    { return nil }
func (nowhere) Connected() bool             { return false }
func (nowhere) Request(domain.Command) <-chan domain.Result {
	return make(chan domain.Result)
}
func (nowhere) Grid(domain.PaneID, int) (domain.Grid, bool) { return domain.Grid{}, false }
func (nowhere) State(domain.PaneID) (domain.PaneState, bool) {
	return domain.PaneState{}, false
}

func (m Model) home() *view { return m.views[""] }

// viewOf returns nil for a connection that no longer matters.
func (m Model) viewOf(b Backend) *view {
	for _, v := range m.views {
		if b != nil && (v.link == b || v.backend == b) {
			return v
		}
	}
	return nil
}

// show puts another machine on the screen. What the user was in the middle of
// on the one before ends, so that none of it lands on this one.
func (m *Model) show(v *view) tea.Cmd {
	if v == m.view {
		return nil
	}
	m.dropSelection()
	m.gesture, m.anim, m.alert = nil, nil, nil
	m.lastClick, m.sidebarDue, m.typed = click{}, time.Time{}, false
	m.keys.Reset()
	m.cancelOverlay()
	m.backend.Apply(domain.TerminalFocus{Focused: false})
	m.view = v
	return m.settle()
}

// settle tells the server of the machine now on the screen about it.
func (m *Model) settle() tea.Cmd {
	m.backend.Apply(domain.TerminalFocus{Focused: !m.blurred})
	moved, wait := m.placeSession()
	if !moved {
		m.sendArea()
	}
	return wait
}

// joinedMsg answers the request to show a session over link.
type joinedMsg struct {
	link    Backend
	session string
	result  domain.Result
}

// readyMsg says that the screens of the session link joined are here.
type readyMsg struct{ link Backend }

// join asks for the session that v showed last, or with none for the one used
// last there. Its layout then comes as an event.
func (m Model) join(v *view, session string) tea.Cmd {
	v.asked = true
	m.view = v // m is a copy
	v.areaX = m.sidebarColumn()
	link := v.link
	link.Apply(domain.TerminalFocus{Focused: !m.blurred})
	link.Apply(domain.SetArea{Size: m.areaSize()})
	reply := link.Request(domain.AttachSession{Name: session})
	return func() tea.Msg { return joinedMsg{link: link, session: session, result: <-reply} }
}

func (m *Model) joined(msg joinedMsg) tea.Cmd {
	v := m.viewOf(msg.link)
	if v == nil || v.link != msg.link || msg.result.Err == nil {
		return nil
	}
	if msg.session != "" && msg.link.Connected() {
		v.missing = msg.session
		return m.join(v, "")
	}
	// It is asked again once the machine answers (see machinesChanged).
	v.joining = joining{}
	if m.opening == v.id && msg.link.Connected() {
		m.opening = ""
		m.notice = v.machine.Name + ": " + msg.result.Err.Error()
	}
	return nil
}

// arrived takes a layout from a connection that is not the backend yet. The
// screens are fetched aside, as drawing would wait for each.
func (v *view) arrived(s domain.Snapshot) tea.Cmd {
	v.incoming = &s
	if v.fetching {
		return nil
	}
	v.fetching = true
	link, scroll := v.link, maps.Clone(v.scroll)
	return func() tea.Msg {
		var wg sync.WaitGroup
		for _, w := range s.Windows {
			if !w.Minimized {
				wg.Go(func() { link.Grid(w.Pane, scroll[w.Pane]) })
			}
		}
		wg.Wait()
		return readyMsg{link: link}
	}
}

// ready makes the connection the backend.
func (m *Model) ready(msg readyMsg) tea.Cmd {
	v := m.viewOf(msg.link)
	if v == nil || v.link != msg.link || v.incoming == nil {
		return nil
	}
	next, missing := *v.incoming, v.missing
	if next.Session != v.layout.Session || next.Name != v.layout.Name {
		clear(v.scroll)
		clear(v.seen)
	}
	v.backend, v.joining, v.listening = v.link, joining{}, false
	v.layout = next
	v.moveSession()
	var shown tea.Cmd
	switch {
	case v == m.view:
		// What an overlay or a drag was about may be gone from there.
		m.dropSelection()
		m.gesture, m.anim = nil, nil
		if !m.onMachines() || m.opening == v.id {
			m.cancelOverlay()
		}
		shown = m.settle()
	case m.opening == v.id:
		shown = m.show(v)
	default:
		v.backend.Apply(domain.TerminalFocus{Focused: false})
		return nil
	}
	m.opened(v)
	if missing != "" {
		m.notice = "session " + missing + " is gone from " + v.machine.Name + "; this is " + next.Name
	}
	return shown
}

// aside takes an event from a machine that is not on the screen, or that is
// about to be again. Only what tells how things are there counts: a copy, a
// failure or a notification would seem to be of the machine that is.
func (m *Model) aside(v *view, ev domain.Event, from Backend) tea.Cmd {
	switch ev := ev.(type) {
	case domain.LayoutChanged:
		if from != v.backend {
			return v.arrived(ev.Snapshot)
		}
		v.layout = ev.Snapshot
		v.moveSession()
	case domain.SessionsChanged:
		v.sessions = ev
	case domain.AgentsChanged:
		v.agents, v.agentsKnown = ev.Agents, true
	case domain.Detached:
		return m.parted(v, ev.Err, from)
	}
	return nil
}

// parted is for a connection that ended. With err it was lost, and the last
// screen stays until there is another. Without, the server there ended.
func (m *Model) parted(v *view, err error, from Backend) tea.Cmd {
	if v.id == "" {
		m.Err = err
		return tea.Quit
	}
	if v.link != from {
		return nil // there is another already
	}
	v.link, v.gone, v.joining = nil, from, joining{}
	if err != nil {
		return nil
	}
	left := newView(v.id, nowhere{}, v.machine)
	left.gone = from
	m.views[v.id] = left
	if v != m.view {
		return nil
	}
	return m.goHome("floe on " + v.machine.Name + " ended")
}

// goHome leaves a machine that has nothing left to show.
func (m *Model) goHome(why string) tea.Cmd {
	kept := m.overlay
	if m.onMachines() {
		m.overlay = nil // it is about more than the machine shown
	} else {
		kept = nil
	}
	cmd := m.show(m.home())
	if kept != nil {
		m.overlay = kept
	}
	m.notice = why
	return cmd
}
