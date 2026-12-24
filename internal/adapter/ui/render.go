package ui

import (
	"cmp"
	"fmt"
	"image/color"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/stage"
)

func (m Model) render() (string, *tea.Cursor) {
	if m.width <= 0 || m.height <= 0 {
		return "", nil
	}
	painting := stage.Paint.Begin()
	canvas, cursor := m.paint()
	painting.End()
	defer stage.Render.Begin().End()
	return canvas.Render(), cursor
}

// paint returns a canvas that is only good until the next paint.
func (m Model) paint() (*lipgloss.Canvas, *tea.Cursor) {
	canvas := m.canvas
	canvas.Resize(m.width, m.height)
	canvas.Clear()

	var cursor *tea.Cursor
	for _, w := range m.snap.Windows {
		if w.Minimized {
			continue
		}
		w = m.drawnView(w)
		m.drawFrame(canvas, w)
		// The focused window can be under a pinned one, which hides its
		// cursor along with the rest of it.
		if cursor != nil && w.Frame.Contains(cursor.Position.X, cursor.Position.Y) {
			cursor = nil
		}
		grid, ok := m.backend.Grid(w.Pane, m.scroll[w.Pane])
		if w.Focused {
			*m.typedInto = grid
		}
		if !ok {
			continue
		}
		drawGrid(canvas, w.Content, grid, uvLinks(grid.Links, m.machine), m.dim && !w.Focused)
		m.drawSelection(canvas, w)
		m.drawScrollMarker(canvas, w)
		if w.Focused {
			cursor = gridCursor(w.Content, grid)
		}
	}
	if m.anim != nil {
		cursor = nil // it would jump around with the window
	}

	if m.arranging() {
		cursor = nil // keys go to arranging, not the shell
	}
	// The sidebar goes over the windows so none can cover it.
	if m.sessionX > 0 {
		m.drawSidebar(canvas)
	}
	if m.allMinimized() {
		m.drawRestoreHint(canvas, m.snap.Area)
	}
	if d, ok := m.windowDrag(); ok && d.zone != domain.ZoneNone {
		m.drawZone(canvas, d.zone.Rect(m.snap.Area))
	}
	if m.keys.Mode() == input.Prefix {
		m.drawWhichKey(canvas, m.snap.Area)
	}

	line, _ := m.statusBar(m.width)
	uv.NewStyledString(line).Draw(canvas, uv.Rect(0, m.statusBarRow(), m.width, statusBarHeight))

	if m.overlay != nil {
		if c, ok := m.overlay.draw(m, canvas); ok {
			cursor = c
		}
	}
	return canvas, cursor
}

type border struct {
	topLeft, topRight, bottomLeft, bottomRight, horizontal, vertical string
}

var (
	roundedBorder = border{"╭", "╮", "╰", "╯", "─", "│"}
	// dashedBorder is for arrange mode.
	dashedBorder = border{"╭", "╮", "╰", "╯", "┄", "┆"}
	// heavyBorder is for the window being dragged.
	heavyBorder = border{"┏", "┓", "┗", "┛", "━", "┃"}
	// snapBorder outlines the zone a dragged window will snap to.
	snapBorder = border{"╔", "╗", "╚", "╝", "═", "║"}
)

