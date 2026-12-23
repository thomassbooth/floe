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

type switcher struct {
	selected int
	top      int
}

func newSwitcher(list domain.SessionsChanged) *switcher {
	s := &switcher{}
	for i, info := range list.Sessions {
		if info.ID == list.Current {
			s.selected = i
		}
	}
	return s
}

func (s *switcher) key(m *Model, k domain.Key) (domain.Command, bool) {
	sessions := m.sessions.Sessions
	s.clamp(len(sessions))
	switch {
	case k.Code == domain.KeyUp || k.Code == 'k':
		s.selected = max(s.selected-1, 0)
	case k.Code == domain.KeyDown || k.Code == 'j':
		s.selected = min(s.selected+1, len(sessions)-1)
	case k.Code == domain.KeyEnter && len(sessions) > 0:
		return domain.SwitchSession{ID: sessions[s.selected].ID}, true
	case k.Code == 'n':
		return domain.CreateSession{}, true
	case k.Code == 'x' && len(sessions) > 0:
		return domain.KillSession{ID: sessions[s.selected].ID}, false
	case k.Code == domain.KeyEscape || k.Code == 'q':
		return nil, true
	}
	return nil, false
}

// follow keeps the same session selected when the list changes, so enter
// or x never acts on one that just moved into its place.
func (s *switcher) follow(old, list []domain.SessionInfo) {
	if s.selected >= len(old) {
		return
	}
	id := old[s.selected].ID
	if i := slices.IndexFunc(list, func(info domain.SessionInfo) bool { return info.ID == id }); i >= 0 {
		s.selected = i
	}
}

func (s *switcher) clamp(n int) {
	s.selected = min(max(s.selected, 0), max(n-1, 0))
}

const switcherHelp = "↑↓ select · enter switch · n new · x kill · esc close"

func (s *switcher) press(*Model, domain.Point) (bool, bool) {
	return true, false
}

func (*switcher) paste(string) {}

func (*switcher) wheel() bool { return false }

func (s *switcher) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	area, list, t := m.snap.Area, m.sessions, m.theme
	s.clamp(len(list.Sessions))
	room := area.H - 2 - 4 // the border, the heading and the help
	from, to, help := listWindow(s.top, s.selected, len(list.Sessions), room, switcherHelp)
	s.top = from

	windows := func(info domain.SessionInfo) string {
		if info.Windows == 1 {
			return "1 window"
		}
		return fmt.Sprintf("%d windows", info.Windows)
	}
	plain := lipgloss.NewStyle().Background(t.BarBg).Foreground(t.BarFg)
	nameWidth, windowsWidth, agentsWidth := 4, 0, 0
	for _, info := range list.Sessions {
		nameWidth = max(nameWidth, lipgloss.Width(info.Name))
		windowsWidth = max(windowsWidth, lipgloss.Width(windows(info)))
		agentsWidth = max(agentsWidth, lipgloss.Width(countAgents(m.agents, info.ID).render(plain, t, true)))
	}
	if agentsWidth > 0 {
		agentsWidth += 2
	}
	inner := max(3+nameWidth+2+windowsWidth+agentsWidth+1, nameWidth+20, lipgloss.Width(help)+2)
	inner = min(inner, area.W-4)
	if inner < 10 || room < 1 {
		return nil, true
	}

	panel := plain.Width(inner)
	dim := panel.Foreground(t.BarDim)
	highlight := lipgloss.NewStyle().Background(t.Accent).Foreground(t.BadgeFg).Bold(true)

	rows := []string{
		panel.Bold(true).Foreground(t.Accent).Render(" Sessions"),
		panel.Render(""),
	}
	for i, info := range list.Sessions[from:to] {
		chosen := from+i == s.selected
		marker := " "
		if info.ID == list.Current {
			marker = "●"
		}
		base := plain
		if chosen {
			base = highlight
		}
		line := base.Render(fmt.Sprintf(" %s %-*s  %-*s", marker, nameWidth, info.Name, windowsWidth, windows(info)))
		if counts := countAgents(m.agents, info.ID).render(base, t, chosen); counts != "" {
			line += base.Render("  ") + counts
		}
		line = ansi.Truncate(line, inner, "…")
		rows = append(rows, line+base.Render(strings.Repeat(" ", max(inner-lipgloss.Width(line), 0))))
	}
	rows = append(rows, panel.Render(""), dim.Render(ansi.Truncate(" "+help, inner, "…")))

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Accent).
		BorderBackground(t.BarBg).
		Render(strings.Join(rows, "\n"))

	w, h := lipgloss.Width(box), lipgloss.Height(box)
	x := area.X + (area.W-w)/2
	y := area.Y + (area.H-h)/2
	uv.NewStyledString(box).Draw(scr, uv.Rect(x, y, w, h))
	return nil, true
}
