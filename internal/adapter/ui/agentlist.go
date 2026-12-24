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

// agentList is the overlay that lists the coding agents in every session.
type agentList struct {
	// selected is kept by pane so the pick stays put while the list
	// changes under it.
	selected paneAt
	top      int
}

type paneAt struct {
	on   *view
	pane domain.PaneID
}

func (a agentAt) paneAt() paneAt { return paneAt{on: a.on, pane: a.Pane} }

func newAgentList(m *Model) *agentList {
	o := &agentList{}
	if items := sortAgents(m.allAgents()); len(items) > 0 {
		o.selected = items[0].paneAt()
	}
	return o
}

// index falls back to the first when the picked agent has gone.
func (o *agentList) index(items []agentAt) int {
	return max(slices.IndexFunc(items, func(a agentAt) bool { return a.paneAt() == o.selected }), 0)
}

func (o *agentList) key(m *Model, k domain.Key) (domain.Command, bool) {
	items := sortAgents(m.allAgents())
	i := o.index(items)
	switch {
	case k.Code == domain.KeyUp || k.Code == 'k':
		i--
	case k.Code == domain.KeyDown || k.Code == 'j':
		i++
	case k.Code == domain.KeyEnter && len(items) > 0:
		m.later = append(m.later, m.goToAgent(items[i]))
		return nil, true
	case k.Code == domain.KeyEscape || k.Code == 'q':
		return nil, true
	}
	if len(items) > 0 {
		o.selected = items[min(max(i, 0), len(items)-1)].paneAt()
	}
	return nil, false
}

// press closes the list on a click outside it.
func (o *agentList) press(m *Model, p domain.Point) (bool, bool) {
	v := o.layout(*m)
	if !v.box.Contains(p.X, p.Y) {
		return true, false
	}
	if i, ok := v.rows[p.Y]; ok {
		a := v.items[i]
		o.selected = a.paneAt()
		m.countClick(p) // for clickedAway
		m.later = append(m.later, m.goToAgent(a))
		return true, false
	}
	return false, false
}

const (
	agentListHelp  = "↑↓ select · enter show · esc close"
	agentListEmpty = "No coding agents are running."
	maxAgentTarget = 20
	maxAgentName   = 32
	// maxAgentMachine is for the column that names the machine.
	maxAgentMachine = 16
	// minAgentList keeps a short list reading as a panel.
	minAgentList = 48
)

// agentListView maps each screen row to the agent it shows.
type agentListView struct {
	panel listBox
	box   domain.Rect
	lines []string
	items []agentAt
	rows  map[int]int
}

