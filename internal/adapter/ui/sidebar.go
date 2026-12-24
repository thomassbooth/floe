package ui

import (
	"cmp"
	"fmt"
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
	// sidebarText leaves the edge for the bar that marks the focused entry,
	// and then a marker.
	sidebarText = barMargin + 2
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
	// The first click switches sessions, which can scroll a full sidebar, so
	// the second counts for the session the first was on.
	first := m.lastClick.session
	if m.countClick(p) == 2 && first != 0 {
		m.renameListed(first)
		return nil
	}
	to, ok := m.sidebarLayout().rows[p.Y]
	switch {
	case !ok:
	case to.session == 0:
		return m.clickMachine(to.on)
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
	id   domain.SessionID
	name string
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
		g := sessionGroup{id: front, name: m.sessionLabel(), front: true}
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
		g := sessionGroup{id: id, name: list[0].SessionName}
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

// sessionHeading names a session in a color of its own, so that it stands out
// from its agents, and in bold if it is the one on the screen.
func (m Model) sessionHeading(v *view, g sessionGroup) string {
	panel := m.sidebarStyle()
	style := panel.Foreground(m.theme.SidebarSession).Bold(g.front)
	if m.draggingSession(sidebarTarget{on: v, session: g.id}) {
		style = style.Background(m.theme.Accent).Foreground(m.theme.BadgeFg)
	}
	name := style.Render(ansi.Truncate(g.name, sidebarWidth-barMargin-1, "…"))
	return fill(panel.Render(strings.Repeat(" ", barMargin))+name, "", panel)
}

// sidebarEntry returns the lines of an agent. The first so many, brief, say
// which it is and what it asks, and the others are about its subagents.
func (m Model) sidebarEntry(w domain.WindowView, now time.Time) (lines []string, brief int) {
	t := m.theme
	bg := m.sidebarStyle()
	if w.Focused && t.SidebarActiveBg != nil {
		bg = bg.Background(t.SidebarActiveBg)
	}
	dim := bg.Foreground(t.BarDim)
	blocked := w.Agent.State == domain.AgentBlocked
	// A minimized window's name is dim, but not if it wants someone.
	label, ageStyle := bg, dim
	switch {
	case blocked:
		label, ageStyle = bg.Foreground(t.Warn).Bold(true), bg.Foreground(t.Warn)
	case w.Focused:
		label = bg.Bold(true)
	case w.Minimized:
		label = dim
	}
	if w.Minimized {
		label = label.Italic(true)
	}

	gutter := bg.Render(strings.Repeat(" ", barMargin))
	if w.Focused {
		gutter = bg.Foreground(t.Accent).Render(sidebarFocusBar) + bg.Render(strings.Repeat(" ", barMargin-1))
	}
	marker := bg.Render(" ")
	if look, ok := lookOf(w.Agent, t); ok {
		marker = bg.Foreground(look.color).Bold(look.bold).Render(look.marker)
	}
	room := sidebarWidth - sidebarText - 1
	right := bg.Render(" ")
	if age := agentAge(w.Agent.Since, now); age != "" {
		room -= lipgloss.Width(age) + 1
		right = ageStyle.Render(age) + right
	}
	lines = []string{fill(gutter+marker+bg.Render(" ")+label.Render(shorten(windowName(w), room)), right, bg)}

	// below is a further line, under the name.
	below := func(s string) {
		lines = append(lines, fill(gutter+bg.Render("  ")+s, "", bg))
	}
	room = sidebarWidth - sidebarText - 1
	if place := agentPlace(w.Agent); place != "" {
		below(dim.Render(shorten(place, room)))
	}
	if blocked && w.Agent.Message != "" {
		below(bg.Render(ansi.Truncate(w.Agent.Message, room, "…")))
	}
	brief = len(lines)

	// Those that finished want no one, so they only count.
	var tasks []domain.Task
	done := 0
	for _, task := range w.Agent.Tasks {
		if task.Finished() && !task.Failed {
			done++
			continue
		}
		tasks = append(tasks, task)
	}
	branch := func(last bool) string {
		if last {
			return dim.Render(treeLast + " ")
		}
		return dim.Render(treeBranch + " ")
	}
	for i, task := range tasks {
		look := taskLook(task, m)
		style := bg
		if task.State == domain.AgentBlocked && !task.Finished() {
			// The whole line, not just its marker, so a subagent that needs
			// someone stands out among those at work.
			style = bg.Foreground(t.Warn)
		}
		mark := bg.Foreground(look.color).Bold(look.bold).Render(look.marker)
		text := ansi.Truncate(taskName(task), sidebarWidth-sidebarIndent-1, "…")
		below(branch(i == len(tasks)-1 && done == 0) + mark + bg.Render(" ") + style.Render(text))
	}
	if done > 0 {
		below(branch(true) + dim.Render(fmt.Sprintf("%s %d done", doneMarker, done)))
	}
	return lines, brief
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

func taskName(t domain.Task) string { return cmp.Or(t.Description, t.Kind) }

func taskLook(task domain.Task, m Model) agentLook {
	if task.Finished() {
		if task.Failed {
			return agentLook{marker: failedMarker, color: m.theme.Error}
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

// tickSidebar redraws when an age in the sidebar, or on the frame of a waiting
// agent's window, next changes, and no sooner.
func (m *Model) tickSidebar() tea.Cmd {
	now := m.now()
	var next time.Time
	for _, v := range m.around() {
		if m.several() && m.troubleOf(v) != "" {
			continue
		}
		due := func(a domain.Agent) {
			if !a.Active() || a.Since.IsZero() || m.sessionX == 0 && a.State != domain.AgentBlocked {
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
		if m.sessionX == 0 {
			continue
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
