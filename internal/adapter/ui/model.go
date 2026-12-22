// Package ui is the Bubble Tea client: it turns terminal input into domain
// commands and draws the session's snapshots.
package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/theme"
)

// DefaultFPS is the most times a second the screen is drawn by default.
const DefaultFPS = 60

const statusBarHeight = 1

// Backend is what the UI needs from a session.
type Backend interface {
	// Apply sends a command without waiting; a failure comes back as a
	// CommandFailed event.
	Apply(domain.Command)
	// Request sends a command in order with those applied, returning its
	// result on the channel instead of as an event.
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
	frameMsg        struct{}
)

// Model is the Bubble Tea model for the multiplexer.
type Model struct {
	backend Backend
	keys    *input.Machine
	prefs   Preferences
	theme   theme.Theme
	animate bool
	anim    *animation
	dim     bool
	// openLink is nil where links cannot be opened.
	openLink func(url string) error
	// themeChosen is set once a theme was picked, now or in an earlier run,
	// so the terminal's background no longer decides it.
	themeChosen  bool
	savedTheme   string
	customThemes []theme.Theme
	// source is nil when the config files are read only at startup.
	source       ConfigSource
	configNotice string

	// frameInterval paces drawing, checking for pane output and animation.
	frameInterval time.Duration
	now           func() time.Time
	frame         string
	cursor        *tea.Cursor
	drawnAt       time.Time
	framePending  bool

	width, height int
	// layout is the session as the server sent it, in the coordinates of
	// the area it was given, and snap the same moved right of the sidebar
	// to column sessionX. Everything in screen cells uses snap.
	layout   domain.Snapshot
	snap     domain.Snapshot
	sessionX int
	// areaX is where the area last sent to the server starts. placing is
	// set while waiting for the server to lay windows out in it, and
	// placings counts those waits so a timeout knows if it is the latest.
	areaX    int
	placing  bool
	placings int
	// sidebar is whether this client wants the sidebar, sidebarSetting
	// what floe.conf last said, and sidebarDue when its ages next need
	// redrawing.
	sidebar, sidebarSetting bool
	sidebarDue              time.Time

	sessions domain.SessionsChanged
	notice   string

	overlay overlay
	drag    *drag
	// sessionDrag is a press on a session's name in the sidebar.
	sessionDrag *sessionDrag
	// capture is the window whose program gets the mouse until the button
	// pressed in it is let go.
	capture   *capture
	selection *selection
	// lastClick spots double and triple clicks.
	lastClick click
	info      string
	// agentsKnown is set once the server's first AgentsChanged arrives,
	// which it sends on connect even when there are none.
	agents      []domain.WindowInfo
	agentsKnown bool
	alert       *agentAlert
	notify      bool
	// scroll is how far each pane is scrolled into its history, and seen
	// how long that history was, so new output does not move the view.
	scroll map[domain.PaneID]int
	seen   map[domain.PaneID]int

	// Err is set when the client was detached because of a failure.
	Err error
	// DetachedFrom names the session the user detached from; empty unless
	// they did.
	DetachedFrom string
}

// Options are the client's choices.
type Options struct {
	// Config is what the config files said at startup.
	Config Config
	// Source reads them again when they change; nil reads them only at
	// startup.
	Source ConfigSource
	// Prefs keeps the theme; nil remembers nothing.
	Prefs Preferences
	// OpenLink opens a link on the desktop. Nil makes following a link
	// copy it instead.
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

// Update implements tea.Model. The screen is drawn here at most once a frame
// rather than in View, which Bubble Tea calls after every message: drawing
// for each drag message fell ever further behind the mouse.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(frameMsg); ok {
		m.framePending = false
		m.draw()
		return m, nil
	}
	m, cmd := m.update(msg)
	return m, tea.Batch(cmd, m.tickSidebar(), m.redraw())
}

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
			if s, ok := m.overlay.(*switcher); ok {
				s.follow(m.sessions.Sessions, ev.Sessions)
			}
			m.sessions = ev
		case domain.AgentsChanged:
			m.agentsChanged(ev.Agents)
			_, wait := m.placeSession()
			return m, tea.Batch(m.waitEvent, wait)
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
		// Wait a frame before listening again so a busy pane cannot redraw
		// more than once per frame.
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

func (m *Model) handleKey(k domain.Key) tea.Cmd {
	if m.sessionDrag != nil && k.Code == domain.KeyEscape {
		m.sessionDrag = nil
		return nil
	}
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

func (m *Model) apply(cmd domain.Command) {
	if cmd == nil {
		return
	}
	m.backend.Apply(cmd)
	m.unscrollOnInput(cmd)
}

// runAction does what a binding asks of the client itself.
func (m *Model) runAction(a input.Action) tea.Cmd {
	switch a {
	case input.ActionAgents:
		return m.openAgentList()
	case input.ActionThemePicker:
		m.overlay = newThemePicker(m.themes(), m.theme)
	case input.ActionSessionSwitcher:
		m.overlay = newSwitcher(m.sessions)
	case input.ActionRenameSession:
		m.promptSessionName(m.snap.Session, m.snap.Name)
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

// promptSessionName keeps to the session it opened for, since the client may
// switch to another while the prompt is open.
func (m *Model) promptSessionName(id domain.SessionID, name string) {
	m.overlay = newPrompt("rename session", name, func(name string) domain.Command {
		return domain.RenameSession{ID: id, Name: name}
	})
}

// promptWindowName starts from the window's name, not its title, so enter on
// an unnamed window does not freeze the title as a name.
func (m *Model) promptWindowName(w domain.WindowView) {
	id := w.ID
	m.overlay = newPrompt("rename window", w.Name, func(name string) domain.Command {
		return domain.RenameWindow{ID: id, Name: name}
	})
}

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
	// Lets an agent notify the desktop even about the window on screen
	// while the terminal is in the background.
	v.ReportFocus = true
	v.Cursor = m.cursor
	return v
}
