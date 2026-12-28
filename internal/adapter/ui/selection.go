package ui

import (
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/thomassbooth/floe/internal/domain"
)

const multiClickWindow = 400 * time.Millisecond

// selection runs from where the mouse went down (anchor) to where it is now
// (head), in cells of the window's content as shown, so it belongs to one
// part of the history and size of the window. It stays highlighted after the
// gesture that made it, selecting, until the next click or key.
type selection struct {
	window  domain.WindowID
	pane    domain.PaneID
	content domain.Rect
	// top is the first line shown, or domain.Live.
	top          int
	anchor, head domain.Point
	// whole is set for word and line selections, which are never empty.
	whole bool
}

// selecting changes the model's selection. The two are dropped together.
type selecting struct {
	*selection
	// clicks is 2 to select by words and 3 by lines, and first what the
	// press selected, which stays selected wherever the mouse goes.
	clicks int
	first  [2]domain.Point
	// link is followed if the button is let go without selecting anything.
	link *domain.Link
}

func (s selection) ordered() (start, end domain.Point) {
	if before(s.head, s.anchor) {
		return s.head, s.anchor
	}
	return s.anchor, s.head
}

func before(a, b domain.Point) bool {
	return a.Y < b.Y || a.Y == b.Y && a.X < b.X
}

// contains runs like text: whole lines in between the ends.
func (s selection) contains(x, y int) bool {
	start, end := s.ordered()
	switch {
	case y < start.Y || y > end.Y:
		return false
	case start.Y == end.Y:
		return x >= start.X && x <= end.X
	case y == start.Y:
		return x >= start.X
	case y == end.Y:
		return x <= end.X
	}
	return true
}

// covers takes in a wide character when either half is selected.
func (s selection) covers(x, y, width int) bool {
	return s.contains(x, y) || s.contains(x+width-1, y)
}

// empty is a plain click.
func (s selection) empty() bool {
	return s.anchor == s.head && !s.whole
}

func selectedText(g domain.Grid, s selection) string {
	start, end := s.ordered()
	var lines []string
	for y := start.Y; y <= end.Y && y < g.Size.H; y++ {
		var b strings.Builder
		for x := range g.Size.W {
			c := g.At(x, y)
			if c.Width == 0 || !s.covers(x, y, c.Width) {
				continue
			}
			if c.Content == "" {
				b.WriteByte(' ')
			} else {
				b.WriteString(c.Content)
			}
		}
		lines = append(lines, strings.TrimRight(b.String(), " "))
	}
	return strings.Join(lines, "\n")
}

// charStart is x, or the left half of the wide character there.
func charStart(g domain.Grid, x, y int) int {
	x = max(x, 0)
	for x > 0 && g.At(x, y).Width == 0 {
		x--
	}
	return x
}

type cellKind int

const (
	blankCell cellKind = iota
	// markCell is punctuation that words end at.
	markCell
	wordCell
)

func kindOf(g domain.Grid, x, y int) cellKind {
	c := g.At(charStart(g, x, y), y).Content
	switch {
	case strings.TrimSpace(c) == "":
		return blankCell
	case strings.ContainsAny(c, "\"'`()[]{}<>|,;"):
		return markCell
	}
	return wordCell
}

func wordAt(g domain.Grid, x, y int) (from, to int) {
	isWord := func(x int) bool { return kindOf(g, x, y) == wordCell }
	if !isWord(x) {
		return x, x
	}
	from, to = x, x
	for from > 0 && isWord(from-1) {
		from--
	}
	for to < g.Size.W-1 && isWord(to+1) {
		to++
	}
	return from, to
}

func lineEnd(g domain.Grid, y int) int {
	for x := g.Size.W - 1; x > 0; x-- {
		if c := g.At(x, y).Content; c != "" && c != " " {
			return x
		}
	}
	return 0
}

func (m Model) drawSelection(scr uv.Screen, w domain.WindowView, shown domain.Grid) {
	s := m.selection
	if s == nil || s.window != w.ID || s.empty() {
		return
	}
	at := *s
	if s.top != domain.Live {
		// A slow machine can still have another part of the history on the screen.
		late := shown.Top - s.top
		at.anchor.Y -= late
		at.head.Y -= late
	}
	m.highlight(scr, w.Content, at)
}

func (m Model) highlight(scr uv.Screen, area domain.Rect, s selection) {
	paintOver(scr, area, s, m.theme.BadgeFg, m.theme.Accent)
}

