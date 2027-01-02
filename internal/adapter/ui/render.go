package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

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
	m.joints.reset(m.width, m.height)

	var cursor *tea.Cursor
	for _, w := range m.snap.Windows {
		if !m.snap.Shows(w) {
			continue
		}
		w = m.drawnView(w)
		m.drawFrame(canvas, w)
		// The focused window can be under a pinned one, which hides its
		// cursor along with the rest of it.
		if cursor != nil && w.Frame.Contains(cursor.Position.X, cursor.Position.Y) {
			cursor = nil
		}
		grid, ok := m.backend.Grid(w.Pane, m.topOf(w.Pane))
		if w.Focused {
			*m.typedInto = grid
		}
		if !ok {
			continue
		}
		drawGrid(canvas, w.Content, grid, uvLinks(grid.Links, m.machine), m.dim && !w.Focused)
		m.drawSelection(canvas, w, grid)
		m.drawScrollMarker(canvas, w)
		if w.Focused {
			cursor = gridCursor(w.Content, grid)
		}
		if m.copiesIn(w) {
			m.drawMatches(canvas, w.Content, grid, false)
			m.drawCopySelection(canvas, w.Content, grid)
			m.drawMatches(canvas, w.Content, grid, true)
			cursor = m.copyCursor(w.Content, grid)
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
	if m.dimmed() {
		dimCanvas(canvas)
	}
	if m.keys.Mode() == input.Prefix {
		m.drawWhichKey(canvas)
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

func (m Model) drawFrame(scr uv.Screen, w domain.WindowView) {
	f := w.Frame
	if f.W < 2 || f.H < 2 {
		return
	}
	blank := uv.EmptyCell
	inside := f.Inset(domain.FrameInset)
	for y := inside.Y; y < inside.Bottom(); y++ {
		for x := inside.X; x < inside.Right(); x++ {
			scr.SetCell(x, y, &blank)
		}
	}
	m.joints.cover(inside)

	b, line := roundedBorder, lineRounded
	d, dragging := m.windowDrag()
	switch {
	case dragging && d.of.id == w.ID:
		b, line = heavyBorder, lineHeavy
	case m.arranging():
		b, line = dashedBorder, lineDashed
	}
	// Only focus colors the frame. An agent that wants someone says so in the
	// title and at the bottom. A border that two windows share is one line, in
	// the color of focus if either has it.
	edge := func(x, y int, arms, sides uint8) {
		j := m.joints.at(x, y)
		if j == nil {
			return
		}
		accent := w.Focused
		if j.meets(line, sides) {
			if j.keeps(sides) {
				return
			}
			arms, sides, accent = arms|j.arms&^inward(sides), sides|j.sides, accent || j.accent
		}
		*j = joint{arms: arms, sides: sides, line: line, accent: accent}
		c := uv.Cell{Content: b.glyph(arms), Width: 1, Style: uv.Style{Fg: m.theme.Border}}
		if accent {
			c.Style.Fg = m.theme.Accent
		}
		scr.SetCell(x, y, &c)
	}

	right, bottom := f.Right()-1, f.Bottom()-1
	for x := f.X + 1; x < right; x++ {
		edge(x, f.Y, armLeft|armRight, sideTop)
		edge(x, bottom, armLeft|armRight, sideBottom)
	}
	for y := f.Y + 1; y < bottom; y++ {
		edge(f.X, y, armUp|armDown, sideLeft)
		edge(right, y, armUp|armDown, sideRight)
	}
	edge(f.X, f.Y, armDown|armRight, sideTop|sideLeft)
	edge(right, f.Y, armDown|armLeft, sideTop|sideRight)
	edge(f.X, bottom, armUp|armRight, sideBottom|sideLeft)
	edge(right, bottom, armUp|armLeft, sideBottom|sideRight)

	// write puts text over the top border, where a border drawn along it later
	// leaves it.
	write := func(x int, text string) {
		width := lipgloss.Width(text)
		uv.NewStyledString(text).Draw(scr, uv.Rect(x, f.Y, width, 1))
		m.joints.label(x, f.Y, width)
	}
	if b, ok := buttons(w); ok {
		write(b.minimize-1, lipgloss.NewStyle().Foreground(m.theme.Title).Render(" "+minimizeButton+" □ × "))
	}
	// The border below a window that shares it has the title of the one under
	// it, so what such a window would say there shows in its title alone.
	switch {
	case m.sharesBottom(w):
	case w.Agent.AsksUser():
		m.drawWaiting(scr, w)
	case w.Agent.Failed:
		note := lipgloss.NewStyle().Foreground(m.theme.Error)
		m.drawOnBottom(scr, w, note.Render(ansi.Truncate(" "+cmp.Or(w.Agent.Message.ForUser(), "failed")+" ", m.bottomRoom(w), "… ")))
	}
	if title := m.windowTitle(w, titleRoom(w)); title != "" {
		write(f.X+titleInset, title)
	}
}

// titleInset is how far from its window's left a title starts.
const titleInset = 2

// titleRoom is how wide a window's title may be.
func titleRoom(w domain.WindowView) int {
	end := w.Frame.Right() - 2
	if b, ok := buttons(w); ok {
		end = b.minimize - 2
	}
	return end - w.Frame.X - titleInset
}

// The lines that a frame is drawn with. Only borders of the same line join.
const (
	lineRounded uint8 = iota + 1
	lineDashed
	lineHeavy
)

// minimizeButton is at the height of the other two, which a low line is not.
const minimizeButton = "−"

// sharesBottom reports whether another window has its top border on the bottom
// border of w.
func (m Model) sharesBottom(w domain.WindowView) bool {
	for _, v := range m.snap.Windows {
		if !m.snap.Shows(v) || v.ID == w.ID {
			continue
		}
		f := m.drawnView(v).Frame
		if f.Y == w.Frame.Bottom()-1 && min(f.Right(), w.Frame.Right())-max(f.X, w.Frame.X) > 2 {
			return true
		}
	}
	return false
}

const (
	pinnedLabel = " · pinned"
	// minTitle is what a title gets before anything is put beside it.
	minTitle = 12
	// minCutName is the least of a name that tells more than its window's number, and
	// minPinnedName what is left of a longer one before it says that it is pinned.
	minCutName    = 3
	minPinnedName = 8
)

// windowTitle is the mark of its sandbox, the number to find it by in the bar, what wants someone, the name
// and then, quieter, the program or the kind of agent and whether it is pinned. The
// kind goes first when there is too little room, then that, then the name. The
// number is never cut off, as it would be that of another window.
func (m Model) windowTitle(w domain.WindowView, room int) string {
	if room < 3 {
		return ""
	}
	quiet := lipgloss.NewStyle().Foreground(m.theme.Title)
	style, numbered := quiet, quiet
	switch {
	case w.Focused:
		style = style.Foreground(m.ink()).Bold(true)
		numbered = style.Foreground(m.theme.Accent)
	case w.Agent.AsksUser():
		style = style.Foreground(m.theme.Warn).Bold(true)
		numbered = style
	}
	room -= 2 // the spaces around it
	number := strconv.Itoa(int(w.ID))
	if lipgloss.Width(number) > room {
		return ""
	}
	title := style.Render(" ")
	// Before the number, which no name or title of the window reaches.
	if look, _, ok := sandboxLook(w.Sandbox, m.theme); ok && room >= lipgloss.Width(number)+2 {
		title += lipgloss.NewStyle().Foreground(look.color).Bold(look.bold).Render(look.marker) + style.Render(" ")
		room -= 2
	}
	title += numbered.Render(number)
	room -= lipgloss.Width(number)
	if look, ok := titleMarker(w.Agent, m.theme); ok && look.marker != workingMarker && room > lipgloss.Width(look.marker) {
		title += style.Render(" ") + lipgloss.NewStyle().Foreground(look.color).Bold(look.bold).Render(look.marker)
		room -= lipgloss.Width(look.marker) + 1
	}
	name := windowName(w)
	if room--; name == "" || room < min(lipgloss.Width(name), minCutName) {
		return title + style.Render(" ")
	}
	pinned := w.Pinned && room >= min(lipgloss.Width(name), minPinnedName)+lipgloss.Width(pinnedLabel)
	if pinned {
		room -= lipgloss.Width(pinnedLabel)
	}
	title += style.Render(" " + shorten(name, room))
	if kind := windowKind(w); kind != "" && lipgloss.Width(name+" "+kind) <= room {
		title += quiet.Render(" " + kind)
	}
	if pinned {
		title += quiet.Render(pinnedLabel)
	}
	return title + style.Render(" ")
}

// bottomRoom keeps clear of the corners and the scroll marker.
func (m Model) bottomRoom(w domain.WindowView) int {
	room := w.Frame.W - 4
	if lines := m.scrolled(w.Pane); lines > 0 {
		room -= lipgloss.Width(fmt.Sprintf(" ↑ %d ", lines)) + 1
	}
	return room
}

func (m Model) drawOnBottom(scr uv.Screen, w domain.WindowView, label string) {
	if m.bottomRoom(w) >= 8 {
		uv.NewStyledString(label).Draw(scr, uv.Rect(w.Frame.X+2, w.Frame.Bottom()-1, lipgloss.Width(label), 1))
	}
}

// drawWaiting says how long an agent has waited for someone, which matters most
// with several of them, and which key goes to it if it is the next.
func (m Model) drawWaiting(scr uv.Screen, w domain.WindowView) {
	room := m.bottomRoom(w)
	text := " waiting for you "
	if age := agentAge(w.Agent.Since, m.now().Add(m.clockAhead)); age != "" && age != justNow {
		text = " waiting " + age + " "
	}
	text = ansi.Truncate(text, room, "… ")
	m.drawOnBottom(scr, w, lipgloss.NewStyle().Foreground(m.theme.Warn).Render(text))

	key := cmp.Or(m.answerKey(m.view, w.Pane), m.bindingKey("next-agent"))
	if w.Focused || key == "" || m.scrolled(w.Pane) > 0 {
		return
	}
	hint := lipgloss.NewStyle().Foreground(m.ink()).Bold(true).Render(" "+key) + lipgloss.NewStyle().Foreground(m.theme.Title).Render(" answer ")
	width := lipgloss.Width(hint)
	if lipgloss.Width(text)+2+width > room {
		return
	}
	if next, ok := m.nextAgent(); !ok || next.on != m.view || next.Pane != w.Pane {
		return
	}
	uv.NewStyledString(hint).Draw(scr, uv.Rect(w.Frame.Right()-2-width, w.Frame.Bottom()-1, width, 1))
}

func windowName(w domain.WindowView) string { return cmp.Or(w.Name, w.Title) }

// windowKind is the kind of agent in a window, or else the program, unless the
// name says it already.
func windowKind(w domain.WindowView) string {
	kind := w.Agent.Kind
	if kind == "" {
		kind = w.Title
	}
	if strings.Contains(strings.ToLower(windowName(w)), strings.ToLower(kind)) {
		return ""
	}
	return kind
}

// allMinimized is about the page on screen, which has a window if any does.
func (m Model) allMinimized() bool {
	return len(m.snap.Windows) > 0 && !slices.ContainsFunc(m.snap.Windows, m.snap.Shows)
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
	every := "Every window is minimized."
	if slices.ContainsFunc(m.snap.Windows, func(w domain.WindowView) bool { return w.Page != m.snap.Page }) {
		every = "Every window of this page is minimized."
	}
	// In full if there is room, and at the least the key.
	lines := []string{dim.Render(every + " Click one below"), dim.Render("All minimized: click one below")}
	if restore != "" {
		press := key.Render(restore)
		lines = []string{
			lines[0] + dim.Render(" or press ") + press + dim.Render("."),
			dim.Render("All minimized. Press ") + press + dim.Render("."),
			press,
		}
	}
	for _, line := range lines {
		if width := lipgloss.Width(line); width <= area.W {
			at := uv.Rect(area.X+(area.W-width)/2, area.Y+area.H/2, width, 1)
			uv.NewStyledString(line).Draw(scr, at)
			return
		}
	}
}

func (m Model) drawScrollMarker(scr uv.Screen, w domain.WindowView) {
	lines := m.scrolled(w.Pane)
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
	m.joints.label(area.Min.X, area.Min.Y, width)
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
