// Package ui is the Bubble Tea client: it turns terminal input into domain
// commands and draws the session's snapshots.
package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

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
	// Changed signals when a screen, or what Connected says, has changed.
	Changed() <-chan struct{}
	// Connected is false while the server's machine does not answer. The last
	// screens then stay, and nothing the user does reaches it.
	Connected() bool
	Grid(id domain.PaneID, scroll int) (domain.Grid, bool)
	State(id domain.PaneID) (domain.PaneState, bool)
}

type (
	eventMsg        struct{ event domain.Event }
	eventsClosedMsg struct{}
	changedMsg      struct{}
)

// Model is the Bubble Tea model for the multiplexer.
type Model struct {
	backend Backend
	machine Machine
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

	now func() time.Time
	// canvas is painted on again for each frame, as a new one costs a lot.
	canvas *lipgloss.Canvas
	frame  string
	cursor *tea.Cursor
	pacing

	width, height int
	placement
	// sidebar is whether this client wants the sidebar, sidebarSetting
	// what floe.conf last said, and sidebarDue when its ages next need
	// redrawing.
	sidebar, sidebarSetting bool
	sidebarDue              time.Time

	sessions domain.SessionsChanged
	notice   string

	overlay overlay
	// gesture is nil unless a mouse button is down on something that
	// follows it.
	gesture   gesture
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
	Machine Machine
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
		machine:      o.Machine,
		prefs:        o.Prefs,
		source:       o.Source,
		openLink:     o.OpenLink,
		notice:       o.Config.Notice,
		configNotice: o.Config.Notice,
		theme:        theme.MustLookup(theme.Default),
		scroll:       make(map[domain.PaneID]int),
		seen:         make(map[domain.PaneID]int),
		now:          time.Now,
		canvas:       lipgloss.NewCanvas(0, 0),
		pacing:       newPacing(),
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
	switch msg.(type) {
	case frameMsg:
		cmd := m.frameDue()
		return m, cmd
	case echoMsg:
		cmd := m.echoDue()
		return m, cmd
	}
	m, cmd := m.update(msg)
	cmd = tea.Batch(cmd, m.tickSidebar(), m.redraw())
	return m, cmd
}

func (m Model) update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.dropUnseenOverlay()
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
		m.dropSelection()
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
		if m.overlay != nil {
			m.overlay.paste(msg.Content)
		} else {
			m.apply(domain.Paste{Text: msg.Content})
		}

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
		m.listening = false

	case animTickMsg:
		return m, m.stepAnimation(msg.at)

	case configLoadedMsg:
		return m, m.configLoaded(msg)
	}
	return m, nil
}

func (m *Model) handleKey(k domain.Key) tea.Cmd {
	if k.Code == domain.KeyEscape && m.cancelGesture() {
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
	// Unsent keys must not scroll a window back down either.
	if cmd == nil || !m.backend.Connected() {
		return
	}
	m.backend.Apply(cmd)
	m.unscrollOnInput(cmd)
	switch cmd.(type) {
	case domain.SendKey, domain.Paste:
		m.typed = true
	}
}

// runAction does what a binding asks of the client itself.
func (m *Model) runAction(a input.Action) tea.Cmd {
	switch a {
	case input.ActionAgents:
		return m.openAgentList()
	case input.ActionThemePicker:
		m.openOverlay(newThemePicker(m.themes(), m.theme))
	case input.ActionSessionSwitcher:
		m.openOverlay(newSwitcher(m.sessions))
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
	m.openOverlay(newPrompt("rename session", name, func(name string) domain.Command {
		return domain.RenameSession{ID: id, Name: name}
	}))
}

// promptWindowName starts from the window's name, not its title, so enter on
// an unnamed window does not freeze the title as a name.
func (m *Model) promptWindowName(w domain.WindowView) {
	id := w.ID
	m.openOverlay(newPrompt("rename window", w.Name, func(name string) domain.Command {
		return domain.RenameWindow{ID: id, Name: name}
	}))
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
	if m.machine.Name != "" {
		v.WindowTitle += " " + m.machine.Name
	}
	// Lets an agent notify the desktop even about the window on screen
	// while the terminal is in the background.
	v.ReportFocus = true
	v.Cursor = m.cursor
	return v
}
