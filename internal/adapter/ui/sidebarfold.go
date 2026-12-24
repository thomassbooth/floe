package ui

import (
	"charm.land/lipgloss/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// folds are the headings of one machine that the user folded in the sidebar of
// this terminal.
type folds struct {
	machine  bool
	sessions map[domain.SessionID]bool
}

const (
	foldedArrow = "▸"
	openArrow   = "▾"
	// foldColumn is where the arrow of a heading is. The name past it has
	// clicks of its own.
	foldColumn = 0
)

// machineFolded is for the sidebar of several machines, as only that has
// headings of machines to open them again.
func (m Model) machineFolded(v *view) bool { return m.several() && v.folds.machine }

// foldable leaves out what has nothing to fold: agents, a machine that shows none
// and the sessions of a folded machine, which are there only for agents that
// show anyway.
func (m Model) foldable(at sidebarTarget) bool {
	switch {
	case at.window != 0:
		return false
	case at.session != 0:
		return !m.machineFolded(at.on)
	}
	return m.several() && m.troubleOf(at.on) == "" && len(m.sessionGroups(at.on)) > 0
}

func (m *Model) toggleFold(at sidebarTarget) {
	f := &at.on.folds
	if at.session == 0 {
		f.machine = !f.machine
	} else {
		f.sessions[at.session] = !f.sessions[at.session]
	}
}

// foldArrow is the first cell of a heading, blank if it does not fold.
func (m Model) foldArrow(at sidebarTarget) string {
	style := lipgloss.NewStyle().Background(m.theme.SidebarBg).Foreground(m.theme.BarDim)
	arrow := openArrow
	switch {
	case !m.foldable(at):
		arrow = " "
	case at.session == 0 && at.on.folds.machine, at.session != 0 && at.on.folds.sessions[at.session]:
		arrow = foldedArrow
	}
	return style.Render(arrow)
}

// unfolded returns the windows of a session that show, and how many are folded
// away. Folding hides neither who needs the user nor where the user is.
func (m Model) unfolded(v *view, g sessionGroup) (shown []domain.WindowView, away int) {
	if !m.machineFolded(v) && !v.folds.sessions[g.id] {
		return g.windows, 0
	}
	for _, w := range g.windows {
		if w.Focused || w.Agent.Attention() {
			shown = append(shown, w)
		}
	}
	return shown, len(g.windows) - len(shown)
}
