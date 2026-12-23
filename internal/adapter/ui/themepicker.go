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
	t := m.theme
	labelW := 0
	for _, th := range p.themes {
		labelW = max(labelW, lipgloss.Width(th.Label))
	}
	swatchW := 4 * 2 // four colors, two cells each
	box := m.newListBox(len(p.themes))
	from, to, help := box.window(p.top, p.selected, len(p.themes), themePickerHelp)
	p.top = from
	box.narrow(labelW+4+swatchW+1, help)
	inner := box.inner
	swatched := inner >= minFramedList
	if !swatched {
		swatchW = 0 // the names need the room
	}

	panel := lipgloss.NewStyle().Background(t.BarBg).Foreground(t.BarFg)
	selected := lipgloss.NewStyle().Background(t.Accent).Foreground(t.BadgeFg).Bold(true)

	var rows []string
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
		if swatched {
			for _, c := range []color.Color{th.Accent, th.BarBg, th.BarFg, th.Error} {
				swatches.WriteString(lipgloss.NewStyle().Background(c).Render("  "))
			}
		}
		rows = append(rows, style.Render(label+gap)+swatches.String()+style.Render(" "))
	}
	lines, _ := box.lines("Themes", rows, help)
	box.draw(scr, lines)
	return nil, true
}
