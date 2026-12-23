package ui

import (
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/theme"
)

// themePicker previews each theme on the whole screen as it moves.
type themePicker struct {
	themes   []theme.Theme
	selected int
	top      int
	original theme.Theme
}

func newThemePicker(themes []theme.Theme, current theme.Theme) *themePicker {
	p := &themePicker{themes: themes, original: current}
	for i, t := range p.themes {
		if t.Name == current.Name {
			p.selected = i
		}
	}
	return p
}

func (p *themePicker) key(m *Model, k domain.Key) (domain.Command, bool) {
	switch {
	case k.Code == domain.KeyUp || k.Code == 'k':
		p.selected = max(p.selected-1, 0)
	case k.Code == domain.KeyDown || k.Code == 'j':
		p.selected = min(p.selected+1, len(p.themes)-1)
	case k.Code == domain.KeyEnter:
		m.keepTheme(p.current())
		return nil, true
	case k.Code == domain.KeyEscape || k.Code == 'q':
		m.theme = p.original
		return nil, true
	}
	m.theme = p.current()
	return nil, false
}

// press cancels the picker, wherever the click lands.
func (p *themePicker) press(m *Model, _ domain.Point) (bool, bool) {
	m.theme = p.original
	return true, false
}

func (p *themePicker) current() theme.Theme {
	return p.themes[p.selected]
}

const themePickerHelp = "↑↓ preview · enter keep · esc cancel"

func (*themePicker) paste(string) {}

func (*themePicker) wheel() bool { return false }

// draw draws swatches as colored cells so they are one column wide in
// every terminal.
func (p *themePicker) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	area, t := m.snap.Area, m.theme
	room := area.H - 2 - 4 // the border, the heading and the help
	from, to, help := listWindow(p.top, p.selected, len(p.themes), room, themePickerHelp)
	p.top = from
	labelW := 0
	for _, th := range p.themes {
		labelW = max(labelW, lipgloss.Width(th.Label))
	}
	const swatchW = 4 * 2 // four colors, two cells each
	inner := max(labelW+4+swatchW+1, lipgloss.Width(help)+2)
	inner = min(inner, area.W-4)
	if inner < 16 || room < 1 {
		return nil, true
	}

	panel := lipgloss.NewStyle().Background(t.BarBg).Foreground(t.BarFg)
	selected := lipgloss.NewStyle().Background(t.Accent).Foreground(t.BadgeFg).Bold(true)

	rows := []string{
		panel.Bold(true).Foreground(t.Accent).Width(inner).Render(" Themes"),
		panel.Width(inner).Render(""),
	}
	for i, th := range p.themes[from:to] {
		marker := " "
		if th.Name == p.original.Name {
			marker = "●"
		}
		label := " " + marker + " " + th.Label
		label = ansi.Truncate(label, inner-swatchW-1, "…")
		gap := strings.Repeat(" ", max(inner-swatchW-1-lipgloss.Width(label), 0))
		style := panel
		if from+i == p.selected {
			style = selected
		}
		var swatches strings.Builder
		for _, c := range []color.Color{th.Accent, th.BarBg, th.BarFg, th.Error} {
			swatches.WriteString(lipgloss.NewStyle().Background(c).Render("  "))
		}
		rows = append(rows, style.Render(label+gap)+swatches.String()+style.Render(" "))
	}
	rows = append(rows,
		panel.Width(inner).Render(""),
		panel.Foreground(t.BarDim).Width(inner).Render(ansi.Truncate(" "+help, inner, "…")),
	)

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
