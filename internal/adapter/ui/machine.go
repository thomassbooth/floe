package ui

import (
	"strings"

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
		name = withoutUser(name)
	}
	return ansi.Truncate(name, max(width, 0), "…")
}

func withoutUser(name string) string { return name[strings.LastIndex(name, "@")+1:] }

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