func (m Model) drawFrame(scr uv.Screen, w domain.WindowView) {
	f := w.Frame
	if f.W < 2 || f.H < 2 {
		return
	}
	blank := uv.EmptyCell
	for y := f.Y; y < f.Bottom(); y++ {
		for x := f.X; x < f.Right(); x++ {
			scr.SetCell(x, y, &blank)
		}
	}

	// A blocked agent's window stands out unless it has focus, which says
	// someone is already looking at it.
	blocked := w.Agent.State == domain.AgentBlocked
	style := uv.Style{Fg: m.theme.Border}
	switch {
	case w.Focused:
		style.Fg = m.theme.Accent
	case blocked:
		style.Fg = m.theme.Warn
	}
	b := roundedBorder
	d, dragging := m.windowDrag()
	switch {
	case dragging && d.window == w.ID:
		b = heavyBorder
	case m.arranging():
		b = dashedBorder
	}
	set := func(x, y int, s string) {
		c := uv.Cell{Content: s, Width: 1, Style: style}
		scr.SetCell(x, y, &c)
	}

	right, bottom := f.Right()-1, f.Bottom()-1
	for x := f.X + 1; x < right; x++ {
		set(x, f.Y, b.horizontal)
		set(x, bottom, b.horizontal)
	}
	for y := f.Y + 1; y < bottom; y++ {
		set(f.X, y, b.vertical)
		set(right, y, b.vertical)
	}
	set(f.X, f.Y, b.topLeft)
	set(right, f.Y, b.topRight)
	set(f.X, bottom, b.bottomLeft)
	set(right, bottom, b.bottomRight)

	titleEnd := right - 1
	if b, ok := buttons(f); ok {
		set(b.minimize-1, f.Y, " ")
		set(b.minimize, f.Y, "_")
		set(b.maximize-1, f.Y, " ")
		set(b.maximize, f.Y, "□")
		set(b.close-1, f.Y, " ")
		set(b.close, f.Y, "×")
		set(b.close+1, f.Y, " ")
		titleEnd = b.minimize - 2
	}
	switch {
	case blocked:
		m.drawAgentNote(scr, w, cmp.Or(w.Agent.Message, "waiting for you"), m.theme.Warn)
	case w.Agent.Failed:
		m.drawAgentNote(scr, w, cmp.Or(w.Agent.Message, "failed"), m.theme.Error)
	}
	room := titleEnd - (f.X + 2)
	if room < 3 {
		return
	}
	titleStyle := lipgloss.NewStyle().Foreground(m.theme.Title)
	switch {
	case w.Focused:
		titleStyle = titleStyle.Foreground(m.theme.Accent).Bold(true)
	case blocked:
		titleStyle = titleStyle.Foreground(m.theme.Warn)
	}
	// The agent's marker is never cut off: the label gives way first.
	var marker string
	if look, ok := titleMarker(w.Agent, m.theme); ok && room >= 5 {
		marker = lipgloss.NewStyle().Foreground(look.color).Bold(look.bold).Render(look.marker) + titleStyle.Render(" ")
		room -= lipgloss.Width(look.marker) + 1
	}
	title := titleStyle.Render(ansi.Truncate(" "+windowLabel(w)+" ", room, "… ")) + marker
	area := uv.Rect(f.X+2, f.Y, lipgloss.Width(title), 1)
	uv.NewStyledString(title).Draw(scr, area)
}

// drawAgentNote writes what a blocked agent asks, or why one failed, on its
// bottom border, so it can be read without switching to the window.
func (m Model) drawAgentNote(scr uv.Screen, w domain.WindowView, text string, fg color.Color) {
	f := w.Frame
	// Keep clear of the corners and the scroll marker.
	room := f.W - 4
	if m.scroll[w.Pane] > 0 {
		room -= lipgloss.Width(fmt.Sprintf(" ↑ %d ", m.scroll[w.Pane])) + 1
	}
	if room < 8 {
		return
	}
	style := lipgloss.NewStyle().Foreground(fg)
	label := ansi.Truncate(" "+text+" ", room, "… ")
	area := uv.Rect(f.X+2, f.Bottom()-1, lipgloss.Width(label), 1)
	uv.NewStyledString(style.Render(label)).Draw(scr, area)
}

const pinMarker = "◆"

func windowLabel(w domain.WindowView) string {
	name := w.Name
	if name == "" {
		name = w.Title
	}
	if w.Pinned {
		return fmt.Sprintf("%d %s %s", w.ID, pinMarker, name)
	}
	return fmt.Sprintf("%d %s", w.ID, name)
}

func (m Model) allMinimized() bool {
	for _, w := range m.snap.Windows {
		if !w.Minimized {
			return false
		}
	}
	return len(m.snap.Windows) > 0
}

