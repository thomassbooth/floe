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
	// Grid returns a screenful of a pane from line top on, or from as near to it
	// as there is, which for domain.Live is the screen itself. While the machine is
	// slow it can be another part of the pane: Grid.Top says which.
	Grid(id domain.PaneID, top int) (domain.Grid, bool)
	// State is as of the screen that Grid returns.
	State(id domain.PaneID) (domain.PaneState, bool)
	// Text returns a channel for a pane's text from one place to another, both
	// included, or with lines all of the rows they are on. The rows end where
	// their text does. Lines no longer kept are left out.
	Text(id domain.PaneID, from, to domain.Place, lines bool) <-chan domain.History
	// Search returns a channel for where query is on a pane's lines, or of a
	// full-screen program on its screen, oldest first. Case is ignored unless
	// query has a capital. A search still under way when the next one starts ends
	// with domain.ErrSearchReplaced.
	Search(id domain.PaneID, query string) <-chan domain.History
}

type (
	eventMsg struct {
		from  Backend
		event domain.Event
	}
	eventsClosedMsg struct{ from Backend }
	changedMsg      struct{ from Backend }
)

// Model is the Bubble Tea model for the multiplexer.
type Model struct {
	// view is the machine on the screen.
	*view
	machineState
	keys    *input.Machine
	prefs   Preferences
	theme   theme.Theme
	animate bool
	anim    *animation
	dim     bool
	// openLink is nil where links cannot be opened.
	openLink func(url string) error
	// ownAddress is nil where there is none to tell; address is what it said
	// when the prefix key was last pressed.
	ownAddress func() string
	address    string
	// themeChosen is set once a theme was picked, now or in an earlier run,
	// so the terminal's background no longer decides it.
	themeChosen bool
	// groundDark is of the terminal's background, once it has told.
	groundKnown, groundDark bool
	savedTheme              string
	customThemes            []theme.Theme
	// source is nil when the config files are read only at startup.
	source       ConfigSource
	configNotice string

	now       func() time.Time
	clipboard copying
	// canvas is painted on again for each frame, as a new one costs a lot.
	canvas *lipgloss.Canvas
	// joints is of that canvas, and as short-lived.
	joints *joints
	frame  string
	cursor *tea.Cursor
	pacing

	width, height int
	// early is what the user typed before Bubble Tea told the terminal's size,
	// if it has not: until the server knows that, it has no window to type into.
	early []tea.Msg
	sized bool
	// sidebar is whether this client wants the sidebar, sidebarSetting
	// what floe.conf last said, and sidebarDue when its ages next need
	// redrawing.
	sidebar, sidebarSetting bool
	sidebarDue              time.Time

	notice string

	overlay overlay
	// gesture is nil unless a mouse button is down on something that
	// follows it.
	gesture   gesture
	selection *selection
	// copyMode is nil unless the keyboard moves over a window's text.
	copyMode *copyMode
	// turnedFrom is the pane that no longer has the keys, though the layout
	// that says so is yet to come, or 0.
	turnedFrom domain.PaneID
	// lastClick spots double and triple clicks.
	lastClick click
	info      string
	alert     *agentAlert
	// missed is how agents ended up while the user was away, as of missedAt, and
	// missedLook finds out. turnedAt is when they last left another machine.
	missed             agentCounts
	missedAt, turnedAt time.Time
	missedLook         *pastLook
	notify             bool

	// Err is set when the client was detached because of a failure.
	Err error
	// DetachedFrom names the session the user detached from; empty unless
	// they did. DetachedOn names the machine it is on, if that has a name.
	DetachedFrom, DetachedOn string
}

// Options are the client's choices.
type Options struct {
	// Machine is the one that backend is on.
	Machine Machine
	// Machines are the others; nil has no list of them.
	Machines Machines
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
	// OwnAddress is the IP address of the machine the client is on, or "" if
	// it is on no network. It must not block.
	OwnAddress func() string
}

// New returns a model that drives backend.
func New(backend Backend, o Options) Model {
	home := newView("", backend, o.Machine)
	home.link = backend
	m := Model{
		view:         home,
		machineState: machineState{machines: o.Machines, views: map[string]*view{"": home}},
		prefs:        o.Prefs,
		source:       o.Source,
		openLink:     o.OpenLink,
		ownAddress:   o.OwnAddress,
		notice:       o.Config.Notice,
		configNotice: o.Config.Notice,
		theme:        theme.MustLookup(theme.Default),
		now:          time.Now,
		canvas:       lipgloss.NewCanvas(0, 0),
		joints:       &joints{},
		pacing:       newPacing(),
	}
	m.useConfig(o.Config)
	if m.machines != nil {
		// Init has them connect; until then only a problem matters.
		if m.list.Problem = m.machines.List().Problem; m.list.Problem != "" && m.notice == "" {
			m.notice = m.list.Problem
		}
	}
	return m
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{watch(m.backend), waitChanged(m.backend), tea.RequestBackgroundColor}
	if m.source != nil {
		cmds = append(cmds, m.waitConfig)
	}
	if m.machines != nil {
		cmds = append(cmds, func() tea.Msg { return machinesChangedMsg{} })
	}
	return tea.Batch(cmds...)
}

