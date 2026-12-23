package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/theme"
)

// minFramedList is the least a list's rows get inside a border and a margin.
// On a narrower screen they do without both.
const minFramedList = 16

// listBox is the panel a list is drawn in. As the screen gets smaller it gives
// up its blank lines, then its border, its help and its heading, so that the
// selected row always shows.
type listBox struct {
	area  domain.Rect
	theme theme.Theme
	// inner is the width of a line, and room how many of them rows can take.
	inner, room int

	border, heading, help, blanks bool
	// fill keeps the box as wide as the screen, where it covers the status bar
	// and the rest of that would show beside it.
	fill bool
}

// newListBox returns as wide a box as fits, with room for n rows if it can.
func (m Model) newListBox(n int) listBox {
	b := listBox{area: m.overlayArea(), theme: m.theme, fill: m.height <= statusBarHeight}
	b.inner, b.room = b.area.W, b.area.H
	if b.border = b.area.W-4 >= minFramedList && b.area.H >= 5; b.border {
		b.inner -= 4
		b.room -= 2
	}
	if b.heading = b.room >= 2; b.heading {
		b.room--
	}
	if b.help = b.room >= 2; b.help {
		b.room--
	}
	// Three rows are worth more than the blank lines.
	if b.blanks = b.room-2 >= min(n, 3); b.blanks {
		b.room -= 2
	}
	return b
}

// window returns which of n rows of one line each to show, [from, to), moving
// from top only as far as the selected row needs. The help line gains the
// number left out.
func (b listBox) window(top, selected, n int, help string) (from, to int, helpLine string) {
	from = max(min(top, selected, n-b.room), selected-b.room+1, 0)
	to = min(from+b.room, n)
	if hidden := n - (to - from); hidden > 0 {
		help = fmt.Sprintf("%d more · %s", hidden, help)
	}
	return from, to, help
}

// narrow makes the box no wider than its rows, of width rows, and help need.
func (b *listBox) narrow(rows int, help string) {
	if !b.fill {
		b.inner = min(b.inner, max(rows, lipgloss.Width(help)+2))
	}
}

// lines puts the heading and the help around rows. firstRow is where the rows
// start, counted from the top of the box.
func (b listBox) lines(heading string, rows []string, help string) (lines []string, firstRow int) {
	panel := lipgloss.NewStyle().Background(b.theme.BarBg).Foreground(b.theme.BarFg)
	line := func(s string, style lipgloss.Style) string {
		s = ansi.Truncate(" "+s, b.inner, "…")
		return style.Render(s + strings.Repeat(" ", b.inner-lipgloss.Width(s)))
	}
	if b.heading {
		lines = append(lines, line(heading, panel.Foreground(b.theme.Accent).Bold(true)))
	}
	if b.blanks {
		lines = append(lines, line("", panel))
	}
	firstRow = len(lines)
	if b.border {
		firstRow++
	}
	lines = append(lines, rows...)
	if b.blanks {
		lines = append(lines, line("", panel))
	}
	if b.help {
		lines = append(lines, line(help, panel.Foreground(b.theme.BarDim)))
	}
	return lines, firstRow
}

// place centers the box around lines.
func (b listBox) place(lines []string) domain.Rect {
	w, h := b.inner, len(lines)
	if b.border {
		w, h = w+2, h+2
	}
	return domain.Rect{X: b.area.X + (b.area.W-w)/2, Y: b.area.Y + (b.area.H-h)/2, W: w, H: h}
}

func (b listBox) draw(scr uv.Screen, lines []string) {
	box := strings.Join(lines, "\n")
	if b.border {
		box = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(b.theme.Accent).
			BorderBackground(b.theme.BarBg).
			Render(box)
	}
	at := b.place(lines)
	uv.NewStyledString(box).Draw(scr, uv.Rect(at.X, at.Y, at.W, at.H))
}
