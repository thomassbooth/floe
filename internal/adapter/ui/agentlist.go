package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// agentList is the overlay that lists the coding agents in every session,
// those that want someone first, and shows the one picked.
type agentList struct {
	// selected is the pane of the agent picked, kept by pane so that the
	// pick stays put while the list changes under it.
	selected domain.PaneID
	// top is the first agent shown when they do not all fit.
	top int
}

func newAgentList(m *Model) *agentList {
	o := &agentList{}
	if items := sortAgents(m.agents); len(items) > 0 {
		o.selected = items[0].Pane
	}
	return o
}

// index returns where the picked agent is in items, or the first when it
// has gone.
func (o *agentList) index(items []domain.WindowInfo) int {
	return max(slices.IndexFunc(items, func(w domain.WindowInfo) bool { return w.Pane == o.selected }), 0)
}

func (o *agentList) key(m *Model, k domain.Key) (domain.Command, bool) {
	items := sortAgents(m.agents)
	i := o.index(items)
	switch {
	case k.Code == domain.KeyUp || k.Code == 'k':
		i--
	case k.Code == domain.KeyDown || k.Code == 'j':
		i++
	case k.Code == domain.KeyEnter && len(items) > 0:
		return show(items[i]), true
	case k.Code == domain.KeyEscape || k.Code == 'q':
		return nil, true
	}
	if len(items) > 0 {
		o.selected = items[min(max(i, 0), len(items)-1)].Pane
	}
	return nil, false
}

// show is the command that brings an agent's window up.
func show(w domain.WindowInfo) domain.Command {
	return domain.ShowWindow{Session: w.Session, Window: w.Window}
}

// press shows the agent clicked on. A click outside the list closes it.
func (o *agentList) press(m *Model, p domain.Point) (bool, bool) {
	v := o.layout(*m)
	if !v.box.Contains(p.X, p.Y) {
		return true, false
	}
	if i, ok := v.rows[p.Y]; ok {
		w := v.items[i]
		o.selected = w.Pane
		m.apply(show(w))
		return true, false
	}
	return false, false
}

const (
	agentListHelp  = "↑↓ select · enter show · esc close"
	agentListEmpty = "No coding agents are running."
	// maxAgentTarget and maxAgentName are the most columns the
	// session:window and the name of an agent take in the list.
	maxAgentTarget = 20
	maxAgentName   = 32
	// minAgentList is the narrowest the list is drawn inside its border,
	// so that a short list still reads as a panel.
	minAgentList = 48
)

// agentListView is the list as laid out on screen: the box with its
// border, the text inside it, and which agent each screen row shows.
type agentListView struct {
	box   domain.Rect
	lines []string
	items []domain.WindowInfo
	rows  map[int]int
}

