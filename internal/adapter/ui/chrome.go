package ui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/theme"
)

// barMargin keeps the text of the status bar and the sidebar off the edges of
// the screen, in line with the titles of windows.
const barMargin = 2

// ground is behind the status bar and the sidebar: the terminal's own
// background, unless the theme was made for the other kind and its text could
// not be read there.
func (m Model) ground() color.Color {
	if m.suits() {
		return lipgloss.NoColor{}
	}
	return m.theme.BarBg
}

func (m Model) suits() bool { return !m.groundKnown || m.groundDark == m.theme.Dark }

func (m Model) barStyle() lipgloss.Style {
	return lipgloss.NewStyle().Background(m.ground()).Foreground(m.theme.BarFg)
}

func (m Model) sidebarStyle() lipgloss.Style {
	bg := m.theme.SidebarBg
	if bg == nil {
		bg = m.ground()
	}
	return lipgloss.NewStyle().Background(bg).Foreground(m.theme.SidebarFg)
}

// ink is for the title of the focused window, which has the terminal's
// background whatever the theme.
func (m Model) ink() color.Color {
	if m.suits() {
		return m.theme.BarFg
	}
	return m.theme.Accent
}

func panelStyle(t theme.Theme) lipgloss.Style {
	return lipgloss.NewStyle().Background(t.PanelBg).Foreground(t.BarFg)
}

// selectedStyle is for the selected row of a popup.
func selectedStyle(t theme.Theme) lipgloss.Style {
	return lipgloss.NewStyle().Background(t.ActiveTabBg).Foreground(t.BarFg).Bold(true)
}

// dimmed reports whether what is open wants the rest of the screen out of the
// way. The themes are previewed on it, a prompt can be about it, a question is
// often about what a window shows, and a page covers it.
func (m Model) dimmed() bool {
	switch m.overlay.(type) {
	case nil:
		return m.keys.Mode() == input.Prefix
	case *prompt, *searchPrompt, *themePicker, *answerSheet, *pastPage:
		return false
	}
	return true
}

// dimCanvas drops bold, since some terminals make bold faint text brighter.
func dimCanvas(canvas *lipgloss.Canvas) {
	for y := range canvas.Height() {
		for x := range canvas.Width() {
			c := canvas.CellAt(x, y)
			if c == nil || c.Content == "" || c.Content == " " {
				continue
			}
			c.Style.Attrs = c.Style.Attrs&^uv.AttrBold | uv.AttrFaint
		}
	}
}

// shorten cuts the middle out of names, as many differ only at the end.
func shorten(s string, width int) string {
	w := ansi.StringWidth(s)
	if w <= width {
		return s
	}
	if width < 5 {
		return ansi.Truncate(s, max(width, 0), "…")
	}
	head := (width - 1) / 2
	tail := width - 1 - head
	return ansi.Truncate(s, head, "") + "…" + ansi.TruncateLeft(s, w-tail, "")
}

// pad makes s exactly width wide.
func pad(s string, width int) string {
	s = ansi.Truncate(s, max(width, 0), "…")
	return s + strings.Repeat(" ", max(width-lipgloss.Width(s), 0))
}

// keyHelp says what keys do. One without a key is a remark.
type keyHelp []keyDoes

type keyDoes struct{ key, does string }

const helpGap = "   "

func (h keyHelp) width() int {
	w := 0
	for i, k := range h {
		if i > 0 {
			w += len(helpGap)
		}
		w += lipgloss.Width(strings.TrimSpace(k.key + " " + k.does))
	}
	return w
}

func (h keyHelp) render(base lipgloss.Style, t theme.Theme) string {
	parts := make([]string, len(h))
	quiet := base.Foreground(t.BarDim)
	for i, k := range h {
		if k.key == "" {
			parts[i] = quiet.Render(k.does)
			continue
		}
		parts[i] = base.Bold(true).Render(k.key) + quiet.Render(" "+k.does)
	}
	return strings.Join(parts, base.Render(helpGap))
}
