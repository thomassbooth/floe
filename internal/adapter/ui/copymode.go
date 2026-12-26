package ui

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// copyMode is a cursor that the keyboard moves over the focused window's text
// and its history. Its places are numbered lines, so that they stay on their
// text while the program prints. The window's view is held meanwhile, also at
// the bottom, where it would otherwise follow the output.
type copyMode struct {
	of windowRef
	at domain.Place
	// column is where up and down try to go, past the end of shorter lines.
	column int
	// anchor is where the selection began, or nil without one, and lines set
	// if it takes whole lines.
	anchor *domain.Place
	lines  bool
	// altScreen is the screen it began on. The other has other text.
	altScreen bool
	// search is nil until something is searched for.
	search *textSearch
}

// endOfLine is a column that keeps to the end of every line.
const endOfLine = math.MaxInt

type copyTextMsg struct {
	turn int
	text domain.History
}

func (m *Model) enterCopyMode() {
	if m.copyMode != nil {
		return
	}
	w, ok := m.snap.FocusedWindow()
	if !ok || w.Minimized {
		m.notice = "there is no window to copy from"
		return
	}
	if !m.copyModeFits(w) {
		m.notice = "the terminal is too small"
		return
	}
	g, ok := m.shownGrid(w.Pane)
	st, known := m.backend.State(w.Pane)
	if !ok || !known {
		return // the window is closing
	}
	c := &copyMode{of: m.refTo(w), altScreen: st.AltScreen}
	c.at = domain.Place{Line: g.Top + g.Size.H - 1}
	if g.Top == st.LiveTop() {
		c.at = domain.Place{Line: g.Top + g.Cursor.Y, X: g.Cursor.X}
	}
	c.column = c.at.X
	m.copyMode = c
	m.keys.SetCopy(true)
	if !st.AltScreen {
		m.setTop(w.Pane, g.Top)
	}
	m.fitCopyMode()
}

// leaveCopyMode goes back to the newest output, or with stay leaves the window
// scrolled to where it is, for a user who has turned to something else.
func (m *Model) leaveCopyMode(stay bool) {
	c := m.copyMode
	if c == nil {
		return
	}
	m.copyMode = nil
	if _, open := m.overlay.(*searchPrompt); open {
		m.overlay = nil
	}
	m.keys.SetCopy(false)
	if stay {
		if st, ok := m.backend.State(c.of.pane); ok && m.topOf(c.of.pane) < st.LiveTop() {
			return
		}
	}
	m.setTop(c.of.pane, domain.Live)
}

func (m Model) copyModeFits(w domain.WindowView) bool {
	return m.overlayFits() && !w.Content.Empty()
}

// copiesIn reports whether copy mode is on in that window.
func (m Model) copiesIn(w domain.WindowView) bool {
	return m.copyMode != nil && m.copyMode.of == m.refTo(w)
}

// dropStaleCopyMode ends copy mode once its window no longer has the keyboard,
// or cannot be seen.
func (m *Model) dropStaleCopyMode() {
	if m.copyMode == nil {
		return
	}
	w, ok := m.snap.FocusedWindow()
	switch {
	case !ok || w.Minimized || !m.copiesIn(w):
		m.leaveCopyMode(true)
	case !m.copyModeFits(w):
		m.leaveCopyMode(false)
		m.notice = "the terminal is too small for copy mode"
	}
}

