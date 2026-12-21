// Package ui is the Bubble Tea client. It translates terminal input into
// domain commands and draws the session's snapshots. It is the only package
// that depends on Bubble Tea.
package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/theme"
)

// DefaultFPS is how many times a second, at most, the screen is drawn
// unless the options say otherwise.
const DefaultFPS = 60

// statusBarHeight is the number of rows below the windows.
const statusBarHeight = 1

// Backend is what the UI needs from a session.
type Backend interface {
	// Apply sends a command without waiting. A failure comes back as a
	// CommandFailed event.
	Apply(domain.Command)
	// Request sends a command in order with those applied, and its result
	// comes back on the channel instead of as an event.
	Request(domain.Command) <-chan domain.Result
	Events() <-chan domain.Event
	Changed() <-chan struct{}
	Grid(id domain.PaneID, scroll int) (domain.Grid, bool)
	State(id domain.PaneID) (domain.PaneState, bool)
}

type (
	eventMsg        struct{ event domain.Event }
	eventsClosedMsg struct{}
	changedMsg      struct{}
	rearmChangedMsg struct{}
	// frameMsg says a frame has passed since the screen was last drawn.
	frameMsg struct{}
)

// Model is the Bubble Tea model for the multiplexer.
type Model struct {
	backend Backend
	keys    *input.Machine
	prefs   Preferences
	theme   theme.Theme
	// animate moves windows smoothly into a new layout, and anim is the
	// move under way, if any.
	animate bool
	anim    *animation
	// dim draws the text of windows without focus faintly.
	dim bool
	// openLink opens a link on the desktop; nil where there is no way to.
	openLink func(url string) error
	// themeChosen is set once a theme was picked, now or in an earlier run,
	// so the terminal's background no longer decides it. savedTheme is the
	// name last read from or saved to the preferences.
	themeChosen bool
	savedTheme  string
	// customThemes are the user's own themes, from the config files.
	customThemes []theme.Theme
	// source reads the config files again when they change; nil when they
	// are read only at startup. configNotice is the problem with them
	// last reported, if any.
	source       ConfigSource
	configNotice string

	// frameInterval is how often, at most, the screen is drawn, pane output
	// is checked for and an animation moves on.
	frameInterval time.Duration
	// now tells the time, for spacing out drawing; tests stop the clock.
	now func() time.Time
	// frame is the screen as last drawn, with its cursor, and drawnAt
	// when. framePending is set while drawing waits for the next frame.
	frame        string
	cursor       *tea.Cursor
	drawnAt      time.Time
	framePending bool

	width, height int
	// layout is the session as the server last sent it, in the
	// coordinates of the area it was given, and snap the same moved to
	// where it is drawn: right of the sidebar, starting at column
	// sessionX. Everything that works in screen cells uses snap.
	layout   domain.Snapshot
	snap     domain.Snapshot
	sessionX int
	// areaX is where the area the server was last told about starts.
	// placing is set while the screen waits for the server to lay the
	// windows out in it, and placings counts those waits, so that a
	// timeout knows whether it is about the latest.
	areaX    int
	placing  bool
	placings int
	// sidebar is whether this client wants the sidebar, which its key
	// turns on and off, and sidebarSetting what floe.conf last said.
	// sidebarDue is when the ages in it next need redrawing, if a tick
	// is waiting for then.
	sidebar, sidebarSetting bool
	sidebarDue              time.Time

	sessions domain.SessionsChanged
	notice   string

	// overlay takes the keyboard while it is open; nil when none is.
	overlay overlay
	// drag is the window move or resize in progress, if any.
	drag *drag
	// capture is the window whose program gets the mouse until the button
	// that was pressed in it is let go.
	capture *capture
	// selection is the highlighted text, if any, and lastClick the click
	// before, for spotting double and triple clicks.
	selection *selection
	lastClick click
	// info is a passing message for the status bar, like "copied".
	info string
	// agents lists the coding agents in every session, as the server last
	// said. agentsKnown is set once the client knows how things stood
	// when it connected: the server sends the agents first of all, even
	// when there are none. alert is a passing message
	// about one that started waiting for someone.
	agents      []domain.WindowInfo
	agentsKnown bool
	alert       *agentAlert
	// notify sends desktop notifications through the terminal when an
	// agent wants someone.
	notify bool
	// scroll is how many lines each pane is scrolled up into its history,
	// and seen how long that history was when last checked, so new output
	// can be kept from moving a scrolled view.
	scroll map[domain.PaneID]int
	seen   map[domain.PaneID]int

	// Err is set when the client was detached because of a failure.
	Err error
	// DetachedFrom names the session that was showing when the user
	// detached; empty unless they did.
	DetachedFrom string
}