// layout is shared by drawing and clicks, so a click always lands on the
// agent drawn there.
func (o *agentList) layout(m Model) agentListView {
	t := m.theme
	items := sortAgents(m.allAgents())
	v := agentListView{items: items, rows: map[int]int{}}
	sel := o.index(items)
	if len(items) > 0 {
		o.selected = items[sel].paneAt()
	}
	now := m.now()

	statusW, targetW, machineW, nameW, ageW := 0, 0, 0, 0, 0
	for _, w := range items {
		statusW = max(statusW, lipgloss.Width(w.Agent.Status()))
		targetW = max(targetW, min(lipgloss.Width(w.Target()), maxAgentTarget))
		nameW = max(nameW, min(lipgloss.Width(agentListName(w.WindowInfo)), maxAgentName))
		ageW = max(ageW, lipgloss.Width(agentAge(w.since(), now)))
		if m.several() {
			machineW = max(machineW, min(lipgloss.Width(m.nameOf(w.on)), maxAgentMachine))
		}
	}
	rowW := 1 + 1 + 1 + statusW + 2 + targetW + 2 + nameW + 2 + ageW + 1
	if machineW > 0 {
		rowW += machineW + 2
	}
	lineCount := 0
	for _, w := range items {
		lineCount += agentListLines(w.WindowInfo)
	}
	box := m.newListBox(max(lineCount, 1))
	box.narrow(max(rowW, minAgentList), agentListHelp)
	inner, room := box.inner, box.room
	// The name takes any room left, so the times line up at the right, and
	// gives way first when there is too little.
	const minName = 4
	short := rowW-nameW+minName > inner
	if short {
		// Then the status goes, which the marker shows too.
		rowW -= statusW + 2
	}
	nameW = max(nameW+inner-rowW, minName)

	panel := lipgloss.NewStyle().Background(t.BarBg).Foreground(t.BarFg)
	dim := panel.Foreground(t.BarDim)
	selected := lipgloss.NewStyle().Background(t.Accent).Foreground(t.BadgeFg).Bold(true)
	pad := func(s string, w int) string {
		s = ansi.Truncate(s, w, "…")
		return s + strings.Repeat(" ", max(w-lipgloss.Width(s), 0))
	}
	finish := func(s string, bg lipgloss.Style) string {
		s = ansi.Truncate(s, inner, "…")
		return s + bg.Render(strings.Repeat(" ", max(inner-lipgloss.Width(s), 0)))
	}

	type entry struct{ lines []string }
	entries := make([]entry, len(items))
	for i, w := range items {
		look, _ := lookOf(w.Agent, t)
		base, marker, status, name := panel, panel.Foreground(look.color).Bold(look.bold), panel.Foreground(look.color), panel
		kind, message := dim, panel.Foreground(look.color)
		if i == sel {
			base, marker, status, name, kind, message = selected, selected, selected, selected, selected, selected
		}
		label, kindText := agentListLabel(w.WindowInfo)
		nameCell := name.Render(ansi.Truncate(label, nameW, "…"))
		if kindText != "" && lipgloss.Width(label) < nameW {
			nameCell += kind.Render(ansi.Truncate(" · "+kindText, nameW-lipgloss.Width(label), "…"))
		}
		nameCell += base.Render(strings.Repeat(" ", max(nameW-lipgloss.Width(nameCell), 0)))
		age := agentAge(w.since(), now)
		line := base.Render(" ") + marker.Render(look.marker) + base.Render(" ")
		if !short {
			line += status.Render(pad(w.Agent.Status(), statusW)) + base.Render("  ")
		}
		if machineW > 0 {
			line += kind.Render(pad(fitMachine(m.nameOf(w.on), machineW), machineW)) + base.Render("  ")
		}
		line += base.Render(pad(w.Target(), targetW)) + base.Render("  ") +
			nameCell + base.Render("  ") +
			kind.Render(strings.Repeat(" ", ageW-lipgloss.Width(age))+age) + base.Render(" ")
		e := entry{lines: []string{finish(line, base)}}
		if agentListLines(w.WindowInfo) > 1 && room > 1 {
			indent := 1 + 1 + 1
			if !short {
				indent += statusW + 2
			}
			text := ansi.Truncate(w.Agent.Message, max(inner-indent-1, 1), "…")
			e.lines = append(e.lines, finish(base.Render(strings.Repeat(" ", indent))+message.Render(text), base))
		}
		entries[i] = e
	}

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
	// A list with room again, on a screen that grew, fills it.
	for o.top > 0 && fits(o.top-1, len(entries)-1) {
		o.top--
	}

	heading := "Agents"
	if n := len(items); n > 0 {
		heading += fmt.Sprintf(" · %d", n)
	}
	var rows []string
	if len(items) == 0 {
		rows = append(rows, finish(dim.Render(" "+agentListEmpty), panel))
	}
	agentAt := make(map[int]int) // by place in rows
	used, shown := 0, 0
	for i := o.top; i < len(entries); i++ {
		if used+len(entries[i].lines) > room {
			break
		}
		for range entries[i].lines {
			agentAt[used] = i
			used++
		}
		shown++
		rows = append(rows, entries[i].lines...)
	}
	help := agentListHelp
	switch hidden := len(items) - shown; {
	case len(items) == 0:
		help = "esc close"
	case hidden > 0:
		help = fmt.Sprintf("%d more · %s", hidden, help)
	}
	lines, firstRow := box.lines(heading, rows, help)
	v.lines, v.panel, v.box = lines, box, box.place(lines)
	for r, i := range agentAt {
		v.rows[v.box.Y+firstRow+r] = i
	}
	return v
}

// agentListLines is how many lines an agent takes: a blocked one's question, or
// why one failed, goes on a second.
func agentListLines(w domain.WindowInfo) int {
	if w.Agent.Message != "" {
		return 2
	}
	return 1
}

// agentListLabel gives the kind only when the label does not already say it.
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

// agentListName is the whole name column, for its width.
func agentListName(w domain.WindowInfo) string {
	label, kind := agentListLabel(w)
	if kind == "" {
		return label
	}
	return label + " · " + kind
}

func (*agentList) paste(string) {}

func (*agentList) wheel() bool { return false }

func (o *agentList) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	v := o.layout(m)
	v.panel.draw(scr, v.lines)
	return nil, true
}
