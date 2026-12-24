package ui

import (
	"cmp"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// The sidebar lists coding agents down the left while any session has one:
// every session's, each under its session's name. The server lays the
// windows out in the room left over, and the client shifts its copy of the
// layout right by sidebarSpace (see placeSession), so everything in screen
// cells needs no other change. Only commands that carry a position back to
// the server take it off.

const (
	// sidebarSpace is what the windows give up, for the sidebar and a gap
	// that keeps their frames off it. It is even so that windows sharing an
	// even width stay equal as the sidebar comes and goes.
	sidebarSpace = 32
	sidebarGap   = 1
	sidebarWidth = sidebarSpace - sidebarGap
	// sidebarMinScreen leaves the windows at least 68 columns, enough for
	// two side by side.
	sidebarMinScreen = 100
	sidebarText      = 3
	// sidebarPadTop keeps the first heading off the edge of the screen.
	sidebarPadTop = 1
	// sidebarMinHeading is the least height at which the machine is named.
	sidebarMinHeading = 10
	// sidebarIndent is past a subagent's tree branch and marker.
	sidebarIndent = sidebarText + 4
)

const (
	treeBranch = "├"
	treeLast   = "└"
)

const sidebarFocusBar = "▌"

// branchMarker is in every font, unlike the Nerd Font branch glyph.
const branchMarker = "⎇"

func (m Model) sidebarShown() bool {
	return m.sidebar && m.width >= sidebarMinScreen && m.height > statusBarHeight && m.agentsAnywhere()
}

// agentsAnywhere checks the layout too, since it can name an agent before
// the agent list from the server does. Agents of the open machine count while it
// is gone, or its windows would move over at every hiccup.
func (m Model) agentsAnywhere() bool {
	return hasAgents(m.layout) || anyActive(m.agents) ||
		slices.ContainsFunc(m.around(), func(v *view) bool { return m.troubleOf(v) == "" && anyActive(v.agents) })
}

func anyActive(list []domain.WindowInfo) bool {
	return slices.ContainsFunc(list, func(w domain.WindowInfo) bool { return w.Agent.Active() })
}

func hasAgents(s domain.Snapshot) bool {
	return slices.ContainsFunc(s.Windows, func(w domain.WindowView) bool { return w.Agent.Active() })
}

func (m *Model) toggleSidebar() tea.Cmd {
	m.sidebar = !m.sidebar
	_, wait := m.placeSession()
	switch {
	case !m.sidebar:
	case m.width < sidebarMinScreen:
		m.info = fmt.Sprintf("the sidebar shows from %d columns", sidebarMinScreen)
	case !m.agentsAnywhere():
		m.info = "the sidebar shows while agents run"
	}
	return wait
}

func (m *Model) sidebarClick(p domain.Point, button tea.MouseButton) tea.Cmd {
	if button != tea.MouseLeft {
		return nil
	}
	to, ok := m.sidebarLayout().rows[p.Y]
	if ok && p.X == foldColumn && m.foldable(to) {
		m.lastClick = click{}
		m.toggleFold(to)
		return nil
	}
	// The first click switches sessions, which can scroll a full sidebar, so
	// the second counts for the session the first was on.
	first := m.lastClick.session
	if m.countClick(p) == 2 && first != 0 {
		m.renameListed(first)
		return nil
	}
	switch {
	case !ok:
	case to.session == 0:
		if m.machines != nil {
			m.keys.Reset()
			m.openMachineListAt(to.on.id)
		}
	case to.window == 0:
		if to.on == m.view {
			m.lastClick.session = to.session
		}
		m.begin(&sessionDrag{at: to, startY: p.Y, y: p.Y})
	case to.on != m.view:
		return m.goTo(to.on, to.session, to.window, m.targetName(to))
	case to.session == m.snap.Session:
		m.focus(to.window)
	default:
		m.keys.Reset()
		m.apply(domain.ShowWindow{Session: to.session, Window: to.window})
	}
	return nil
}

// targetName is "session:window", or the session alone.
func (m Model) targetName(to sidebarTarget) string {
	for _, w := range to.on.agents {
		switch {
		case w.Session != to.session:
		case to.window == 0:
			return "session " + w.SessionName
		case w.Window == to.window:
			return w.Target()
		}
	}
	return "that window"
}

func (m *Model) renameListed(id domain.SessionID) {
	i := slices.IndexFunc(m.sessions.Sessions, func(s domain.SessionInfo) bool { return s.ID == id })
	if i < 0 {
		return // it ended between the clicks
	}
	m.keys.Reset()
	m.promptSessionName(id, m.sessions.Sessions[i].Name)
}

// sidebarTarget is where a click on a sidebar row goes: a window, or with
// no window a session, or with neither a machine.
type sidebarTarget struct {
	on      *view
	session domain.SessionID
	window  domain.WindowID
}

func (t sidebarTarget) isSession() bool { return t.session != 0 && t.window == 0 }

// sidebarView has one line per screen row above the status bar, and where
// each row that leads somewhere goes.
type sidebarView struct {
	lines []string
	rows  map[int]sidebarTarget
	// sessions are those listed, in order, with any that did not fit.
	sessions []sidebarTarget
}

// sidebarLayout is shared by drawing and clicks, so a click always lands
// on the window drawn there.
func (m Model) sidebarLayout() sidebarView {
	if m.several() {
		return m.machinesLayout()
	}
	return m.oneMachineLayout()
}

// sessionGroup is a session with agents, as the sidebar lists it.
type sessionGroup struct {
	id     domain.SessionID
	name   string
	counts agentCounts
	// front is set for the session on the screen.
	front   bool
	windows []domain.WindowView
}

// sessionGroups keeps the order of the server's list, the session in front
// included, so the sidebar stays put when you switch between them.
func (m Model) sessionGroups(v *view) []sessionGroup {
	var groups []sessionGroup
	front := domain.SessionID(0)
	if v == m.view {
		front = m.snap.Session
		var all []domain.WindowInfo
		for _, w := range m.snap.Windows {
			all = append(all, domain.WindowInfo{Agent: w.Agent})
		}
		g := sessionGroup{id: front, name: m.sessionLabel(), counts: countAgents(all, 0), front: true}
		// Like any other session, it is listed only while it has agents, so a new
		// session adds no empty heading.
		g.windows = slices.DeleteFunc(slices.Clone(m.snap.Windows), func(w domain.WindowView) bool { return !w.Agent.Active() })
		if len(g.windows) > 0 {
			groups = append(groups, g)
		}
	}
	bySession := make(map[domain.SessionID][]domain.WindowInfo)
	for _, w := range v.agents {
		if w.Agent.Active() && (v != m.view || w.Session != front) {
			bySession[w.Session] = append(bySession[w.Session], w)
		}
	}
	for id, list := range bySession {
		g := sessionGroup{id: id, name: list[0].SessionName, counts: countAgents(list, 0)}
		for _, w := range list {
			g.windows = append(g.windows, domain.WindowView{ID: w.Window, Pane: w.Pane, Title: w.Label, Agent: w.Agent})
		}
		groups = append(groups, g)
	}
	for _, g := range groups {
		slices.SortFunc(g.windows, func(a, b domain.WindowView) int { return cmp.Compare(a.ID, b.ID) })
	}
	slices.SortFunc(groups, func(a, b sessionGroup) int { return v.compareSessions(a.id, b.id) })
	return groups
}

func (m Model) sessionHeading(v *view, g sessionGroup) string {
	fg := m.theme.SidebarFg
	if g.front {
		fg = m.theme.Accent
	}
	return m.sidebarHeading(sidebarTarget{on: v, session: g.id}, g.name, g.counts, fg)
}

// sidebarHeading names a session in bold, with its agents counted on the
// right.
func (m Model) sidebarHeading(at sidebarTarget, name string, counts agentCounts, fg color.Color) string {
	panel := lipgloss.NewStyle().Background(m.theme.SidebarBg).Foreground(m.theme.SidebarFg)
	right := counts.render(panel, m.theme, false)
	room := sidebarWidth - 2 - lipgloss.Width(right)
	if right != "" {
		room--
	}
	style := panel.Foreground(fg).Bold(true)
	if m.draggingSession(at) {
		style = style.Background(m.theme.Accent).Foreground(m.theme.BadgeFg)
	}
	label := style.Render(ansi.Truncate(name, room, "…"))
	return fill(m.foldArrow(at)+label, right+panel.Render(" "), panel)
}

func (m Model) sidebarEntry(w domain.WindowView, now time.Time) []string {
	t := m.theme
	bg := lipgloss.NewStyle().Background(t.SidebarBg).Foreground(t.SidebarFg)
	if w.Focused {
		bg = bg.Background(t.SidebarActiveBg)
	}
	dim := bg.Foreground(t.BarDim)
	agent := w.Agent.Active()
	// A minimized window's text is dim, but markers keep their colors so
	// what wants someone still shows.
	text, label := bg, bg
	switch {
	case w.Minimized:
		text, label = dim, dim.Italic(true)
	case w.Focused:
		label = bg.Bold(true)
	case !agent:
		label = dim
	}

	gutter := bg.Render(" ")
	if w.Focused {
		gutter = bg.Foreground(t.Accent).Render(sidebarFocusBar)
	}
	marker := bg.Render(" ")
	// state colors the marker, the place and the status alike.
	state := dim
	if look, ok := lookOf(w.Agent, t); ok {
		state = bg.Foreground(look.color)
		// The accent can be faint on the focused entry's background.
		if w.Focused && look.color == t.Accent {
			state = bg
		}
		marker = state.Bold(look.bold).Render(look.marker)
	}
	room := sidebarWidth - sidebarText - 1
	var age string
	if agent {
		if a := agentAge(w.Agent.Since, now); a != "" {
			age = dim.Render(a)
			room -= lipgloss.Width(a) + 1
		}
	}
	head := gutter + marker + bg.Render(" ") + label.Render(ansi.Truncate(windowLabel(w), room, "…"))
	right := bg.Render(" ")
	if age != "" {
		right = age + right
	}
	lines := []string{fill(head, right, bg)}
	if !agent {
		return lines
	}

	// indent carries the focus bar down the entry.
	indent := func(s string) string {
		if w.Focused {
			return gutter + bg.Render("  ") + s
		}
		return bg.Render(strings.Repeat(" ", sidebarText)) + s
	}
	status := w.Agent.Status()
	place := agentPlace(w.Agent)
	if place != "" {
		placeRoom := sidebarWidth - sidebarText - lipgloss.Width(status) - 2
		place = state.Render(ansi.Truncate(place, placeRoom, "…"))
	}
	lines = append(lines, fill(indent(place), state.Render(status)+bg.Render(" "), bg))

	taskRoom := sidebarWidth - sidebarIndent - 1
	for i, task := range w.Agent.Tasks {
		last := i == len(w.Agent.Tasks)-1
		branch := treeBranch
		if last {
			branch = treeLast
		}
		look := taskLook(task, m)
		markStyle := bg.Foreground(look.color)
		if w.Focused && look.color == t.Accent {
			markStyle = bg
		}
		mark := markStyle.Bold(look.bold).Render(look.marker)
		style := text
		switch {
		case task.Finished():
			style = dim
		case task.State == domain.AgentBlocked:
			// The whole line, not just its marker, so a subagent that needs
			// someone stands out among those at work.
			style = bg.Foreground(t.Warn)
		}
		desc, kind := task.Description, task.Kind
		if desc == "" {
			desc, kind = kind, ""
		}
		desc = ansi.Truncate(desc, taskRoom, "…")
		line := style.Render(desc)
		if kind != "" && lipgloss.Width(desc)+3+lipgloss.Width(kind) <= taskRoom {
			line += dim.Render(" · " + kind)
		}
		lines = append(lines, fill(indent(dim.Render(branch+" ")+mark+bg.Render(" ")+line), "", bg))
	}
	return lines
}

// agentPlace is the agent's branch or else its directory, which ends in a
// slash so it is not taken for a branch.
func agentPlace(a domain.Agent) string {
	switch {
	case a.Branch != "":
		return branchMarker + " " + a.Branch
	case a.Dir != "":
		return strings.TrimSuffix(a.Dir, "/") + "/"
	}
	return ""
}

// taskLook marks a finished subagent quietly, since it wants no one: one that
// failed is for its agent to deal with.
func taskLook(task domain.Task, m Model) agentLook {
	if task.Finished() {
		if task.Failed {
			return agentLook{marker: failedMarker, color: m.theme.BarDim}
		}
		return agentLook{marker: doneMarker, color: m.theme.BarDim}
	}
	look, _ := lookOf(domain.Agent{State: task.State}, m.theme)
	return look
}

// fill pads a sidebar line to full width, cutting left short when left and
// right do not fit.
func fill(left, right string, bg lipgloss.Style) string {
	room := sidebarWidth - lipgloss.Width(right)
	left = ansi.Truncate(left, max(room, 0), "")
	return left + bg.Render(strings.Repeat(" ", max(room-lipgloss.Width(left), 0))) + right
}

func (m Model) drawSidebar(scr uv.Screen) {
	blank := uv.EmptyCell
	v := m.sidebarLayout()
	for y, line := range v.lines {
		uv.NewStyledString(line).Draw(scr, uv.Rect(0, y, sidebarWidth, 1))
		// An animating window can reach into the gap.
		for x := sidebarWidth; x < sidebarSpace; x++ {
			scr.SetCell(x, y, &blank)
		}
	}
	m.drawDropLine(scr, v)
}

type sidebarTickMsg struct{ due time.Time }

// tickSidebar redraws the sidebar when one of its ages next changes, and no
// sooner.
func (m *Model) tickSidebar() tea.Cmd {
	if m.sessionX == 0 {
		return nil
	}
	now := m.now()
	var next time.Time
	for _, v := range m.around() {
		if m.several() && m.troubleOf(v) != "" {
			continue
		}
		due := func(a domain.Agent) {
			if !a.Active() || a.Since.IsZero() {
				return
			}
			if at := ageChange(a.Since.Add(-v.clockAhead), now); next.IsZero() || at.Before(next) {
				next = at
			}
		}
		if v == m.view {
			for _, w := range m.snap.Windows {
				due(w.Agent)
			}
		}
		for _, w := range v.agents {
			if v != m.view || w.Session != m.snap.Session {
				due(w.Agent)
			}
		}
	}
	if next.IsZero() || !m.sidebarDue.IsZero() && !next.Before(m.sidebarDue) {
		return nil
	}
	m.sidebarDue = next
	return tea.Tick(next.Sub(now), func(time.Time) tea.Msg { return sidebarTickMsg{due: next} })
}

// sidebarTicked ignores a tick that a later one replaced.
func (m *Model) sidebarTicked(msg sidebarTickMsg) {
	if msg.due.Equal(m.sidebarDue) {
		m.sidebarDue = time.Time{}
	}
}

// ageChange returns when agentAge of since will next read differently.
func ageChange(since, now time.Time) time.Time {
	d := max(now.Sub(since), 0)
	unit := time.Second
	switch {
	case d >= 24*time.Hour:
		unit = 24 * time.Hour
	case d >= time.Hour:
		unit = time.Hour
	case d >= time.Minute:
		unit = time.Minute
	}
	return since.Add((d/unit + 1) * unit)
}