func (m Model) drawRestoreHint(scr uv.Screen, area domain.Rect) {
	key := lipgloss.NewStyle().Foreground(m.theme.Accent).Bold(true)
	dim := lipgloss.NewStyle().Foreground(m.theme.Title)
	var restore string
	for _, b := range m.keys.Keymap().Bindings {
		if b.Name == "restore" && len(b.Keys) > 0 {
			restore = m.keys.Keymap().Prefix.String() + " " + b.Keys[0].String()
		}
	}
	line := dim.Render("Every window is minimized. Click a tab")
	if restore != "" {
		line += dim.Render(" or press ") + key.Render(restore)
	}
	line += dim.Render(" to bring one back.")
	width := lipgloss.Width(line)
	if width > area.W {
		return
	}
	at := uv.Rect(area.X+(area.W-width)/2, area.Y+area.H/2, width, 1)
	uv.NewStyledString(line).Draw(scr, at)
}

func (m Model) drawScrollMarker(scr uv.Screen, w domain.WindowView) {
	lines := m.scroll[w.Pane]
	if lines == 0 || w.Frame.H < 2 {
		return
	}
	label := fmt.Sprintf(" ↑ %d ", lines)
	width := lipgloss.Width(label)
	if w.Frame.W < width+4 {
		return
	}
	style := lipgloss.NewStyle().Foreground(m.theme.Accent).Bold(true)
	area := uv.Rect(w.Frame.Right()-2-width, w.Frame.Bottom()-1, width, 1)
	uv.NewStyledString(style.Render(label)).Draw(scr, area)
}

func (m Model) drawZone(scr uv.Screen, r domain.Rect) {
	if r.W < 2 || r.H < 2 {
		return
	}
	b := snapBorder
	style := uv.Style{Fg: m.theme.Accent, Attrs: uv.AttrBold}
	set := func(x, y int, s string) {
		c := uv.Cell{Content: s, Width: 1, Style: style}
		scr.SetCell(x, y, &c)
	}
	right, bottom := r.Right()-1, r.Bottom()-1
	for x := r.X + 1; x < right; x++ {
		set(x, r.Y, b.horizontal)
		set(x, bottom, b.horizontal)
	}
	for y := r.Y + 1; y < bottom; y++ {
		set(r.X, y, b.vertical)
		set(right, y, b.vertical)
	}
	set(r.X, r.Y, b.topLeft)
	set(right, r.Y, b.topRight)
	set(r.X, bottom, b.bottomLeft)
	set(right, bottom, b.bottomRight)
}

// drawGrid clips to both sizes, since they differ briefly while a resize
// reaches the pane. Dim drops bold, since some terminals make bold faint
// text brighter.
func drawGrid(scr uv.Screen, area domain.Rect, g domain.Grid, links []uv.Link, dim bool) {
	toStyle := func(s domain.Style) uv.Style {
		out := toUVStyle(s)
		if dim {
			out.Attrs = out.Attrs&^uv.AttrBold | uv.AttrFaint
		}
		return out
	}
	// Neighbors mostly share a style, and converting one costs the most here.
	var from domain.Style
	style := toStyle(from)
	// Outside the loop, or each cell would be an allocation.
	var uc uv.Cell
	for y := range min(g.Size.H, area.H) {
		for x := range min(g.Size.W, area.W) {
			c := g.At(x, y)
			if c.Width == 0 || x+c.Width > area.W {
				continue
			}
			if c.Style != from {
				from, style = c.Style, toStyle(c.Style)
			}
			uc = uv.Cell{Content: c.Content, Width: c.Width, Style: style}
			if c.Link > 0 && c.Link < len(links) {
				uc.Link = links[c.Link]
			}
			if uc.Content == "" {
				uc.Content = " "
			}
			scr.SetCell(area.X+x, area.Y+y, &uc)
		}
	}
}

func gridCursor(area domain.Rect, g domain.Grid) *tea.Cursor {
	if !g.CursorVisible || g.Cursor.X >= area.W || g.Cursor.Y >= area.H {
		return nil
	}
	return tea.NewCursor(area.X+g.Cursor.X, area.Y+g.Cursor.Y)
}