// fitCopyMode keeps the cursor and the selection on lines that are still
// there, and scrolls to the cursor. It returns what the window then shows, and
// false if copy mode has ended or there is nothing to move over.
func (m *Model) fitCopyMode() (domain.Grid, bool) {
	c := m.copyMode
	if c == nil {
		return domain.Grid{}, false
	}
	pane := c.of.pane
	// Fetching another part can bring news of the pane, hence a second look.
	for range 2 {
		g, ok := m.shownGrid(pane)
		st, known := m.backend.State(pane)
		if !ok || !known || g.Size.W < 1 || g.Size.H < 1 {
			return g, false
		}
		if st.AltScreen != c.altScreen {
			m.leaveCopyMode(false)
			m.notice = "copy mode ended, as the program changed to another screen"
			return g, false
		}
		first, screen := c.history(st)
		switch {
		case c.anchor == nil:
		case c.anchor.Line < first && c.at.Line < first:
			c.anchor = nil // none of what was selected is left
		default:
			*c.anchor = notBefore(first, *c.anchor)
		}
		last := screen + g.Size.H - 1
		if g.Top == screen {
			last = lastText(g)
		}
		connected := m.backend.Connected()
		if !connected {
			// The rest stays with the server.
			first, last = g.Top, min(last, g.Top+g.Size.H-1)
		}
		c.at = notBefore(first, c.at)
		c.at.Line = min(c.at.Line, max(last, first))
		c.at.X = min(max(c.at.X, 0), g.Size.W-1)
		if !connected || st.AltScreen {
			return g, true
		}

		top := m.topOf(pane)
		want := min(max(top, c.at.Line-g.Size.H+1, first), c.at.Line, screen)
		if want == top && want == g.Top {
			return g, true
		}
		m.setTop(pane, want)
	}
	return m.shownGrid(pane)
}

// history is the first line there is to move over, and the first of the screen.
// A full-screen program has no history.
func (c *copyMode) history(st domain.PaneState) (first, screen int) {
	screen = st.LiveTop()
	if st.AltScreen {
		return screen, screen
	}
	return st.Dropped, screen
}

func notBefore(first int, p domain.Place) domain.Place {
	if p.Line < first {
		return domain.Place{Line: first}
	}
	return p
}

// lastText leaves out the blank rows under a prompt. g must be the screen
// itself, not the history.
func lastText(g domain.Grid) int {
	y := g.Size.H - 1
	for y > 0 && y > g.Cursor.Y && isBlankRow(g, y) {
		y--
	}
	return g.Top + y
}

func isBlankRow(g domain.Grid, y int) bool {
	return lineEnd(g, y) == 0 && kindOf(g, 0, y) == blankCell
}

// copyHints are the keys of most use at the moment. There are far too many to
// list them all.
func (m Model) copyHints() []hint {
	bindings := m.keys.Keymap().Copy
	var list []hint
	add := func(help string, names ...string) {
		var keys []domain.Key
		for _, b := range bindings {
			if len(b.Keys) > 0 && slices.Contains(names, b.Name) {
				keys = append(keys, b.Keys[0])
			}
		}
		if len(keys) > 0 {
			list = append(list, hint{keys: keys, help: help})
		}
	}
	c := m.copyMode
	selected, found := c.anchor != nil, len(c.kept(m)) > 0
	if selected {
		add("copy", "copy")
	}
	switch {
	case found:
		add("next", "next-match")
		add("previous", "prev-match")
	case selected:
		add("extend", "cursor-left", "cursor-down", "cursor-up", "cursor-right")
	default:
		add("move", "cursor-left", "cursor-down", "cursor-up", "cursor-right")
	}
	if !selected {
		add("select", "select")
		if !found {
			add("search", "search")
		}
	}
	add("leave", "leave")
	return list
}

// copyKey does what a key of copy mode asks for.
func (m *Model) copyKey(a input.Action) tea.Cmd {
	c := m.copyMode
	g, ok := m.fitCopyMode()
	if m.copyMode == nil {
		return nil
	}
	switch a {
	case input.ActionLeaveCopy:
		m.leaveCopyMode(false)
		return nil
	case input.ActionCopy:
		return m.copySelected()
	case input.ActionSelect:
		c.selectFrom(false)
		return nil
	case input.ActionSelectLines:
		c.selectFrom(true)
		return nil
	case input.ActionNextMatch:
		m.stepMatch(1)
		return nil
	case input.ActionPrevMatch:
		m.stepMatch(-1)
		return nil
	}
	if !ok {
		return nil
	}

	x, y := c.at.X, c.at.Line-g.Top
	switch a {
	case input.ActionCursorLeft:
		c.toColumn(charStart(g, x-1, y))
	case input.ActionCursorRight:
		if x < lineEnd(g, y) {
			c.toColumn(x + max(g.At(x, y).Width, 1))
		}
	case input.ActionLineStart:
		c.toColumn(0)
	case input.ActionLineEnd:
		c.toColumn(lineEnd(g, y))
		c.column = endOfLine
	case input.ActionCursorUp:
		m.moveLines(-1)
	case input.ActionCursorDown:
		m.moveLines(1)
	case input.ActionTop:
		c.toColumn(0)
		m.moveLines(-c.at.Line)
	case input.ActionBottom:
		c.column = endOfLine
		m.moveLines(m.linesBelow(g))
	case input.ActionHalfPageUp:
		m.movePage(-max(g.Size.H/2, 1))
	case input.ActionHalfPageDown:
		m.movePage(max(g.Size.H/2, 1))
	case input.ActionPageUp:
		m.movePage(-g.Size.H)
	case input.ActionPageDown:
		m.movePage(g.Size.H)
	case input.ActionNextWord, input.ActionPrevWord, input.ActionWordEnd:
		m.moveWord(a, g)
	}
	return nil
}

