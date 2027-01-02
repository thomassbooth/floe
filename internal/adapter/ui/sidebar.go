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
	// sidebarPadTop keeps the first heading off the edge of the screen.
	sidebarPadTop = 1
	// sidebarDone is how many finished subagents have a line each. More are
	// counted on one.
	sidebarDone = 3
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
	case !ok, to.idle:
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
	// idle is set for the agents of a session that share a line, which leads
	// to none of them.
	idle bool
}

// sidebarView has one line per screen row above the status bar, and where
// each row that leads somewhere goes.
type sidebarView struct {
	lines []string
	rows  map[int]sidebarTarget
	// sessions are those listed, in order, with any that did not fit.
	sessions []sidebarTarget
}

// sessionGroup is a session with agents, as the sidebar lists it.
type sessionGroup struct {
	id      domain.SessionID
	name    string
	windows []domain.WindowView
}

// sessionGroups keeps the order of the server's list, the session in front
// included, so the sidebar stays put when you switch between them.
func (m Model) sessionGroups(v *view) []sessionGroup {
	var groups []sessionGroup
	front := domain.SessionID(0)
	if v == m.view {
		front = m.snap.Session
		g := sessionGroup{id: front, name: m.sessionLabel()}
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
			g.windows = append(g.windows, domain.WindowView{ID: w.Window, Pane: w.Pane, Title: w.Label.ForUser(), Agent: w.Agent, Sandbox: w.Mark})
		}
		groups = append(groups, g)
	}
	for _, g := range groups {
		for i := range g.windows {
			g.windows[i].Agent = g.windows[i].Agent.ForUser()
		}
		slices.SortFunc(g.windows, func(a, b domain.WindowView) int { return cmp.Compare(a.ID, b.ID) })
	}
	slices.SortFunc(groups, func(a, b sessionGroup) int { return v.compareSessions(a.id, b.id) })
	return groups
}

// sidebarEntry has the lines of an agent. Not all of them show where there is
// little room.
type sidebarEntry struct {
	name string
	// folded is name with the number of its subagents, for an agent in a tree of
	// tasks, or "".
	folded string
	// reason is why it failed.
	reason string
	// tasks are its subagents, counted has one line for those that finished, and
	// count has one line for all. They are the same if that saves nothing.
	tasks, counted, count []string
}