// layout works out the list for the screen. Drawing and clicks both use
// it, so a click always lands on the agent drawn there.
func (o *agentList) layout(m Model) agentListView {
	area, t := m.snap.Area, m.theme
	items := sortAgents(m.agents)
	v := agentListView{items: items, rows: map[int]int{}}
	sel := o.index(items)
	if len(items) > 0 {
		o.selected = items[sel].Pane
	}
	now := m.now()

	// Column widths, then the name gives way when the screen is narrow.
	statusW, targetW, nameW, ageW := 0, 0, 0, 0
	for _, w := range items {
		statusW = max(statusW, lipgloss.Width(w.Agent.Status()))
		targetW = max(targetW, min(lipgloss.Width(w.Target()), maxAgentTarget))
		nameW = max(nameW, min(lipgloss.Width(agentListName(w)), maxAgentName))
		ageW = max(ageW, lipgloss.Width(agentAge(w.Agent.Since, now)))
	}
	rowW := 1 + 1 + 1 + statusW + 2 + targetW + 2 + nameW + 2 + ageW + 1
	inner := max(rowW, lipgloss.Width(agentListHelp)+2, minAgentList)
	inner = min(inner, area.W-4)
	if inner < 16 || area.H < 7 {
		return v
	}
	// The name takes up any room left, so the times line up at the right,
	// and gives way first when there is too little.
	nameW = max(nameW+inner-rowW, 4)

	panel := lipgloss.NewStyle().Background(t.BarBg).Foreground(t.BarFg)
	dim := panel.Foreground(t.BarDim)
	selected := lipgloss.NewStyle().Background(t.Accent).Foreground(t.BadgeFg).Bold(true)
	pad := func(s string, w int) string {
		s = ansi.Truncate(s, w, "…")
		return s + strings.Repeat(" ", max(w-lipgloss.Width(s), 0))
	}
	// finish fills a line out to the panel's width in its background.
	finish := func(s string, bg lipgloss.Style) string {
		s = ansi.Truncate(s, inner, "…")
		return s + bg.Render(strings.Repeat(" ", max(inner-lipgloss.Width(s), 0)))
	}

	// Each agent takes a line, and a blocked one with a question a second
	// line for it, under its window.
	type entry struct{ lines []string }
	entries := make([]entry, len(items))
	for i, w := range items {
		look, _ := lookOf(w.Agent, t)
		base, marker, status, name := panel, panel.Foreground(look.color).Bold(look.bold), panel.Foreground(look.color), panel
		kind, message := dim, panel.Foreground(t.Warn)
		if i == sel {
			base, marker, status, name, kind, message = selected, selected, selected, selected, selected, selected
		}
		label, kindText := agentListLabel(w)
		nameCell := name.Render(ansi.Truncate(label, nameW, "…"))
		if kindText != "" && lipgloss.Width(label) < nameW {
			nameCell += kind.Render(ansi.Truncate(" · "+kindText, nameW-lipgloss.Width(label), "…"))
		}
		nameCell += base.Render(strings.Repeat(" ", max(nameW-lipgloss.Width(nameCell), 0)))
		age := agentAge(w.Agent.Since, now)
		line := base.Render(" ") + marker.Render(look.marker) + base.Render(" ") +
			status.Render(pad(w.Agent.Status(), statusW)) + base.Render("  ") +
			base.Render(pad(w.Target(), targetW)) + base.Render("  ") +
			nameCell + base.Render("  ") +
			kind.Render(strings.Repeat(" ", ageW-lipgloss.Width(age))+age) + base.Render(" ")
		e := entry{lines: []string{finish(line, base)}}
		if w.Agent.State == domain.AgentBlocked && w.Agent.Message != "" {
			indent := 1 + 1 + 1 + statusW + 2
			text := ansi.Truncate(w.Agent.Message, max(inner-indent-1, 1), "…")
			e.lines = append(e.lines, finish(base.Render(strings.Repeat(" ", indent))+message.Render(text), base))
		}
		entries[i] = e
	}

	// Keep the picked agent in view when they do not all fit.
	room := area.H - 2 - 4 // the border, the heading and the help
	fits := func(top, last int) bool {
		n := 0
		for i := top; i <= last; i++ {
			n += len(entries[i].lines)
		}
		return n <= room
	}
	o.top = min(o.top, sel)
	for o.top < sel && !fits(o.top, sel) {
		o.top++
	}

	heading := " Agents"
	if n := len(items); n > 0 {
		heading += fmt.Sprintf(" · %d", n)
	}
	v.lines = []string{
		finish(panel.Bold(true).Foreground(t.Accent).Render(heading), panel),
		finish("", panel),
	}
	firstRow := 1 + len(v.lines) // below the border and the heading
	if len(items) == 0 {
		v.lines = append(v.lines, finish(dim.Render(" "+agentListEmpty), panel))
	}
	used, shown := 0, 0
	for i := o.top; i < len(entries); i++ {
		if used+len(entries[i].lines) > room {
			break
		}
		for range entries[i].lines {
			v.rows[firstRow+used] = i
			used++
		}
		shown++
		v.lines = append(v.lines, entries[i].lines...)
	}
	help := agentListHelp
	switch hidden := len(items) - shown; {
	case len(items) == 0:
		help = "esc close"
	case hidden > 0:
		help = fmt.Sprintf("%d more · %s", hidden, help)
	}
	v.lines = append(v.lines, finish("", panel), finish(dim.Render(" "+help), panel))

	w, h := inner+2, len(v.lines)+2
	h = min(h, area.H)
	v.box = domain.Rect{X: area.X + (area.W-w)/2, Y: area.Y + (area.H-h)/2, W: w, H: h}
	rows := make(map[int]int, len(v.rows))
	for r, i := range v.rows {
		rows[v.box.Y+r] = i
	}
	v.rows = rows
	return v
}

// agentListLabel names an agent's window in the list, and gives its kind
// as well when the name does not already say it.
func agentListLabel(w domain.WindowInfo) (label, kind string) {
	label = w.Label
	if label == "" {
		label = agentName(w)
	}
	if w.Agent.Kind != "" && !strings.Contains(strings.ToLower(label), strings.ToLower(w.Agent.Kind)) {
		kind = w.Agent.Kind
	}
	return label, kind
}

// agentListName is the whole name column of an agent, for its width.
func agentListName(w domain.WindowInfo) string {
	label, kind := agentListLabel(w)
	if kind == "" {
		return label
	}
	return label + " · " + kind
}

// draw renders the list centered over the windows.
func (o *agentList) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	v := o.layout(m)
	if v.box.Empty() {
		return nil, true
	}
	t := m.theme
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Accent).
		BorderBackground(t.BarBg).
		Render(strings.Join(v.lines, "\n"))
	uv.NewStyledString(box).Draw(scr, uv.Rect(v.box.X, v.box.Y, v.box.W, v.box.H))
	return nil, true
}