func (c *copyMode) toColumn(x int) { c.at.X, c.column = x, x }

// selectFrom begins a selection at the cursor. With one it changes what that
// takes, or ends it if it takes that already.
func (c *copyMode) selectFrom(lines bool) {
	switch {
	case c.anchor == nil:
		at := c.at
		c.anchor = &at
	case c.lines == lines:
		c.anchor = nil
	}
	c.lines = lines
}

// linesBelow counts those between the cursor and the end of the screen.
func (m Model) linesBelow(g domain.Grid) int {
	st, _ := m.backend.State(m.copyMode.of.pane)
	return max(st.LiveTop()+g.Size.H-1-m.copyMode.at.Line, 0)
}

// moveLines goes n lines down, or up, as near to the column as the line there
// allows.
func (m *Model) moveLines(n int) {
	c := m.copyMode
	c.at.Line += n
	g, ok := m.fitCopyMode()
	// Another machine can take a while to send the line.
	if y := c.at.Line - g.Top; ok && y >= 0 && y < g.Size.H {
		c.at.X = charStart(g, min(c.column, lineEnd(g, y)), y)
	}
}

// movePage scrolls by n lines and takes the cursor along.
func (m *Model) movePage(n int) {
	m.scrollCopyMode(n)
	m.moveLines(n)
}

// scrollCopyMode moves the view and leaves the cursor where it is, though that
// may no longer show.
func (m *Model) scrollCopyMode(n int) {
	c := m.copyMode
	st, ok := m.backend.State(c.of.pane)
	if !ok || c.altScreen || !m.backend.Connected() {
		return
	}
	first, screen := c.history(st)
	m.setTop(c.of.pane, min(max(m.topOf(c.of.pane)+n, first), screen))
}

// wheelCopyMode scrolls, and keeps the cursor in sight.
func (m *Model) wheelCopyMode(n int) {
	g, ok := m.fitCopyMode()
	if !ok || m.copyMode.altScreen {
		return
	}
	m.scrollCopyMode(n)
	c, top := m.copyMode, m.topOf(m.copyMode.of.pane)
	m.moveLines(min(max(c.at.Line, top), top+g.Size.H-1) - c.at.Line)
}

// moveWord goes on to the next line, or back to the one before, where the
// cursor's own has no more words. A blank line counts as a word, as in vim.
func (m *Model) moveWord(a input.Action, g domain.Grid) {
	c := m.copyMode
	x, found := wordFrom(g, c.at.X, c.at.Line-g.Top, a)
	if !found {
		by, from := 1, -1
		if a == input.ActionPrevWord {
			by, from = -1, g.Size.W
		}
		before := c.at
		c.column = c.at.X
		m.moveLines(by)
		if m.copyMode == nil {
			return
		}
		next, ok := m.shownGrid(c.of.pane)
		switch {
		case !ok:
			return
		case c.at.Line != before.Line:
			x, _ = wordFrom(next, from, c.at.Line-next.Top, a)
		case a == input.ActionPrevWord:
			x = 0
		default:
			x = max(lineEnd(next, c.at.Line-next.Top), before.X)
		}
	}
	c.toColumn(x)
}