// Options are the client's choices.
type Options struct {
	// Config is what the config files said at startup. Its notice shows
	// in the status bar until the first key.
	Config Config
	// Source reads them again when they change, or on request; nil reads
	// them only at startup.
	Source ConfigSource
	// Prefs keeps the theme; nil remembers nothing.
	Prefs Preferences
	// OpenLink opens a link on the desktop. Nil means links cannot be opened
	// from here, and following one copies it instead.
	OpenLink func(url string) error
}

// New returns a model that drives backend.
func New(backend Backend, o Options) Model {
	m := Model{
		backend:      backend,
		prefs:        o.Prefs,
		source:       o.Source,
		openLink:     o.OpenLink,
		notice:       o.Config.Notice,
		configNotice: o.Config.Notice,
		theme:        theme.MustLookup(theme.Default),
		scroll:       make(map[domain.PaneID]int),
		seen:         make(map[domain.PaneID]int),
		now:          time.Now,
	}
	m.useConfig(o.Config)
	return m
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.waitEvent, m.waitChanged, tea.RequestBackgroundColor}
	if m.source != nil {
		cmds = append(cmds, m.waitConfig)
	}
	return tea.Batch(cmds...)
}

// Update implements tea.Model. Bubble Tea asks for the view after every
// message but writes to the terminal at most once a frame, so the screen is
// drawn here, at most once a frame, rather than in View. A drag sends
// messages faster than that, and drawing for each one fell ever further
// behind the mouse on a large screen.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(frameMsg); ok {
		m.framePending = false
		m.draw()
		return m, nil
	}
	m, cmd := m.update(msg)
	return m, tea.Batch(cmd, m.tickSidebar(), m.redraw())
}

// redraw draws the screen now if a frame has passed since it was last
// drawn, or else asks to once one has.
func (m *Model) redraw() tea.Cmd {
	if m.framePending {
		return nil
	}
	if wait := m.frameInterval - m.now().Sub(m.drawnAt); wait > 0 {
		m.framePending = true
		return tea.Tick(wait, func(time.Time) tea.Msg { return frameMsg{} })
	}
	m.draw()
	return nil
}

func (m *Model) draw() {
	m.frame, m.cursor = m.render()
	m.drawnAt = m.now()
}

func (m Model) update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		moved, wait := m.placeSession()
		if !moved {
			m.sendArea()
		}
		return m, wait

	case tea.BackgroundColorMsg:
		// Until a theme is picked, match the terminal: light themes for
		// light backgrounds.
		if !m.themeChosen && !msg.IsDark() {
			m.theme = theme.MustLookup(theme.DefaultLight)
		}

	case tea.FocusMsg:
		m.backend.Apply(domain.TerminalFocus{Focused: true})

	case tea.BlurMsg:
		m.backend.Apply(domain.TerminalFocus{Focused: false})

	case agentListTickMsg:
		return m, m.agentListTicked()

	case sidebarTickMsg:
		m.sidebarTicked(msg)

	case placeTimeoutMsg:
		m.placeTimedOut(msg)

	case tea.KeyPressMsg:
		m.notice, m.info, m.alert = "", "", nil
		m.selection = nil
		var cmd tea.Cmd
		if k, ok := toDomainKey(tea.Key(msg)); ok {
			cmd = m.handleKey(k)
		}
		if m.DetachedFrom != "" {
			return m, tea.Quit
		}
		return m, cmd

	case resultMsg:
		m.takeResult(msg)

	case tea.PasteMsg:
		m.backend.Apply(domain.Paste{Text: msg.Content})

	case tea.MouseClickMsg:
		cmd := m.mousePress(msg)
		return m, cmd

	case linkOpenedMsg:
		cmd := m.linkOpened(msg)
		return m, cmd

	case tea.MouseMotionMsg:
		m.mouseMotion(msg)

	case tea.MouseReleaseMsg:
		return m, m.mouseRelease(msg)

	case tea.MouseWheelMsg:
		m.mouseWheel(msg)

	case eventMsg:
		switch ev := msg.event.(type) {
		case domain.LayoutChanged:
			anim := m.setLayout(ev.Snapshot)
			m.dropStaleSelection()
			return m, tea.Batch(m.waitEvent, anim)
		case domain.SessionsChanged:
			m.sessions = ev
		case domain.AgentsChanged:
			m.agentsChanged(ev.Agents)
		case domain.AgentNeedsYou:
			return m, tea.Batch(m.waitEvent, m.notifyDesktop(ev.Agent))
		case domain.ClipboardSet:
			return m, tea.Batch(m.waitEvent, tea.SetClipboard(ev.Text))
		case domain.CommandFailed:
			m.notice = ev.Err.Error()
		case domain.Detached:
			m.Err = ev.Err
			return m, tea.Quit
		}
		return m, m.waitEvent

	case eventsClosedMsg:
		return m, tea.Quit

	case changedMsg:
		m.holdScrolledViews()
		// Redraw now, then wait a frame before listening again so a busy
		// pane cannot redraw more than once per frame.
		return m, tea.Tick(m.frameInterval, func(time.Time) tea.Msg { return rearmChangedMsg{} })

	case rearmChangedMsg:
		return m, m.waitChanged

	case animTickMsg:
		return m, m.stepAnimation(msg.at)

	case configLoadedMsg:
		return m, m.configLoaded(msg)
	}
	return m, nil
}

