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

// This file is the sidebar: a panel down the left of the screen that lists
// the coding agents in the session's windows, what they are doing and
// their subagents. It shows only while the session has agents, and the
// windows sit to its right. The server places them in an area as wide as
// what is left, and the client moves its copy of the layout across by the
// sidebar's width (see placeSession), so whatever works in screen cells,
// from drawing to the mouse, needs no other change. Only commands that
// carry a position back to the server take the width off again.

const (
	// sidebarWidth is how many columns the sidebar takes: a column for
	// the focus bar, a marker and a space, then the text and a column of
	// padding on the right.
	sidebarWidth = 32
	// sidebarMinScreen is the narrowest terminal that shows the sidebar.
	// Below it the sidebar hides by itself, since it would leave the
	// windows fewer than 68 columns, too few for two side by side.
	sidebarMinScreen = 100
	// sidebarText is the column the text of an entry starts at.
	sidebarText = 3
	// sidebarIndent is the column the text of a subagent starts at, past
	// its branch of the tree and its marker.
	sidebarIndent = sidebarText + 4
)

// Lines of the tree of subagents under a window.
const (
	treeBranch = "├"
	treeLast   = "└"
	treeTrunk  = "│"
)

// sidebarFocusBar marks the focused window's entry.
const sidebarFocusBar = "▌"

// waitingText stands in for the question of an agent that did not say it.
const waitingText = "waiting for you"

// shiftSnapshot moves a snapshot dx columns to the right.
func shiftSnapshot(s domain.Snapshot, dx int) domain.Snapshot {
	if dx == 0 {
		return s
	}
	move := func(r domain.Rect) domain.Rect {
		if r.Empty() {
			return r // no place to move, such as no Restore
		}
		r.X += dx
		return r
	}
	s.Area = move(s.Area)
	s.Windows = slices.Clone(s.Windows)
	for i := range s.Windows {
		w := &s.Windows[i]
		w.Frame, w.Content, w.Restore = move(w.Frame), move(w.Content), move(w.Restore)
	}
	return s
}

// sidebarShown reports whether the sidebar is on screen: wanted, with
// room for it, and with agents in the session to show. It is only about
// agents, so a session without any keeps the whole screen for its windows.
func (m Model) sidebarShown() bool {
	return m.sidebar && m.width >= sidebarMinScreen && m.height > statusBarHeight && hasAgents(m.layout)
}

// hasAgents reports whether a coding agent runs in any of the session's
// windows.
func hasAgents(s domain.Snapshot) bool {
	return slices.ContainsFunc(s.Windows, func(w domain.WindowView) bool { return w.Agent.Active() })
}

// placeTimeout is how long the screen waits for the server to lay the
// windows out in a new area before it moves them there itself. The server
// answers well within it, unless it lays the session out for another
// client, one that has been used since.
const placeTimeout = 250 * time.Millisecond

// placeTimeoutMsg ends the wait for the server's layout of a new area. n
// is the wait it is about.
type placeTimeoutMsg struct{ n int }

// placeSession puts the session's area right of the sidebar when it shows,
// or at the left edge when it does not, and tells the server when that
// moves it. It reports whether it did, with a timeout for the wait.
//
// The screen keeps its arrangement until the server's layout for the new
// area comes (see placed): moving the old layout across would show the
// windows for a moment cut off by the screen's edge, or short of it.
func (m *Model) placeSession() (moved bool, wait tea.Cmd) {
	x := 0
	if m.sidebarShown() {
		x = sidebarWidth
	}
	if x == m.areaX {
		return false, nil
	}
	m.areaX = x
	m.sendArea()
	// Back to the area on screen before the server answered, there is
	// nothing to wait for.
	m.placing = x != m.sessionX
	if !m.placing {
		return true, nil
	}
	m.placings++
	n := m.placings
	return true, tea.Tick(placeTimeout, func(time.Time) tea.Msg { return placeTimeoutMsg{n: n} })
}

// placed arranges the screen for the area the server was last told about,
// showing or hiding the sidebar.
func (m *Model) placed() {
	m.placing = false
	m.sessionX = m.areaX
	m.snap = shiftSnapshot(m.layout, m.sessionX)
	// Windows jump to the new area: animating them there from where they
	// were would sweep them under the sidebar.
	m.anim = nil
	m.dropStaleSelection()
}

// placeTimedOut stops waiting for the server's layout of a new area.
func (m *Model) placeTimedOut(msg placeTimeoutMsg) {
	if m.placing && msg.n == m.placings {
		m.placed()
	}
}

// areaSize is how much room the windows have: the screen above the status
// bar, less the sidebar.
func (m Model) areaSize() domain.Size {
	return domain.Size{W: max(m.width-m.areaX, 0), H: max(m.height-statusBarHeight, 0)}
}

// sendArea tells the server how much room the windows have.
func (m *Model) sendArea() {
	m.backend.Apply(domain.SetArea{Size: m.areaSize()})
}

