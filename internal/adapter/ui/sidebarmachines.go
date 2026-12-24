package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// machineRow is a heading or an agent in the sidebar of several machines.
type machineRow struct {
	lines []string
	to    sidebarTarget
	// machine and session are the places of the headings it goes under.
	machine, session int
	agent            domain.Agent
	focused          bool
	// open is set for the heading of the machine on the screen.
	open bool
	// away is how many agents are folded away under a heading.
	away int
	// show is how many of the lines show.
	show int
}

func (r machineRow) isMachine() bool { return r.to.session == 0 }
func (r machineRow) isAgent() bool   { return r.to.window != 0 }

const (
	// briefEntry is the lines of an agent without its subagents.
	briefEntry = 2
	// bareShare is the part of a sidebar that is too small, one in so many,
	// that headings of machines without agents may take before agents that need
	// no one.
	bareShare = 4
)

// machinesLayout lists the agents of every machine, each under its heading.
func (m Model) machinesLayout() sidebarView {
	height := m.statusBarRow()
	panel := lipgloss.NewStyle().Background(m.theme.SidebarBg).Foreground(m.theme.SidebarFg)
	blank := panel.Render(strings.Repeat(" ", sidebarWidth))
	rows := m.machineSidebarRows(height < sidebarMinHeading)
	v := sidebarView{rows: map[int]sidebarTarget{}}
	for _, r := range rows {
		if r.to.isSession() {
			v.sessions = append(v.sessions, r.to)
		}
	}
	fitRows(rows, height-sidebarPadTop, height < sidebarMinHeading)

	for range sidebarPadTop {
		v.lines = append(v.lines, blank)
	}
	agents, machines := 0, 0
	for i, r := range rows {
		if r.show == 0 {
			switch {
			case r.isAgent():
				agents++
			case r.isMachine() && len(r.lines) > 0:
				machines++
			}
			agents += r.away
			continue
		}
		if gapBefore(rows, i) {
			v.lines = append(v.lines, blank)
		}
		for _, l := range r.lines[:r.show] {
			v.rows[len(v.lines)] = r.to
			v.lines = append(v.lines, l)
		}
	}
	for len(v.lines) < height {
		v.lines = append(v.lines, blank)
	}
	v.lines = v.lines[:max(height, 0)]
	if more := leftOut(agents, machines); more != "" && height > 0 {
		v.lines[height-1] = fill(panel.Foreground(m.theme.BarDim).Render(more), "", panel)
		delete(v.rows, height-1)
	}
	return v
}

func leftOut(agents, machines int) string {
	noun := "machines"
	if machines == 1 {
		noun = "machine"
	}
	switch {
	case agents > 0 && machines > 0:
		return fmt.Sprintf(" +%d more · %d %s", agents, machines, noun)
	case agents > 0:
		return fmt.Sprintf(" +%d more", agents)
	case machines > 0:
		return fmt.Sprintf(" +%d %s", machines, noun)
	}
	return ""
}

// machineSidebarRows has nothing of the agents of a machine that is not
// connected. On a low screen the open machine goes unnamed if it is the first:
// further down, its agents would seem to be on the one above.
func (m Model) machineSidebarRows(low bool) []machineRow {
	var rows []machineRow
	for _, v := range m.around() {
		machine := len(rows)
		head := machineRow{to: sidebarTarget{on: v}, machine: machine, session: machine, open: v == m.view}
		if !low || v != m.view || machine > 0 || m.machineFolded(v) {
			head.lines = []string{m.headingOf(v)}
		}
		rows = append(rows, head)
		if m.troubleOf(v) != "" {
			continue
		}
		now := m.now().Add(v.clockAhead)
		for _, g := range m.sessionGroups(v) {
			windows, away := m.unfolded(v, g)
			if len(windows) == 0 && m.machineFolded(v) {
				rows[machine].away += away
				continue
			}
			session := len(rows)
			to := sidebarTarget{on: v, session: g.id}
			rows = append(rows, machineRow{lines: []string{m.sessionHeading(v, g)}, to: to, machine: machine, session: session, away: away})
			for _, w := range windows {
				to.window = w.ID
				// The time orders those that need someone.
				w.Agent.Since = agentAt{on: v, WindowInfo: domain.WindowInfo{Agent: w.Agent}}.since()
				shown := w
				if !w.Agent.Since.IsZero() {
					shown.Agent.Since = w.Agent.Since.Add(v.clockAhead)
				}
				rows = append(rows, machineRow{
					lines: m.sidebarEntry(shown, now), to: to, machine: machine, session: session,
					agent: w.Agent, focused: w.Focused,
				})
			}
		}
	}
	return rows
}

