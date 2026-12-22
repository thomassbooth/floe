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

func (m Model) sidebarShown() bool {
	return m.sidebar && m.width >= sidebarMinScreen && m.height > statusBarHeight && m.agentsAnywhere()
}

// agentsAnywhere checks the layout too, since it can name an agent before
// the agent list from the server does.
func (m Model) agentsAnywhere() bool {
	return hasAgents(m.layout) || slices.ContainsFunc(m.agents, func(w domain.WindowInfo) bool { return w.Agent.Active() })
}

func hasAgents(s domain.Snapshot) bool {
	return slices.ContainsFunc(s.Windows, func(w domain.WindowView) bool { return w.Agent.Active() })
}

// placeTimeout is how long to wait for the server's layout of a new area
// before moving the windows there anyway. The server misses it only when it
// lays the session out for another client used since.
const placeTimeout = 250 * time.Millisecond

type placeTimeoutMsg struct{ n int }

// placeSession puts the session's area right of the sidebar, or at the left
// edge, and tells the server when that moves it. The screen keeps its
// arrangement until the server's layout arrives (see placed): moving the
// old layout across would briefly show windows cut off by the edge.
func (m *Model) placeSession() (moved bool, wait tea.Cmd) {
	x := 0
	if m.sidebarShown() {
		x = sidebarSpace
	}
	if x == m.areaX {
		return false, nil
	}
	m.areaX = x
	m.sendArea()
	// Back to the area on screen before the server answered: nothing to
	// wait for.
	m.placing = x != m.sessionX
	if !m.placing {
		return true, nil
	}
	m.placings++
	n := m.placings
	return true, tea.Tick(placeTimeout, func(time.Time) tea.Msg { return placeTimeoutMsg{n: n} })
}

func (m *Model) placed() {
	m.placing = false
	m.sessionX = m.areaX
	m.snap = shiftSnapshot(m.layout, m.sessionX)
	// Animating windows from where they were would sweep them under the
	// sidebar.
	m.anim = nil
	m.dropStaleSelection()
}

func (m *Model) placeTimedOut(msg placeTimeoutMsg) {
	if m.placing && msg.n == m.placings {
		m.placed()
	}
}

func (m Model) areaSize() domain.Size {
	return domain.Size{W: max(m.width-m.areaX, 0), H: max(m.height-statusBarHeight, 0)}
}

