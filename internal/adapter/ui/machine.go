package ui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Machine is where the sessions shown run.
type Machine struct {
	// Name is what the user calls it, or empty if they named none, which is
	// how floe on its own machine always was.
	Name string
	// Elsewhere is set if it is not the machine the UI runs on, so its files
	// and ports are not here.
	Elsewhere bool
}

// disconnected is said beside the machine's name while it does not answer.
// Color alone would not do.
const disconnected = "disconnected"

// fitMachine shortens a name to width, giving up the user in user@host first.
func fitMachine(name string, width int) string {
	if ansi.StringWidth(name) > width {
		name = name[strings.LastIndex(name, "@")+1:]
	}
	return ansi.Truncate(name, max(width, 0), "…")
}

const (
	// minMachineName is the least of a name that tells anything.
	minMachineName = 4
	// machineShare is the part of the status bar a name may take: one in so
	// many.
	machineShare = 4
)

// machineLabel leads the status bar. It is empty without a machine to name.
func (m Model) machineLabel(width int) string {
	if m.machine.Name == "" {
		return ""
	}
	chip := lipgloss.NewStyle().Background(m.theme.ActiveTabBg).Foreground(m.theme.BarFg)
	label := chip.Render(" " + fitMachine(m.machine.Name, max(width/machineShare, minMachineName)) + " ")
	if trouble := m.machineTrouble(); trouble != "" {
		label += chip.Foreground(m.theme.Error).Bold(true).Render(trouble + " ")
	}
	return label
}

// machineHeading is a line across the sidebar, unlike the headings of sessions
// below it.
func (m Model) machineHeading() string {
	panel := lipgloss.NewStyle().Background(m.theme.SidebarBg).Foreground(m.theme.SidebarFg)
	return m.ruledHeading(panel.Render(" "), m.machine.Name, m.troubleBeside(m.view), panel)
}

// troubleBeside is what goes at the end of the heading of a machine that is not
// connected, or "".
func (m Model) troubleBeside(v *view) string {
	trouble := m.troubleOf(v)
	if trouble == "" {
		return ""
	}
	return lipgloss.NewStyle().Background(m.theme.SidebarBg).Foreground(m.theme.Error).Bold(true).Render(trouble)
}

// ruledHeading has first in its first cell, and beside, if any, at the end of the
// line. Both are styled already.
func (m Model) ruledHeading(first, name, beside string, style lipgloss.Style) string {
	panel := lipgloss.NewStyle().Background(m.theme.SidebarBg).Foreground(m.theme.SidebarFg)
	rule := func(n int, fg color.Color) string {
		return panel.Foreground(fg).Render(strings.Repeat("─", max(n, 0)))
	}
	right := panel.Render(" ")
	if beside != "" {
		right = right + beside + right
	}
	// The spaces around the name, and at least one cell of the line.
	room := sidebarWidth - lipgloss.Width(right) - 3
	left := first + style.Render(fitMachine(name, room)+" ")
	return left + rule(sidebarWidth-lipgloss.Width(left)-lipgloss.Width(right), m.theme.BarDim) + right
}
