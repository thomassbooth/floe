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

const (
	// minPaddedList is the least a list's rows get inside a margin. On a
	// narrower screen they do without.
	minPaddedList = 16
	// listMargin is on either side of the rows, inside the panel, and
	// listClear on either side of the panel.
	listMargin = 2
	listClear  = 1
)

// listBox is the panel a list is drawn in. As the screen gets smaller it gives
// up its blank lines, then its margin, its help and its heading, so that the
// selected row always shows.
type listBox struct {
	area  domain.Rect
	theme theme.Theme
	// inner is the width of a line, and room how many of them rows can take.
	inner, room int

	margin, heading, help, blanks bool
	// about is a dim note after the heading.
	about string
	// tabs takes the place of the heading if it is not "".
	tabs string
	// fill keeps the box as wide as the screen, where it covers the status bar
	// and the rest of that would show beside it.
	fill bool
}

// listRow is a line of a list, as wide as the box is inside.
type listRow struct {
	text     string
	selected bool
	// beside is a part of the line at its right end that is not of the row.
	beside string
}

// newListBox returns as wide a box as fits, with room for n rows if it can.
func (m Model) newListBox(n int) listBox {
	b := listBox{area: m.overlayArea(), theme: m.theme, fill: m.height <= statusBarHeight}
	b.inner, b.room = b.area.W, b.area.H
	const sides = 2 * (listMargin + listClear)
	if b.margin = b.area.W-sides >= minPaddedList && b.area.H >= 5; b.margin {
		b.inner -= sides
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
// from top only as far as the selected row needs. The help gains the number
// left out.
func (b listBox) window(top, selected, n int, help keyHelp) (from, to int, shown keyHelp) {
	from = max(min(top, selected, n-b.room), selected-b.room+1, 0)
	to = min(from+b.room, n)
	return from, to, withHidden(n-(to-from), help)
}

func withHidden(n int, help keyHelp) keyHelp {
	if n <= 0 {
		return help
	}
	return append(keyHelp{{does: fmt.Sprintf("%d more", n)}}, help...)
}

// narrow makes the box no wider than its rows, of width rows, and help need.
func (b *listBox) narrow(rows int, help keyHelp) {
	if !b.fill {
		b.inner = min(b.inner, max(rows, help.width()+2))
	}
}

// lines puts the heading, the help and the margin around rows. firstRow is
// where the rows start, counted from the top of the box.
func (b listBox) lines(heading string, rows []listRow, help keyHelp) (lines []string, firstRow int) {
	panel := panelStyle(b.theme)
	put := func(s, beside string, style lipgloss.Style) {
		room := b.inner - lipgloss.Width(beside)
		s = ansi.Truncate(s, room, "…")
		s += style.Render(strings.Repeat(" ", room-lipgloss.Width(s)))
		if b.margin {
			side := strings.Repeat(" ", listMargin)
			s = style.Render(side) + s
			if beside != "" {
				beside += panel.Render(side)
			} else {
				s += style.Render(side)
			}
		}
		lines = append(lines, s+beside)
	}
	line := func(s string, style lipgloss.Style) { put(s, "", style) }
	if b.margin {
		line("", panel)
	}
	if b.heading && b.tabs != "" {
		line(b.tabs, panel)
	} else if b.heading {
		line(panel.Bold(true).Render(" "+heading)+panel.Foreground(b.theme.BarDim).Render("  "+b.about), panel)
	}
	if b.blanks {
		line("", panel)
	}
	firstRow = len(lines)
	for _, r := range rows {
		style := panel
		if r.selected {
			style = selectedStyle(b.theme)
		}
		put(r.text, r.beside, style)
	}
	if b.blanks {
		line("", panel)
	}
	if b.help {
		line(panel.Render(" ")+help.render(panel, b.theme), panel)
	}
	if b.margin {
		line("", panel)
	}
	return lines, firstRow
}

// place centers the box around lines.
func (b listBox) place(lines []string) domain.Rect {
	w, h := b.inner, len(lines)
	if b.margin {
		w += 2 * listMargin
	}
	return domain.Rect{X: b.area.X + (b.area.W-w)/2, Y: b.area.Y + (b.area.H-h)/2, W: w, H: h}
}

func (b listBox) draw(scr uv.Screen, lines []string) {
	at := b.place(lines)
	uv.NewStyledString(strings.Join(lines, "\n")).Draw(scr, uv.Rect(at.X, at.Y, at.W, at.H))
}