func (m Model) sidebarEntry(w domain.WindowView, at jobPlace, now time.Time) sidebarEntry {
	t := m.theme
	panel := m.sidebarStyle()
	bg := panel
	if w.Focused && t.SidebarActiveBg != nil {
		bg = bg.Background(t.SidebarActiveBg)
	}
	dim := bg.Foreground(t.BarDim)
	rank := agentRank(w.Agent)
	asks := rank == rankBlocked || rank == rankQuiet
	label, age := bg, dim
	look, _ := lookOf(w.Agent, t)
	since := w.Agent.Since
	// One that goes on after its task shows what it does now.
	done := at.task != nil && at.task.State == domain.TaskDone
	resting := w.Agent.State == domain.AgentIdle && !w.Agent.Failed
	onItsOwn := done && w.ID != 0 && !resting && !at.open
	switch {
	// What it was to do is not finished before its own agents are.
	case at.open && resting && (done || at.task == nil):
		look = agentLook{marker: workingMarker, color: t.Accent}
	case at.task != nil && !onItsOwn && !(done && at.open):
		look, since = m.taskLook(*at.task, w.Agent), m.taskSince(*at.task, w.Agent)
	}
	gone := w.ID == 0
	if look.marker == "" {
		look.marker = " " // it has no state, and its name lines up all the same
	}
	switch {
	case at.task != nil && look.marker == stuckMarker:
		label = bg.Foreground(t.Error).Bold(true)
		age = label
	case asks:
		label = bg.Foreground(t.Warn).Bold(true)
		age = label
	case w.Focused:
		label = bg.Bold(true)
	case !at.over && (at.task != nil && at.task.State != domain.TaskWaiting || at.count != "" && !gone):
	case w.Minimized, rank == rankIdle, at.task != nil:
		label = dim
	}
	if w.Minimized {
		label = label.Italic(true)
	}
	bar := bg.Render(" ")
	if w.Focused {
		bar = bg.Foreground(t.Accent).Render(sidebarFocusBar)
	}
	edge := panel.Render(" ")
	// Under its name is why it failed, and under its marker, in a tree, what its
	// subagents do.
	underMarker := edge + bg.Render(" ") + dim.Render(at.under())
	underName := underMarker
	if !at.leads {
		underName += bg.Render("  ")
	}
	under := underName
	if at.inTree() {
		under = underMarker
	}
	line := func(left, name string, style lipgloss.Style, right string, rightStyle lipgloss.Style) string {
		return sidebarLine(left, name, style, right, rightStyle, bg)
	}

	name := edge + bar + dim.Render(at.tree) + renderMarker(look, bg) + bg.Render(" ")
	// The mark of its sandbox ends the line, after what floe itself says of the agent.
	tail := ""
	if boxed, _, ok := sandboxLook(w.Sandbox, t); ok {
		tail = renderMarker(boxed, bg)
	}
	nameLine := func(more string) string {
		title := windowName(w)
		if at.task != nil && at.tree != "" && !onItsOwn {
			// Under the agent that gave it, a task's name says more than that of
			// the window it is done in.
			title = cmp.Or(visible(at.task.Name), title)
		}
		switch {
		case at.count != "" && (at.task == nil || at.tree != ""):
			room := sidebarWidth - lipgloss.Width(name) - lipgloss.Width(at.count) - 2 - lipgloss.Width(more) - tailWidth(tail)
			return sidebarLineWith(name, shorten(title, room)+more, label, at.count, age, bg, tail)
		case at.task != nil:
			return m.helperLine(name, title, more, label, at, since, now, age, bg, tail)
		}
		return sidebarLineWith(name, title, label, agentAge(w.Agent.Since, now), age, bg, tail)
	}
	e := sidebarEntry{name: nameLine("")}
	if n := len(w.Agent.Subagents); n > 0 && at.inTree() {
		e.folded = nameLine(fmt.Sprintf(" +%d", n))
	}
	if message := oneLine(w.Agent.Message.ForUser()); message != "" && w.Agent.Failed {
		message = ansi.Truncate(message, sidebarWidth-lipgloss.Width(underName)-1, "…")
		e.reason = line(underName, message, bg.Foreground(t.Error), "", dim)
	}

	subagentLine := func(task domain.Subagent) string {
		style, since := dim, ""
		switch {
		case task.Failed:
			style = bg
		case task.State == domain.AgentBlocked && !task.Finished():
			style, since = bg.Foreground(t.Warn).Bold(true), agentAge(task.Since, now)
		}
		left := under
		if look := m.noteLook(task); !at.inTree() || look.marker != " " {
			left += renderMarker(look, bg) + bg.Render(" ")
		}
		room := sidebarWidth - lipgloss.Width(left) - 1
		if since != "" {
			room -= lipgloss.Width(since) + 1
		}
		// What sets subagents apart tends to come first, so the end goes.
		return line(left, ansi.Truncate(visible(subagentName(task)), room, "…"), style, since, style)
	}
	var open []domain.Subagent
	for _, task := range w.Agent.Subagents {
		e.tasks = append(e.tasks, subagentLine(task))
		if !task.Finished() || task.Failed {
			open = append(open, task)
		}
	}
	e.counted, e.count = e.tasks, e.tasks
	finished := len(w.Agent.Subagents) - len(open)
	if finished > 1 {
		e.counted = nil
		for _, task := range open {
			e.counted = append(e.counted, subagentLine(task))
		}
		e.counted = append(e.counted, line(under, fmt.Sprintf("%s %d done", doneMarker, finished), dim, "", dim))
		e.count = e.counted
	}
	if finished > sidebarDone {
		e.tasks = e.counted
	}
	if at.inTree() {
		e.count = nil
	} else if len(e.counted) > 1 {
		first := slices.MinFunc(open, func(a, b domain.Subagent) int { return cmp.Compare(subagentRank(a), subagentRank(b)) })
		style := dim
		if subagentRank(first) == rankBlocked {
			style = bg.Foreground(t.Warn).Bold(true)
		}
		left := under + renderMarker(m.noteLook(first), bg) + bg.Render(" ")
		text := ansi.Truncate(countSubagents(open, finished), sidebarWidth-lipgloss.Width(left)-1, "…")
		e.count = []string{line(left, text, style, "", dim)}
	}
	return e
}

// sidebarLine cuts the name in the middle if it does not fit between left and
// right.
func sidebarLine(left, name string, style lipgloss.Style, right string, rightStyle, bg lipgloss.Style) string {
	return sidebarLineWith(left, name, style, right, rightStyle, bg, "")
}