// paintOver gives the cells that s covers other colors.
func paintOver(scr uv.Screen, area domain.Rect, s selection, fg, bg color.Color) {
	start, end := s.ordered()
	left, right := 0, area.W-1
	if start.Y == end.Y {
		// A wide character that starts one cell before is covered too.
		left, right = max(start.X-1, 0), min(end.X, right)
	}
	for y := max(start.Y, 0); y <= min(end.Y, area.H-1); y++ {
		for x := left; x <= right; x++ {
			cell := scr.CellAt(area.X+x, area.Y+y)
			// Writing to the right half of a wide character would erase it.
			if cell == nil || cell.Width == 0 || !s.covers(x, y, cell.Width) {
				continue
			}
			c := cell.Clone()
			c.Style.Bg, c.Style.Fg = bg, fg
			c.Style.Attrs &^= uv.AttrReverse
			scr.SetCell(area.X+x, area.Y+y, c)
		}
	}
}

type click struct {
	at    time.Time
	x, y  int
	count int
	// session is the one whose name in the sidebar was clicked, if any.
	session domain.SessionID
	// onPages is set for a click on the windows and pages in the status bar, and
	// window is the one whose number it was, if any.
	onPages bool
	window  windowRef
	// away is set once the click led to another machine. What is under the mouse
	// then moves, so a second click would hit something else.
	away bool
}

// clickedAway reports whether p is the second click of a double-click whose
// first led to another machine.
func (m Model) clickedAway(p domain.Point) bool {
	c := m.lastClick
	return c.away && c.x == p.X && c.y == p.Y && time.Since(c.at) < multiClickWindow
}

// countClick returns 1, 2 or 3 for a single, double or triple click, then
// 1 again.
func (m *Model) countClick(p domain.Point) int {
	now := time.Now()
	count := 1
	if prev := m.lastClick; prev.x == p.X && prev.y == p.Y && now.Sub(prev.at) < multiClickWindow {
		count = prev.count%3 + 1
	}
	m.lastClick = click{at: now, x: p.X, y: p.Y, count: count}
	return count
}

// startSelection selects nothing yet, or the word on a double click and the
// line on a triple click.
func (m *Model) startSelection(w domain.WindowView, p domain.Point) *selecting {
	count := m.countClick(p)

	at := domain.Point{X: p.X - w.Content.X, Y: p.Y - w.Content.Y}
	s := &selection{
		window:  w.ID,
		pane:    w.Pane,
		content: w.Content,
		top:     m.topOf(w.Pane),
		anchor:  at,
		head:    at,
	}
	m.selection = s
	sel := &selecting{selection: s, clicks: count}
	if count > 1 {
		if g, ok := m.backend.Grid(w.Pane, s.top); ok {
			s.whole = true
			s.anchor, s.head = sel.unitAt(g, at)
			sel.first = [2]domain.Point{s.anchor, s.head}
		}
	}
	return sel
}

// unitAt returns the ends of the word or line there.
func (s *selecting) unitAt(g domain.Grid, at domain.Point) (from, to domain.Point) {
	from, to = at, at
	if s.clicks == 2 {
		from.X, to.X = wordAt(g, at.X, at.Y)
	} else {
		from.X, to.X = 0, lineEnd(g, at.Y)
	}
	return from, to
}

func (s *selecting) motion(m *Model, mouse tea.Mouse) {
	at := domain.Point{
		X: min(max(mouse.X-s.content.X, 0), s.content.W-1),
		Y: min(max(mouse.Y-s.content.Y, 0), s.content.H-1),
	}
	if s.whole {
		if g, ok := m.backend.Grid(s.pane, s.top); ok {
			s.anchor, s.head = s.first[0], s.first[1]
			from, to := s.unitAt(g, at)
			if before(from, s.anchor) {
				s.anchor = from
			}
			if before(s.head, to) {
				s.head = to
			}
		}
		return
	}
	s.head = at
	// Having dragged away, coming back is changing your mind, not a click.
	if s.head != s.anchor {
		s.link = nil
	}
}

// release copies the text. A click that selected nothing follows the link it
// hit.
func (s *selecting) release(m *Model, _ tea.Mouse) tea.Cmd {
	if s.empty() {
		m.selection = nil
		if s.link != nil {
			return m.followLink(*s.link)
		}
		return nil
	}
	g, ok := m.backend.Grid(s.pane, s.top)
	if !ok {
		return nil
	}
	text := selectedText(g, *s.selection)
	if text == "" {
		return nil
	}
	m.info = copiedInfo(text)
	return m.clipboard.copy(text)
}

func (s *selecting) cancel() bool { return true }

func (m *Model) dropSelection() {
	m.selection = nil
	if _, ok := m.gesture.(*selecting); ok {
		m.gesture = nil
	}
}

// dropStaleSelection forgets a selection whose cells no longer line up.
func (m *Model) dropStaleSelection() {
	s := m.selection
	if s == nil {
		return
	}
	for _, w := range m.snap.Windows {
		if w.ID == s.window && w.Pane == s.pane && w.Content == s.content && m.topOf(w.Pane) == s.top {
			return
		}
	}
	m.dropSelection()
}
