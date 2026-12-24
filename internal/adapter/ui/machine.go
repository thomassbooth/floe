package ui

import (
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
	bar := m.barStyle()
	label := bar.Render(strings.Repeat(" ", barMargin) + fitMachine(m.machine.Name, max(width/machineShare, minMachineName)))
	if trouble := m.machineTrouble(); trouble != "" {
		label += bar.Foreground(m.theme.Error).Bold(true).Render(" " + trouble)
	}
	return label + bar.Render(" ")
}

// machineHeading is a line across the sidebar, unlike the headings of sessions
// below it.
func (m Model) machineHeading() string {
	return m.ruledHeading(m.machine.Name, m.machineTrouble(), m.sidebarStyle().Bold(true))
}

func (m Model) ruledHeading(name, trouble string, style lipgloss.Style) string {
	panel := m.sidebarStyle()
	right := panel.Render(" ")
	if trouble != "" {
		right = panel.Render(" " + trouble + " ")
	}
	margin := panel.Render(strings.Repeat(" ", barMargin))
	// A space after the name, and at least one cell of the line.
	room := sidebarWidth - barMargin - lipgloss.Width(right) - 2
	left := margin + style.Render(fitMachine(name, room)) + panel.Render(" ")
	rule := strings.Repeat("─", max(sidebarWidth-lipgloss.Width(left)-lipgloss.Width(right), 0))
	return left + panel.Foreground(m.theme.Border).Render(rule) + right
}