// Update implements tea.Model. The screen is drawn here at most once a frame
// rather than in View, which Bubble Tea calls after every message: drawing
// for each drag message fell ever further behind the mouse.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case eventMsg:
		if v := m.viewOf(msg.from); v != nil && v != m.view && m.changesNothing(v, msg.from, msg.event) {
			cmd := m.takeEvent(msg)
			return m, cmd
		}
	case frameMsg:
		cmd := m.frameDue()
		return m, cmd
	case echoMsg:
		cmd := m.echoDue()
		return m, cmd
	case handedOverMsg:
		msg.by.handedOver(m.now(), msg.page)
		return m, nil
	}
	m, cmd := m.update(msg)
	m.endSearch()
	cmd = tea.Batch(append(m.later, cmd, m.tickSidebar(), m.redraw())...)
	m.later = nil
	return m, cmd
}

func (m Model) update(msg tea.Msg) (Model, tea.Cmd) {
	if !m.sized {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg:
			m.early = append(m.early, msg)
			return m, nil
		}
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.dropUnseenOverlay()
		m.dropStaleCopyMode()
		moved, wait := m.placeSession()
		if !moved {
			m.sendArea()
		}
		early := m.playEarly()
		return m, tea.Batch(wait, early)

	case tea.BackgroundColorMsg:
		m.groundKnown, m.groundDark = true, msg.IsDark()
		// Until a theme is picked, match the terminal: light themes for
		// light backgrounds.
		if !m.themeChosen && !msg.IsDark() {
			m.theme = theme.MustLookup(theme.DefaultLight)
		}

	case tea.FocusMsg:
		m.blurred = false
		m.tellFocus()

	case tea.BlurMsg:
		m.blurred = true
		m.tellFocus()

	case agentListTickMsg:
		return m, m.agentListTicked()

	case sidebarTickMsg:
		m.sidebarTicked(msg)

	case placeTimeoutMsg:
		m.placeTimedOut(msg)

	case tripAnswerMsg:
		cmd := m.tripAnswered(msg)
		return m, cmd

	case tripTimeMsg:
		m.tripTimed(msg)

	case deliveredMsg:
		m.delivered(msg)

	case tea.KeyPressMsg:
		if m.trip != nil {
			m.trip.held = append(m.trip.held, msg)
			return m, nil
		}
		m.left = nil
		if m.awaitsMatch(msg) {
			return m, nil
		}
		m.goOn()
		m.notice, m.info, m.alert = "", "", nil
		m.dropSelection()
		var cmd tea.Cmd
		if k, ok := toDomainKey(tea.Key(msg)); ok {
			cmd = tea.Batch(m.handleKey(k), m.followSearch())
		}
		if m.DetachedFrom != "" {
			return m, tea.Quit
		}
		return m, cmd

	case pastMsg:
		m.tookPast(msg)

	case answeredMsg:
		m.answered(msg)

	case resultMsg:
		if msg.view == m.view {
			m.takeResult(msg)
		}

	case machinesChangedMsg:
		cmd := m.machinesChanged()
		return m, tea.Batch(cmd, m.waitMachines)

	case installDoneMsg:
		cmd := m.installed(msg)
		return m, cmd

	case loginDoneMsg:
		cmd := m.loggedIn(msg)
		return m, cmd

	case suggestedMsg:
		return m, m.suggested(msg)

	case joinedMsg:
		cmd := m.joined(msg)
		return m, cmd

	case readyMsg:
		cmd := m.ready(msg)
		return m, cmd

	case tea.PasteMsg:
		m.goOn()
		switch {
		case m.trip != nil:
			m.trip.held = append(m.trip.held, msg)
		case m.overlay != nil:
			m.overlay.paste(msg.Content)
			return m, m.followSearch()
		case m.awaitsMatch(msg):
		case m.copyMode != nil:
			m.notice = "nothing pasted, as the window is in copy mode"
		default:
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
		cmd := m.takeEvent(msg)
		return m, cmd

	case eventsClosedMsg:
		if msg.from == m.home().backend {
			return m, tea.Quit
		}

	case changedMsg:
		if v := m.viewOf(msg.from); v != nil && v.backend == msg.from {
			v.listening = false
			if v == m.view {
				m.searchStale()
			}
		}

	case animTickMsg:
		return m, m.stepAnimation(msg.at)

	case configLoadedMsg:
		return m, m.configLoaded(msg)

	case searchPauseMsg:
		cmd := m.searchPaused(msg)
		return m, cmd

	case searchCameMsg:
		cmd := m.searchCame(msg)
		return m, cmd

	case searchLateMsg:
		cmd := m.searchLate(msg)
		return m, cmd

	case searchAgainMsg:
		cmd := m.searchAgain(msg)
		return m, cmd

	case copyTextMsg:
		return m, m.copyTextCame(msg)

	case copiedMsg:
		return m, m.clipboard.copied()
	}
	return m, nil
}