func (m *Model) sendArea() {
	m.backend.Apply(domain.SetArea{Size: m.areaSize()})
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

func (m *Model) sidebarClick(p domain.Point, button tea.MouseButton) {
	if button != tea.MouseLeft {
		return
	}
	// The first click switches sessions, which can scroll a full sidebar, so
	// the second counts for the session the first was on.
	first := m.lastClick.session
	if m.countClick(p) == 2 && first != 0 {
		m.renameListed(first)
		return
	}
	to, ok := m.sidebarLayout().rows[p.Y]
	switch {
	case !ok:
	case to.window == 0:
		m.lastClick.session = to.session
		m.sessionDrag = &sessionDrag{session: to.session, startY: p.Y, y: p.Y}
	case to.session == m.snap.Session:
		m.focus(to.window)
	default:
		m.keys.Reset()
		m.apply(domain.ShowWindow{Session: to.session, Window: to.window})
	}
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
// no window, a session.
type sidebarTarget struct {
	session domain.SessionID
	window  domain.WindowID
}

// sidebarView has one line per screen row above the status bar, and where
// each row that leads somewhere goes.
type sidebarView struct {
	lines []string
	rows  map[int]sidebarTarget
	// sessions are those listed, in order, with any that did not fit.
	sessions []domain.SessionID
}

// sidebarBlock is lines that show or hide together, such as an entry.
type sidebarBlock struct {
	lines []string
	to    sidebarTarget
	// gap puts a blank line before the block.
	gap bool
	// entry counts the block among those "+N more" leaves out.
	entry bool
}

// sidebarLayout is shared by drawing and clicks, so a click always lands
// on the window drawn there.
func (m Model) sidebarLayout() sidebarView {
	t := m.theme
	height := m.statusBarRow()
	panel := lipgloss.NewStyle().Background(t.SidebarBg).Foreground(t.SidebarFg)
	blank := panel.Render(strings.Repeat(" ", sidebarWidth))
	v := sidebarView{rows: map[int]sidebarTarget{}}

	// Sessions keep the order of the server's list, the one in front
	// included, so the sidebar stays put when you switch between them.
	now := m.now()
	var blocks []sidebarBlock
	head, focused, placed := -1, -1, false
	own := func() {
		placed = true
		// Like any other session, the one in front is listed only while it
		// has agents, so a new session adds no empty heading.
		windows := slices.DeleteFunc(slices.Clone(m.snap.Windows), func(w domain.WindowView) bool { return !w.Agent.Active() })
		if len(windows) == 0 {
			return
		}
		slices.SortFunc(windows, func(a, b domain.WindowView) int { return cmp.Compare(a.ID, b.ID) })
		var list []domain.WindowInfo
		for _, w := range m.snap.Windows {
			list = append(list, domain.WindowInfo{Agent: w.Agent})
		}
		head = len(blocks)
		blocks = append(blocks, sidebarBlock{
			lines: []string{m.sidebarHeading(m.snap.Session, m.sessionLabel(), countAgents(list, 0), t.Accent)},
			to:    sidebarTarget{session: m.snap.Session},
			gap:   len(blocks) > 0,
		})
		for _, w := range windows {
			if w.Focused {
				focused = len(blocks)
			}
			blocks = append(blocks, sidebarBlock{
				lines: m.sidebarEntry(w, now),
				to:    sidebarTarget{session: m.snap.Session, window: w.ID},
				gap:   true,
				entry: true,
			})
		}
	}
	for _, s := range m.otherSessions() {
		if !placed && m.compareSessions(s[0].Session, m.snap.Session) > 0 {
			own()
		}
		heading := m.sidebarHeading(s[0].Session, s[0].SessionName, countAgents(s, 0), t.SidebarFg)
		blocks = append(blocks, sidebarBlock{lines: []string{heading}, to: sidebarTarget{session: s[0].Session}, gap: len(blocks) > 0})
		for _, w := range s {
			blocks = append(blocks, sidebarBlock{
				lines: m.sidebarEntry(domain.WindowView{ID: w.Window, Title: w.Label, Agent: w.Agent}, now),
				to:    sidebarTarget{session: w.Session, window: w.Window},
				gap:   true,
				entry: true,
			})
		}
	}
	if !placed {
		own()
	}
	if focused < 0 {
		focused = head
	}
	for _, b := range blocks {
		if !b.entry {
			v.sessions = append(v.sessions, b.to.session)
		}
	}

	// When the blocks do not all fit, the last line counts the entries left
	// out and the focused entry stays in view, with its session's heading.
	// Blocks above it go first: whole sessions, then the session's own
	// entries. Below it, an entry shows whole or not at all, so none loses
	// lines without saying so; only the focused entry may be cut.
	shown := make([]bool, len(blocks))
	for i := range shown {
		shown[i] = true
	}
	need := func(to int) int {
		n, first := 0, true
		for i := 0; i <= to; i++ {
			if !shown[i] {
				continue
			}
			if !first && blocks[i].gap {
				n++
			}
			first = false
			n += len(blocks[i].lines)
		}
		return n
	}
	for range sidebarPadTop {
		v.lines = append(v.lines, blank)
	}
	room, limit := height-sidebarPadTop, height
	if need(len(blocks)-1) > room {
		room--
		limit--
		for i := 0; i < focused && need(focused) > room; i++ {
			if i == head {
				continue
			}
			shown[i] = false
			for !blocks[i].entry && i+1 < focused && blocks[i+1].entry && blocks[i+1].to.session == blocks[i].to.session {
				i++
				shown[i] = false
			}
		}
	}
	// fits is the rows a block needs to show at all.
	fits := func(i int) int {
		if i == focused {
			return 1
		}
		return len(blocks[i].lines)
	}
	hidden, full, first := 0, false, true
	for i, b := range blocks {
		gap := !first && b.gap
		// A block needs room past its gap, and a heading room for its first
		// agent too. Once a block is left out, those after it go as well: an
		// agent shown without its session's heading would seem to be in the
		// session above.
		rows := fits(i)
		if gap {
			rows++
		}
		if !b.entry {
			next := i + 1
			for next < len(blocks) && !shown[next] {
				next++
			}
			if next < len(blocks) {
				rows += fits(next)
				if blocks[next].gap {
					rows++
				}
			}
		}
		full = full || len(v.lines)+rows > limit
		if !shown[i] || full {
			if b.entry {
				hidden++
			}
			continue
		}
		first = false
		if gap {
			v.lines = append(v.lines, blank)
		}
		for _, l := range b.lines {
			if len(v.lines) >= limit {
				break
			}
			v.rows[len(v.lines)] = b.to
			v.lines = append(v.lines, l)
		}
	}
	v.lines = v.lines[:min(len(v.lines), max(height, 0))]
	for len(v.lines) < height {
		v.lines = append(v.lines, blank)
	}
	if hidden > 0 && height > 0 {
		more := panel.Foreground(t.BarDim).Render(fmt.Sprintf(" +%d more", hidden))
		v.lines[height-1] = fill(more, "", panel)
		delete(v.rows, height-1)
	}
	return v
}

// sidebarHeading names a session in bold, with its agents counted on the
// right.
func (m Model) sidebarHeading(id domain.SessionID, name string, counts agentCounts, fg color.Color) string {
	panel := lipgloss.NewStyle().Background(m.theme.SidebarBg).Foreground(m.theme.SidebarFg)
	right := counts.render(panel, m.theme, false)
	room := sidebarWidth - 2 - lipgloss.Width(right)
	if right != "" {
		room--
	}
	style := panel.Foreground(fg).Bold(true)
	if m.draggingSession(id) {
		style = style.Background(m.theme.Accent).Foreground(m.theme.BadgeFg)
	}
	label := style.Render(ansi.Truncate(name, room, "…"))
	return fill(panel.Render(" ")+label, right+panel.Render(" "), panel)
}

// otherSessions groups the agents of every other session, in the order of
// the server's list and of their windows' numbers.
func (m Model) otherSessions() [][]domain.WindowInfo {
	agents := slices.Clone(m.agents)
	slices.SortFunc(agents, func(a, b domain.WindowInfo) int {
		return cmp.Or(m.compareSessions(a.Session, b.Session), cmp.Compare(a.Window, b.Window))
	})
	var groups [][]domain.WindowInfo
	for _, w := range agents {
		if w.Session == m.snap.Session || !w.Agent.Active() {
			continue
		}
		i := slices.IndexFunc(groups, func(g []domain.WindowInfo) bool { return g[0].Session == w.Session })
		if i < 0 {
			groups = append(groups, nil)
			i = len(groups) - 1
		}
		groups[i] = append(groups[i], w)
	}
	return groups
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

// taskLook ticks off a finished subagent quietly, since it wants no one.
func taskLook(task domain.Task, m Model) agentLook {
	if task.Finished() {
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
	due := func(a domain.Agent) {
		if !a.Active() || a.Since.IsZero() {
			return
		}
		if at := ageChange(a.Since, now); next.IsZero() || at.Before(next) {
			next = at
		}
	}
	for _, w := range m.snap.Windows {
		due(w.Agent)
	}
	for _, w := range m.agents {
		if w.Session != m.snap.Session {
			due(w.Agent)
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