// toggleSidebar shows or hides the sidebar for this client. Hiding it gives
// its room to the windows, and showing it takes the room back.
func (m *Model) toggleSidebar() tea.Cmd {
	m.sidebar = !m.sidebar
	_, wait := m.placeSession()
	switch {
	case !m.sidebar:
	case m.width < sidebarMinScreen:
		m.info = fmt.Sprintf("the sidebar shows from %d columns", sidebarMinScreen)
	case !hasAgents(m.layout):
		m.info = "the sidebar shows while agents run"
	}
	return wait
}

// sidebarClick handles a press on the sidebar. A left click on a window's
// entry focuses that window, bringing it back if it was minimized. Nothing
// on the sidebar passes a press on to the windows.
func (m *Model) sidebarClick(p domain.Point, button tea.MouseButton) {
	if button != tea.MouseLeft {
		return
	}
	if id, ok := m.sidebarLayout().rows[p.Y]; ok {
		m.focus(id)
	}
}

// sidebarView is the sidebar as laid out: one line for each screen row
// above the status bar, each sidebarWidth wide, and the window each row
// of an entry belongs to.
type sidebarView struct {
	lines []string
	rows  map[int]domain.WindowID
}

// sidebarLayout works out the sidebar. Drawing and clicks both use it, so
// a click always lands on the window drawn there.
func (m Model) sidebarLayout() sidebarView {
	t := m.theme
	height := m.statusBarRow()
	panel := lipgloss.NewStyle().Background(t.SidebarBg).Foreground(t.SidebarFg)
	blank := panel.Render(strings.Repeat(" ", sidebarWidth))
	v := sidebarView{rows: map[int]domain.WindowID{}}

	// The heading names the session, with its agents counted on the
	// right as in the status bar.
	var list []domain.WindowInfo
	for _, w := range m.snap.Windows {
		list = append(list, domain.WindowInfo{Agent: w.Agent})
	}
	counts := countAgents(list, 0).render(panel, t, false)
	nameRoom := sidebarWidth - 2 - lipgloss.Width(counts)
	if counts != "" {
		nameRoom--
	}
	name := panel.Foreground(t.Accent).Bold(true).Render(ansi.Truncate(m.sessionLabel(), nameRoom, "…"))
	v.lines = append(v.lines, fill(panel.Render(" ")+name, counts+panel.Render(" "), panel), blank)

	windows := slices.DeleteFunc(slices.Clone(m.snap.Windows), func(w domain.WindowView) bool { return !w.Agent.Active() })
	slices.SortFunc(windows, func(a, b domain.WindowView) int { return cmp.Compare(a.ID, b.ID) })
	now := m.now()
	entries := make([][]string, len(windows))
	focused := 0
	for i, w := range windows {
		entries[i] = m.sidebarEntry(w, now)
		if w.Focused {
			focused = i
		}
	}

	// Entries have a blank line between them. When they do not all fit,
	// the last line says how many are left out, the focused window's
	// entry stays in view, and the entry at the bottom may be cut short.
	room := height - len(v.lines)
	need := func(from, to int) int {
		n := to - from // the gaps
		for i := from; i <= to; i++ {
			n += len(entries[i])
		}
		return n
	}
	from, limit := 0, height
	if len(entries) > 0 && need(0, len(entries)-1) > room {
		room--
		limit--
		for from < focused && need(from, focused) > room {
			from++
		}
	}
	shown := 0
	for i := from; i < len(entries) && len(v.lines) < limit; i++ {
		if i > from {
			v.lines = append(v.lines, blank)
			if len(v.lines) >= limit {
				break
			}
		}
		for _, l := range entries[i] {
			if len(v.lines) >= limit {
				break
			}
			v.rows[len(v.lines)] = windows[i].ID
			v.lines = append(v.lines, l)
		}
		shown++
	}
	v.lines = v.lines[:min(len(v.lines), max(height, 0))]
	for len(v.lines) < height {
		v.lines = append(v.lines, blank)
	}
	if hidden := len(entries) - shown; hidden > 0 && height > 0 {
		more := panel.Foreground(t.BarDim).Render(fmt.Sprintf(" +%d more", hidden))
		v.lines[height-1] = fill(more, "", panel)
	}
	return v
}

// questionLines is how many lines an agent's question may take in the
// sidebar. It is what the agent needs someone for, so it gets more room
// than the rest.
const questionLines = 2