// gapBefore keeps machines apart, but not those with nothing below them.
func gapBefore(rows []machineRow, i int) bool {
	if !rows[i].isMachine() {
		return false
	}
	last := -1
	for j := range i {
		if rows[j].show > 0 {
			last = j
		}
	}
	if last < 0 {
		return false
	}
	below := func(r machineRow) bool { return !r.isMachine() && r.show > 0 && r.machine == i }
	return !rows[last].isMachine() || slices.ContainsFunc(rows, below)
}

func rowsHigh(rows []machineRow) int {
	n := 0
	for i, r := range rows {
		n += r.show
		if r.show > 0 && gapBefore(rows, i) {
			n++
		}
	}
	return n
}

// fitRows decides what shows in room lines. If not all does, the last line is
// left to say so. The open machine keeps its heading, then come agents that need
// someone, the focused one, a few machines without agents and all others from
// the top. An agent never shows without the headings that say where it is.
func fitRows(rows []machineRow, room int, low bool) {
	for i := range rows {
		rows[i].show = len(rows[i].lines)
	}
	if rowsHigh(rows) <= room {
		return
	}
	for i := range rows {
		rows[i].show = 0
	}
	room--
	// take shows n lines of a row, if there is room for them.
	take := func(i, n int) bool {
		var before [3]int
		at := [3]int{rows[i].machine, rows[i].session, i}
		for k, j := range at {
			before[k] = rows[j].show
		}
		rows[at[0]].show = len(rows[at[0]].lines)
		rows[at[1]].show = len(rows[at[1]].lines)
		rows[i].show = max(rows[i].show, min(n, len(rows[i].lines)))
		if rowsHigh(rows) <= room {
			return true
		}
		for k, j := range at {
			rows[j].show = before[k]
		}
		return false
	}

	var first, bare []int
	for i, r := range rows {
		switch {
		case r.isAgent() && (r.agent.Attention() || r.focused):
			first = append(first, i)
		case r.isMachine() && !slices.ContainsFunc(rows, func(o machineRow) bool { return o.isAgent() && o.machine == i }):
			bare = append(bare, i)
		}
	}
	slices.SortStableFunc(first, func(a, b int) int {
		x, y := rows[a].agent, rows[b].agent
		if x.Attention() != y.Attention() {
			return cmp.Compare(btoi(y.Attention()), btoi(x.Attention()))
		}
		return cmp.Or(cmp.Compare(agentRank(x), agentRank(y)), x.Since.Compare(y.Since))
	})
	if i := slices.IndexFunc(rows, func(r machineRow) bool { return r.open }); i >= 0 && !low {
		take(i, 1)
	}
	for _, i := range first {
		take(i, briefEntry)
	}
	for _, i := range first {
		if rows[i].show > 0 {
			take(i, len(rows[i].lines))
		}
	}
	if low {
		bare = nil
	}
	some := min(len(bare), room/bareShare)
	for _, i := range bare[:some] {
		take(i, 1)
	}
	for i, r := range rows {
		// A heading with agents folded away says something on its own.
		if (r.isAgent() || !r.isMachine() && r.away > 0) && r.show == 0 {
			take(i, len(r.lines))
		}
	}
	for _, i := range bare[some:] {
		take(i, 1)
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// headingOf names a machine on a line across the sidebar. The open one stands
// out.
func (m Model) headingOf(v *view) string {
	name := lipgloss.NewStyle().Background(m.theme.SidebarBg).Foreground(m.theme.SidebarFg)
	if v == m.view {
		name = name.Foreground(m.theme.Accent).Bold(true)
	}
	beside := m.troubleBeside(v)
	if beside == "" && m.machineFolded(v) {
		var counts agentCounts
		for _, g := range m.sessionGroups(v) {
			counts = counts.plus(g.counts)
		}
		beside = counts.render(lipgloss.NewStyle().Background(m.theme.SidebarBg), m.theme, false)
	}
	return m.ruledHeading(m.foldArrow(sidebarTarget{on: v}), m.nameOf(v), beside, name)
}