// wordFrom finds where a goes on from column x of a row, which is -1 before its
// start and the row's width past its end. It returns 0 and false if there is no
// such word.
func wordFrom(g domain.Grid, x, y int, a input.Action) (to int, found bool) {
	w := g.Size.W
	kind := func(x int) cellKind { return kindOf(g, x, y) }
	if a == input.ActionPrevWord {
		x--
		for x >= 0 && kind(x) == blankCell {
			x--
		}
		if x < 0 {
			return 0, false
		}
		for x > 0 && kind(x-1) == kind(x) {
			x--
		}
		return x, true
	}

	if a == input.ActionNextWord && x >= 0 {
		for here := kind(x); x < w && here != blankCell && kind(x) == here; {
			x++
		}
	} else {
		x += max(g.At(x, y).Width, 1)
	}
	for x < w && kind(x) == blankCell {
		x++
	}
	if x >= w {
		return 0, false
	}
	if a == input.ActionWordEnd {
		for x < w-1 && kind(x+1) == kind(x) {
			x++
		}
		x = charStart(g, x, y)
	}
	return x, true
}

// clickInCopyMode puts the cursor under the mouse. What was selected with the
// keyboard goes, since the mouse may now select something else.
func (m *Model) clickInCopyMode(w domain.WindowView, p domain.Point) {
	g, ok := m.fitCopyMode()
	if !ok {
		return
	}
	c := m.copyMode
	c.anchor = nil
	y := p.Y - w.Content.Y
	c.at.Line = g.Top + y
	c.toColumn(charStart(g, min(p.X-w.Content.X, g.Size.W-1), y))
	m.fitCopyMode()
}

// selected returns the ends of the selection in the order of the text.
func (c *copyMode) selected() (from, to domain.Place, ok bool) {
	if c.anchor == nil {
		return from, to, false
	}
	from, to = *c.anchor, c.at
	if to.Before(from) {
		from, to = to, from
	}
	return from, to, true
}

// copySelected asks for the text, which may reach far past the screen, and
// leaves copy mode at once: what is typed next is for the program.
func (m *Model) copySelected() tea.Cmd {
	c := m.copyMode
	from, to, ok := c.selected()
	if !ok {
		m.notice = "nothing is selected"
		if key := keyOf(m.keys.Keymap().Copy, "select"); key != "" {
			m.notice += ": press " + key + " and move first"
		}
		return nil
	}
	if !m.backend.Connected() {
		m.notice = "nothing copied, as the server does not answer"
		return nil
	}
	reply := m.backend.Text(c.of.pane, from, to, c.lines)
	turn := m.clipboard.takeTurn()
	m.leaveCopyMode(false)
	return func() tea.Msg {
		text, ok := <-reply
		if !ok {
			text.Err = errors.New("no answer")
		}
		return copyTextMsg{turn: turn, text: text}
	}
}

func (m *Model) copyTextCame(msg copyTextMsg) tea.Cmd {
	text := msg.text.Text
	switch {
	case msg.text.Err != nil:
		m.notice = "nothing copied: " + msg.text.Err.Error()
	case msg.turn != m.clipboard.turn: // something else was copied since
	case text == "":
		m.notice = "nothing copied: there is no text there"
	default:
		m.info = copiedInfo(text)
		return m.clipboard.copy(text)
	}
	return nil
}

func copiedInfo(text string) string {
	return fmt.Sprintf("copied %d characters", utf8.RuneCountInString(text))
}

func (m Model) drawCopySelection(scr uv.Screen, area domain.Rect, g domain.Grid) {
	c := m.copyMode
	from, to, ok := c.selected()
	if !ok {
		return
	}
	if c.lines {
		from.X, to.X = 0, g.Size.W-1
	}
	m.highlight(scr, area, selection{
		anchor: domain.Point{X: from.X, Y: from.Line - g.Top},
		head:   domain.Point{X: to.X, Y: to.Line - g.Top},
	})
}

func (m Model) copyCursor(area domain.Rect, g domain.Grid) *tea.Cursor {
	at := m.copyMode.at
	y := at.Line - g.Top
	x := charStart(g, at.X, y)
	if y < 0 || y >= min(g.Size.H, area.H) || x >= area.W {
		return nil
	}
	cursor := tea.NewCursor(area.X+x, area.Y+y)
	cursor.Blink = false
	return cursor
}