// sidebarEntry draws a window's entry: a line naming it with its agent's
// state and how long it has been in it, then for an agent what it asks,
// the git branch it works on, and the tree of its subagents.
func (m Model) sidebarEntry(w domain.WindowView, now time.Time) []string {
	t := m.theme
	bg := lipgloss.NewStyle().Background(t.SidebarBg).Foreground(t.SidebarFg)
	if w.Focused {
		bg = bg.Background(t.SidebarActiveBg)
	}
	dim := bg.Foreground(t.BarDim)
	agent := w.Agent.Active()
	// A minimized window's text is dimmer, as its tab is, while markers
	// keep their colors so that what wants someone still shows.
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
	if look, ok := lookOf(w.Agent, t); ok {
		style := bg.Foreground(look.color).Bold(look.bold)
		// The accent can be faint on the focused entry's background, so
		// there a working dot takes the text's color, as on the tab.
		if w.Focused && look.color == t.Accent {
			style = bg
		}
		marker = style.Render(look.marker)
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

	// indent starts a line under the window's label, carrying the focus
	// bar down the entry.
	indent := func(s string) string {
		if w.Focused {
			return gutter + bg.Render("  ") + s
		}
		return bg.Render(strings.Repeat(" ", sidebarText)) + s
	}
	textRoom := sidebarWidth - sidebarText - 1
	if w.Agent.State == domain.AgentBlocked {
		ask := bg.Foreground(t.Warn)
		for _, l := range clamp(cmp.Or(w.Agent.Message, waitingText), textRoom, questionLines) {
			lines = append(lines, fill(indent(ask.Render(l)), "", bg))
		}
	}
	if w.Agent.Branch != "" {
		lines = append(lines, fill(indent(dim.Render(ansi.Truncate(w.Agent.Branch, textRoom, "…"))), "", bg))
	}

	taskRoom := sidebarWidth - sidebarIndent - 1
	for i, task := range w.Agent.Tasks {
		last := i == len(w.Agent.Tasks)-1
		branch := treeBranch
		if last {
			branch = treeLast
		}
		look := taskLook(task, m)
		mark := bg.Foreground(look.color).Bold(look.bold).Render(look.marker)
		style := text
		if task.Finished() {
			style = dim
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
		if task.State == domain.AgentBlocked {
			trunk := " "
			if !last {
				trunk = treeTrunk
			}
			question := ansi.Truncate(cmp.Or(task.Message, waitingText), taskRoom, "…")
			lines = append(lines, fill(indent(dim.Render(trunk+"   ")+bg.Foreground(t.Warn).Render(question)), "", bg))
		}
	}
	return lines
}

// taskLook is how a subagent's state is drawn: as an agent's, except that
// a finished one is ticked off quietly, since it wants no one.
func taskLook(task domain.Task, m Model) agentLook {
	if task.Finished() {
		return agentLook{marker: doneMarker, color: m.theme.BarDim}
	}
	look, _ := lookOf(domain.Agent{State: task.State}, m.theme)
	return look
}

// clamp wraps text to lines of width cells, at most limit of them, the
// last cut short with "…" if the text goes on.
func clamp(text string, width, limit int) []string {
	lines := strings.Split(ansi.Wordwrap(text, width, ""), "\n")
	if len(lines) <= limit {
		return lines
	}
	rest := strings.Join(lines[limit-1:], " ")
	lines = lines[:limit]
	lines[limit-1] = ansi.Truncate(rest, width-1, "") + "…"
	return lines
}

// fill lays out a sidebar line: left at the start and right at the end,
// with bg between them, cutting left short when the two do not fit.
func fill(left, right string, bg lipgloss.Style) string {
	room := sidebarWidth - lipgloss.Width(right)
	left = ansi.Truncate(left, max(room, 0), "")
	return left + bg.Render(strings.Repeat(" ", max(room-lipgloss.Width(left), 0))) + right
}

// drawSidebar draws the sidebar down the left of the screen, above the
// status bar.
func (m Model) drawSidebar(scr uv.Screen) {
	for y, line := range m.sidebarLayout().lines {
		uv.NewStyledString(line).Draw(scr, uv.Rect(0, y, sidebarWidth, 1))
	}
}

// sidebarTickMsg brings the ages in the sidebar up to date. due is when it
// was asked for.
type sidebarTickMsg struct{ due time.Time }

// tickSidebar makes sure the sidebar is redrawn when one of its ages next
// changes, and no sooner: a minute old age needs no redraw for a minute.
func (m *Model) tickSidebar() tea.Cmd {
	if m.sessionX == 0 {
		return nil
	}
	now := m.now()
	var next time.Time
	for _, w := range m.snap.Windows {
		if !w.Agent.Active() || w.Agent.Since.IsZero() {
			continue
		}
		if at := ageChange(w.Agent.Since, now); next.IsZero() || at.Before(next) {
			next = at
		}
	}
	if next.IsZero() || !m.sidebarDue.IsZero() && !next.Before(m.sidebarDue) {
		return nil
	}
	m.sidebarDue = next
	return tea.Tick(next.Sub(now), func(time.Time) tea.Msg { return sidebarTickMsg{due: next} })
}

// sidebarTicked notes that the tick for due has come, so that the next one
// can be asked for. A tick that an earlier one replaced changes nothing.
func (m *Model) sidebarTicked(msg sidebarTickMsg) {
	if msg.due.Equal(m.sidebarDue) {
		m.sidebarDue = time.Time{}
	}
}

// ageChange returns when agentAge of since will next read differently
// from how it reads at now.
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