// handleKey routes a key to the open overlay, or else to the key machine.
func (m *Model) handleKey(k domain.Key) tea.Cmd {
	if m.overlay != nil {
		return m.keyToOverlay(k)
	}
	res, ok := m.keys.Handle(k)
	if !ok {
		return nil
	}
	cmd := m.runAction(res.Action)
	m.apply(res.Command)
	return cmd
}

// apply sends a command, if there is one, without waiting for it.
func (m *Model) apply(cmd domain.Command) {
	if cmd == nil {
		return
	}
	m.backend.Apply(cmd)
	m.unscrollOnInput(cmd)
}

// runAction does what a binding asks of the client itself. It returns any
// work to be done outside the model.
func (m *Model) runAction(a input.Action) tea.Cmd {
	switch a {
	case input.ActionAgents:
		return m.openAgentList()
	case input.ActionThemePicker:
		m.overlay = newThemePicker(m.themes(), m.theme)
	case input.ActionSessionSwitcher:
		m.overlay = newSwitcher(m.sessions)
	case input.ActionRenameSession:
		m.overlay = newPrompt("rename session", m.snap.Name, func(name string) domain.Command {
			return domain.RenameSession{Name: name}
		})
	case input.ActionRenameWindow:
		if w, ok := m.snap.FocusedWindow(); ok {
			m.promptWindowName(w)
		}
	case input.ActionDetach:
		m.DetachedFrom = m.snap.Name
	case input.ActionSidebar:
		return m.toggleSidebar()
	}
	return nil
}

// promptWindowName asks for a new name for a window. The prompt starts with
// the name it has now, not its title, so that enter on an unnamed window does
// not freeze the title as a name.
func (m *Model) promptWindowName(w domain.WindowView) {
	id := w.ID
	m.overlay = newPrompt("rename window", w.Name, func(name string) domain.Command {
		return domain.RenameWindow{ID: id, Name: name}
	})
}

// keepTheme switches to t for good, remembering it for the next run.
func (m *Model) keepTheme(t theme.Theme) {
	m.theme = t
	m.themeChosen = true
	m.savedTheme = t.Name
	if m.prefs != nil {
		if err := m.prefs.SetTheme(t.Name); err != nil {
			m.notice = err.Error()
		}
	}
}

// statusBarRow is the screen row the status bar is drawn on.
func (m Model) statusBarRow() int {
	return m.height - statusBarHeight
}

func (m Model) waitEvent() tea.Msg {
	ev, ok := <-m.backend.Events()
	if !ok {
		return eventsClosedMsg{}
	}
	return eventMsg{event: ev}
}

func (m Model) waitChanged() tea.Msg {
	<-m.backend.Changed()
	return changedMsg{}
}

// View implements tea.Model.
func (m Model) View() tea.View {
	v := tea.NewView(m.frame)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "floe"
	// Knowing when the terminal is in the background lets an agent that
	// needs someone notify the desktop even about the window on screen.
	v.ReportFocus = true
	v.Cursor = m.cursor
	return v
}
