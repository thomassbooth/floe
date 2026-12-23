package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/thomassbooth/floe/internal/domain"
)

const multiClickWindow = 400 * time.Millisecond

// selection runs from where the mouse went down (anchor) to where it is now
// (head), in cells of the window's content as shown, so it belongs to one
// scroll position and size of the window. It stays highlighted after the
// gesture that made it, selecting, until the next click or key.
type selection struct {
	window       domain.WindowID
	pane         domain.PaneID
	content      domain.Rect
	scroll       int
	anchor, head domain.Point
	// whole is set for word and line selections, which are never empty.
	whole bool
}

// selecting changes the model's selection. The two are dropped together.
type selecting struct {
	*selection
	// link is followed if the button is let go without selecting anything.
	link *domain.Link
}

func (s selection) ordered() (start, end domain.Point) {
	a, b := s.anchor, s.head
	if b.Y < a.Y || (b.Y == a.Y && b.X < a.X) {
		a, b = b, a
	}
	return a, b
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
			if c.Width == 0 || !s.contains(x, y) {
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

func wordAt(g domain.Grid, x, y int) (from, to int) {
	isWord := func(x int) bool {
		c := g.At(x, y).Content
		return c != "" && !strings.ContainsAny(c, " \t\"'`()[]{}<>|,;")
	}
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

func (m Model) drawSelection(scr uv.Screen, w domain.WindowView) {
	s := m.selection
	if s == nil || s.window != w.ID || s.empty() {
		return
	}
	area := w.Content
	for y := range area.H {
		for x := range area.W {
			if !s.contains(x, y) {
				continue
			}
			cell := scr.CellAt(area.X+x, area.Y+y)
			if cell == nil {
				continue
			}
			c := cell.Clone()
			c.Style.Bg, c.Style.Fg = m.theme.Accent, m.theme.BadgeFg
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
		scroll:  m.scroll[w.Pane],
		anchor:  at,
		head:    at,
	}
	if count > 1 {
		if g, ok := m.backend.Grid(w.Pane, s.scroll); ok {
			s.whole = true
			if count == 2 {
				from, to := wordAt(g, at.X, at.Y)
				s.anchor.X, s.head.X = from, to
			} else {
				s.anchor.X, s.head.X = 0, lineEnd(g, at.Y)
			}
		}
	}
	m.selection = s
	return &selecting{selection: s}
}

func (s *selecting) motion(_ *Model, mouse tea.Mouse) {
	s.head = domain.Point{
		X: min(max(mouse.X-s.content.X, 0), s.content.W-1),
		Y: min(max(mouse.Y-s.content.Y, 0), s.content.H-1),
	}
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
	g, ok := m.backend.Grid(s.pane, s.scroll)
	if !ok {
		return nil
	}
	text := selectedText(g, *s.selection)
	if text == "" {
		return nil
	}
	m.info = fmt.Sprintf("copied %d characters", utf8.RuneCountInString(text))
	return tea.SetClipboard(text)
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
		if w.ID == s.window && w.Content == s.content && m.scroll[w.Pane] == s.scroll {
			return
		}
	}
	m.dropSelection()
}
