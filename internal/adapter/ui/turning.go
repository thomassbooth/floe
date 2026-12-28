package ui

import (
	"slices"

	"github.com/thomassbooth/floe/internal/domain"
)

// turnFrom is for a window that the user leaves for another: what they type
// before the layout says so is not for it.
func (m *Model) turnFrom(w domain.WindowView) {
	m.turnedFrom = w.Pane
	m.leaveCopyMode(true)
}

// takesFocusFrom reports whether the keys go elsewhere than the focused window
// w after cmd.
func (m Model) takesFocusFrom(w domain.WindowView, cmd domain.Command) bool {
	switch cmd := cmd.(type) {
	case domain.FocusDirection:
		_, ok := domain.Neighbor(m.visible(), w.ID, cmd.Dir, func(domain.WindowID) int { return 0 })
		return ok
	case domain.CycleFocus:
		return len(m.visible()) > 1
	case domain.CycleSession:
		return len(m.sessions.Sessions) > 1
	case domain.SwitchSession:
		return cmd.ID != m.snap.Session
	case domain.ShowWindow:
		return cmd.Session != m.snap.Session || cmd.Window != w.ID
	case domain.FocusAgent:
		a, ok := m.nextAgent()
		return ok && a.paneAt() != paneAt{on: m.view, pane: w.Pane}
	case domain.RestoreMinimized:
		return slices.ContainsFunc(m.snap.Windows, func(o domain.WindowView) bool { return o.Page == m.snap.Page && o.Minimized })
	case domain.CyclePage:
		return slices.ContainsFunc(m.snap.Windows, func(o domain.WindowView) bool { return o.Page != m.snap.Page })
	case domain.MoveToPage:
		return (cmd.ID == 0 || cmd.ID == w.ID) && m.leavesPage(w, cmd.Page)
	case domain.NewWindow, domain.SplitWindow, domain.CloseWindow, domain.MinimizeWindow,
		domain.CreateSession, domain.KillSession:
		return true
	}
	return false
}

// leavesPage reports whether w goes to another page while the screen stays. It does not
// if there is no such page, and the screen goes along with the last window of a page.
func (m Model) leavesPage(w domain.WindowView, to domain.ToPage) bool {
	pages := map[domain.PageID]int{}
	for _, o := range m.snap.Windows {
		pages[o.Page]++
	}
	switch {
	case pages[w.Page] == 1:
		return false
	case to.New:
		return true
	case to.Of != 0:
		return slices.ContainsFunc(m.snap.Windows, func(o domain.WindowView) bool { return o.ID == to.Of && o.Page != w.Page })
	}
	return to.Delta%len(pages) != 0
}

func (m Model) visible() []domain.Placement {
	var out []domain.Placement
	for _, w := range m.snap.Windows {
		if m.snap.Shows(w) {
			out = append(out, domain.Placement{Window: w.ID, Frame: w.Frame})
		}
	}
	return out
}