// playEarly does what was typed before the terminal's size was known.
func (m *Model) playEarly() tea.Cmd {
	early := m.early
	m.sized, m.early = true, nil
	var cmds []tea.Cmd
	for _, msg := range early {
		next, cmd := m.update(msg)
		*m = next
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

// event takes an event from the machine on the screen.
func (m *Model) event(ev domain.Event) tea.Cmd {
	switch ev := ev.(type) {
	case domain.LayoutChanged:
		m.turnedFrom = 0
		if m.view.link == m.backend {
			m.view.joining = joining{} // older, if it is still on its way
		}
		anim := m.setLayout(ev.Snapshot)
		m.dropStale()
		return anim
	case domain.SessionsChanged:
		if s, ok := m.overlay.(*switcher); ok {
			s.follow(m.sessions.Sessions, ev.Sessions)
		}
		m.sessions = ev
	case domain.AgentsChanged:
		m.agentsChanged(m.view, ev.Agents)
		_, wait := m.placeSession()
		return wait
	case domain.JobsChanged:
		m.jobs = ev.Jobs
	case domain.AgentNeedsYou:
		return m.notifyDesktop(m.view, ev.Agent)
	case domain.CameBack:
		return m.cameBack()
	case domain.ClipboardSet:
		return m.clipboard.copy(ev.Text)
	case domain.CommandFailed:
		m.turnedFrom = 0
		if !m.staleWindow(ev.Command) {
			m.notice = ev.Err.Error()
		}
	case domain.Detached:
		return m.parted(m.view, ev.Err, m.backend)
	}
	return nil
}

func (m *Model) handleKey(k domain.Key) tea.Cmd {
	if k.Code == domain.KeyEscape && m.cancelGesture() {
		return nil
	}
	if m.overlay != nil {
		return m.keyToOverlay(k)
	}
	res, ok := m.keys.Handle(k)
	switch m.keys.Mode() {
	case input.Prefix:
		m.lookUpAddress()
	case input.Arrange:
		m.leaveCopyMode(false)
	}
	if !ok {
		return nil
	}
	if _, next := res.Command.(domain.FocusAgent); next && m.several() {
		// With none, the server says so.
		if a, ok := m.nextAgent(); ok {
			return m.goToAgent(a)
		}
	}
	cmd := m.runAction(res.Action)
	m.apply(res.Command)
	return cmd
}

func (m *Model) apply(cmd domain.Command) {
	d := m.delivery
	// Unsent keys must not scroll a window back down either.
	if cmd == nil || d == nil && !m.backend.Connected() {
		return
	}
	if w, ok := m.snap.FocusedWindow(); ok && m.takesFocusFrom(w, cmd) {
		m.turnFrom(w)
		m.delivery = nil // the rest is for the window that gets the focus
	}
	if d != nil {
		d.send(cmd)
	} else {
		m.backend.Apply(cmd)
	}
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
	case input.ActionPast:
		return m.openPast()
	case input.ActionZoomOut:
		return m.zoomOut()
	case input.ActionAnswer:
		return m.openAnswerSheet()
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
		m.DetachedFrom, m.DetachedOn = m.snap.Name, m.machine.Name
	case input.ActionMachines:
		m.openMachineList()
	case input.ActionSidebar:
		return m.toggleSidebar()
	case input.ActionCopyAddress:
		return m.copyAddress()
	case input.ActionCopyMode:
		m.enterCopyMode()
	case input.ActionSearch, input.ActionSearchBack:
		m.openSearch(a == input.ActionSearchBack || m.copyMode == nil)
	default:
		if m.copyMode != nil {
			return m.copyKey(a)
		}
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
	of := m.refTo(w)
	p := newPrompt("rename window", w.Name, func(name string) domain.Command {
		return domain.RenameWindow{Session: of.session, ID: of.id, Name: name}
	})
	p.of = &of
	m.openOverlay(p)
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
	// Has a terminal with kitty's keyboard protocol say that alt+shift+1 is alt+!.
	v.KeyboardEnhancements.ReportAlternateKeys = true
	v.Cursor = m.cursor
	return v
}