// sidebarLineWith has tail, which is drawn already, at the very end of the line.
func sidebarLineWith(left, name string, style lipgloss.Style, right string, rightStyle, bg lipgloss.Style, tail string) string {
	room := sidebarWidth - lipgloss.Width(left) - 1 - tailWidth(tail)
	if right != "" {
		room -= lipgloss.Width(right) + 1
	}
	return fill(left+style.Render(shorten(name, room)), rightStyle.Render(right)+bg.Render(" ")+withTail(tail, bg), bg)
}

// tailWidth is what a tail takes of a line, with the space after it.
func tailWidth(tail string) int {
	if tail == "" {
		return 0
	}
	return lipgloss.Width(tail) + 1
}

func withTail(tail string, bg lipgloss.Style) string {
	if tail == "" {
		return ""
	}
	return tail + bg.Render(" ")
}

// noteLook is the look of a subagent among agents. The marker of one at work is
// for agents alone, which have a window to go to.
func (m Model) noteLook(task domain.Subagent) agentLook {
	look := subagentLook(task, m)
	if look.marker == workingMarker || look.marker == "" {
		look.marker = " "
	}
	return look
}

func renderMarker(look agentLook, bg lipgloss.Style) string {
	return bg.Foreground(look.color).Bold(look.bold).Render(look.marker)
}

// oneLine has a message of several lines on one.
func oneLine(text string) string { return visible(strings.Join(strings.Fields(text), " ")) }

// subagentRank orders subagents by how much they want someone.
func subagentRank(t domain.Subagent) int {
	switch {
	case t.Finished():
		return rankFailed // the others that finished are not asked about
	case t.State == domain.AgentBlocked:
		return rankBlocked
	}
	return rankWorking
}

// countSubagents is such as "1 asking · 2 working · 3 done", with done those that
// finished well and the rest in tasks.
func countSubagents(tasks []domain.Subagent, done int) string {
	n := map[int]int{rankDone: done}
	for _, t := range tasks {
		n[subagentRank(t)]++
	}
	var parts []string
	for _, c := range []struct {
		rank int
		does string
	}{{rankBlocked, "asking"}, {rankFailed, "failed"}, {rankWorking, "working"}, {rankDone, "done"}} {
		if n[c.rank] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n[c.rank], c.does))
		}
	}
	return strings.Join(parts, " · ")
}

// agentPlace is the agent's branch or else its directory, which ends in a
// slash so it is not taken for a branch.
func agentPlace(a domain.Agent) string {
	switch {
	case a.Branch.Any():
		return branchMarker + " " + a.Branch.ForUser()
	case a.Dir.Any():
		return strings.TrimSuffix(a.Dir.ForUser(), "/") + "/"
	}
	return ""
}

func subagentName(t domain.Subagent) string { return cmp.Or(t.Description.ForUser(), t.Kind) }

func subagentLook(task domain.Subagent, m Model) agentLook {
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

// tickSidebar redraws when an age in the sidebar, or the age on the
// frame of a waiting agent's window, next changes, and no sooner.
func (m *Model) tickSidebar() tea.Cmd {
	now := m.now()
	var next time.Time
	for _, v := range m.around() {
		if m.several() && m.troubleOf(v) != "" {
			continue
		}
		due := func(a domain.Agent) {
			if !a.Active() || m.sessionX == 0 && !a.AsksUser() {
				return
			}
			ages := []time.Time{a.Since}
			if m.sessionX > 0 {
				for _, task := range a.Subagents {
					if task.State == domain.AgentBlocked {
						ages = append(ages, task.Since)
					}
				}
			}
			for _, since := range ages {
				if since.IsZero() {
					continue
				}
				if at := ageChange(since.Add(-v.clockAhead), now); next.IsZero() || at.Before(next) {
					next = at
				}
			}
		}
		for _, j := range v.jobs {
			if m.sessionX == 0 {
				break
			}
			for _, t := range j.Tasks {
				if t.Agent.Pane == 0 && j.Settled() {
					continue
				}
				since := m.taskSince(t, domain.Agent{}).Add(-v.clockAhead)
				if at := ageChange(since, now); next.IsZero() || at.Before(next) {
					next = at
				}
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
	unit := time.Minute
	switch {
	case d >= 24*time.Hour:
		unit = 24 * time.Hour
	case d >= time.Hour:
		unit = time.Hour
	}
	return since.Add((d/unit + 1) * unit)
}
