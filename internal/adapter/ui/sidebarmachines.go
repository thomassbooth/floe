package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// noAgents is said beside a machine that is connected but has none to list.
const noAgents = "no agents"

// sidebarLayout is shared by drawing and clicks, so a click always lands
// on the window drawn there.
func (m Model) sidebarLayout() sidebarView {
	height := m.statusBarRow()
	panel := m.sidebarStyle()
	blank := panel.Render(strings.Repeat(" ", sidebarWidth))
	rows := m.sidebarRows()
	v := sidebarView{rows: map[int]sidebarTarget{}}
	for _, r := range rows {
		if r.kind == rowSession {
			v.sessions = append(v.sessions, r.to)
		}
	}
	fitRows(rows, height-sidebarPadTop)

	for range sidebarPadTop {
		v.lines = append(v.lines, blank)
	}
	agents, machines := 0, 0
	gaps := gapsBefore(rows)
	for i, r := range rows {
		if r.show == 0 {
			switch {
			case r.kind == rowMachine:
				machines++
			case r.kind == rowAgent && !r.merged:
				agents++
			case r.kind == rowIdle:
				agents += r.stands
			}
			continue
		}
		if gaps[i] {
			v.lines = append(v.lines, blank)
		}
		lines := r.lines()
		if r.kind == rowIdle {
			lines = []string{m.idleLine(r.stands, r.digits)}
		}
		for _, l := range lines[:r.show] {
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

// idleLine is for n agents at rest that have no room for a line each.
func (m Model) idleLine(n, digits int) string {
	panel := m.sidebarStyle()
	left := panel.Render(strings.Repeat(" ", barMargin+digits+3))
	return fill(left+panel.Foreground(m.theme.BarDim).Render(fmt.Sprintf("%d idle", n)), "", panel)
}

func leftOut(agents, machines int) string {
	noun := "machines"
	if machines == 1 {
		noun = "machine"
	}
	switch {
	case agents > 0 && machines > 0:
		return fmt.Sprintf("  +%d more · %d %s", agents, machines, noun)
	case agents > 0:
		return fmt.Sprintf("  +%d more", agents)
	case machines > 0:
		return fmt.Sprintf("  +%d %s", machines, noun)
	}
	return ""
}

// sessionHeading names a session, in bold if it is the one on the screen, and its
// machine if that is not the one in front of the user.
func (m Model) sessionHeading(v *view, g sessionGroup) string {
	style := m.sidebarStyle().Foreground(m.theme.SidebarSession).Bold(v == m.view && g.id == m.snap.Session)
	if m.draggingSession(sidebarTarget{on: v, session: g.id}) {
		style = style.Background(m.theme.Accent).Foreground(m.theme.BadgeFg)
	}
	where := ""
	if machine := m.nameOf(v); machine != "" && !(v.id == "" && m.several()) {
		where = "on " + machine
		if lipgloss.Width(g.name)+lipgloss.Width(where) > headingRoom {
			where = "on " + withoutUser(machine)
		}
	}
	return m.sidebarHeading(g.name, where, style)
}

// machineLine is for a machine with no sessions to list. state says why.
func (m Model) machineLine(v *view, state string) string {
	name := m.nameOf(v)
	if lipgloss.Width(name)+lipgloss.Width(state) > headingRoom {
		name = withoutUser(name)
	}
	return m.sidebarHeading(name, state, m.sidebarStyle().Foreground(m.theme.BarDim))
}

const (
	headingGap = 2
	// headingRoom is for both sides of a heading.
	headingRoom = sidebarWidth - barMargin - 1 - headingGap
)

// sidebarHeading gives each side what the other leaves, and at least half.
func (m Model) sidebarHeading(name, right string, style lipgloss.Style) string {
	panel := m.sidebarStyle()
	left := headingRoom + headingGap
	if right != "" {
		left = max(headingRoom-lipgloss.Width(right), headingRoom/2)
		right = shorten(right, headingRoom-min(lipgloss.Width(name), left))
	}
	return fill(panel.Render(strings.Repeat(" ", barMargin))+style.Render(ansi.Truncate(name, left, "…")),
		panel.Foreground(m.theme.BarDim).Render(right)+panel.Render(" "), panel)
}
