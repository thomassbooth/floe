package ui

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

const (
	// searchPause is how long typing has to stop before the server searches.
	searchPause = 100 * time.Millisecond
	// searchRefresh spaces out the searches that keep up with a program.
	searchRefresh = time.Second
	// searchPatience is how long keys wait for the match they are meant for.
	searchPatience = time.Second
)

// textSearch is what copy mode looks for. What is on the screen is matched here, as
// it is drawn, so that it follows each key and all that the program prints. The
// server searches the history, for the count and for where to go.
type textSearch struct {
	query  string
	finder *domain.Finder
	// back is set if it goes up.
	back bool
	// origin is where the cursor was when the prompt opened.
	origin spot

	// turn is that of the query as typed last, or of the last request for it.
	// What comes for an earlier one is of no use.
	turn int
	// asked is set once the server has been asked for the query, and due to have
	// it asked without a pause.
	// asking lasts until the answer is here.
	asked, due, asking bool
	// known is set once matches are those of query, and err if there was no answer.
	known   bool
	matches []domain.Match
	more    bool
	err     error
	// then is what to do once the answer is here.
	then func(*Model)
	// awaited is set while the keys typed wait in held for that.
	awaited bool
	held    []tea.Msg
	// stale is set when the pane has changed since, and refreshing while a timer
	// runs to search again. width was the pane's.
	stale, refreshing bool
	width             int
}

// spot is a place of the cursor and what the window showed then.
type spot struct {
	at          domain.Place
	column, top int
}

type (
	searchPauseMsg struct {
		of   *textSearch
		turn int
	}
	searchCameMsg struct {
		of     *textSearch
		turn   int
		answer domain.History
	}
	searchLateMsg struct {
		of   *textSearch
		turn int
	}
	searchAgainMsg struct{ of *textSearch }
)

// searchPrompt is the line over the status bar that a search is typed in.
type searchPrompt struct {
	*prompt
	// before is the search to go back to, if any.
	before *textSearch
}

func (m *Model) openSearch(back bool) {
	m.enterCopyMode()
	c := m.copyMode
	if c == nil {
		return
	}
	label := "Search down"
	if back {
		label = "Search up"
	}
	p := newPrompt(label, "", nil)
	of := c.of
	p.of = &of
	if !m.openOverlay(&searchPrompt{prompt: p, before: c.search}) {
		return
	}
	c.search = &textSearch{
		back: back, finder: domain.NewFinder(""),
		origin: spot{at: c.at, column: c.column, top: m.topOf(c.of.pane)},
	}
}

func (p *searchPrompt) key(m *Model, k domain.Key) (domain.Command, bool) {
	c := m.copyMode
	switch {
	case k.Code == domain.KeyEnter && len(p.text) > 0:
		s := c.search
		s.retype(string(p.text)) // it can have been pasted
		if s.then != nil {
			s.awaited = true
			s.due = !s.asked
		}
		return nil, true
	case k.Code == domain.KeyEnter, k.Code == domain.KeyEscape:
		m.goToSpot(c.search.origin)
		c.search = p.before
		return nil, true
	}
	return p.prompt.key(m, k)
}

func (p *searchPrompt) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	line := *p.prompt
	const keys = "enter keep · esc back "
	line.hints = []string{keys, ""}
	if s := m.copyMode.search; s.err != nil {
		line.err = s.err.Error()
	} else if s.known && len(m.copyMode.kept(m)) == 0 {
		line.err = noMatches
	} else if count := m.copyMode.matchCount(m); count != "" {
		line.hints = []string{count + " · " + keys, count + " "}
	}
	return line.draw(m, scr)
}

const noMatches = "no matches"

// retype takes the text as it is now. It reports whether that is another.
func (s *textSearch) retype(query string) bool {
	if query == s.query {
		return false
	}
	*s = textSearch{
		query: query, finder: domain.NewFinder(query), back: s.back, origin: s.origin,
		turn: s.turn + 1, refreshing: s.refreshing,
	}
	if query != "" {
		s.then = (*Model).goToFirstMatch
	}
	return true
}

// followSearch runs after each key: it has the server search once typing
// pauses, or at once if the user waits for it.
func (m *Model) followSearch() tea.Cmd {
	c := m.copyMode
	if c == nil || c.search == nil {
		return nil
	}
	s := c.search
	if p, open := m.overlay.(*searchPrompt); open && s.retype(string(p.text)) {
		if s.query == "" {
			m.goToSpot(s.origin)
			return nil
		}
		return m.after(searchPause, searchPauseMsg{of: s, turn: s.turn})
	}
	var late tea.Cmd
	if s.due {
		late = m.askSearch()
	}
	if s.awaited {
		late = tea.Batch(late, m.after(searchPatience, searchLateMsg{of: s, turn: s.turn}))
	}
	return late
}

func (m *Model) searchPaused(msg searchPauseMsg) tea.Cmd {
	if !m.searches(msg.of, msg.turn) || msg.of.asked {
		return nil
	}
	return m.askSearch()
}

// searches reports whether turn of s is what copy mode still looks for.
func (m Model) searches(s *textSearch, turn int) bool {
	return m.copyMode != nil && m.copyMode.search == s && s.turn == turn
}

func (m *Model) askSearch() tea.Cmd {
	c := m.copyMode
	s := c.search
	s.turn++
	s.asked, s.asking, s.due, s.stale = true, true, false, false
	if g, ok := m.shownGrid(c.of.pane); ok {
		s.width = g.Size.W
	}
	turn, reply := s.turn, m.backend.Search(c.of.pane, s.query)
	return func() tea.Msg {
		answer, ok := <-reply
		if !ok {
			answer.Err = errors.New("no answer")
		}
		return searchCameMsg{of: s, turn: turn, answer: answer}
	}
}

func (m *Model) searchCame(msg searchCameMsg) tea.Cmd {
	s := msg.of
	if !m.searches(s, msg.turn) {
		return nil
	}
	s.asking = false
	if msg.answer.Err != nil {
		s.stale = true
		if !s.known {
			s.err = msg.answer.Err
		}
		if s.awaited {
			m.notice = "the search failed: " + msg.answer.Err.Error()
		}
		s.then = nil
		return m.playHeld(s)
	}
	s.known, s.err = true, nil
	s.matches, s.more = msg.answer.Matches, msg.answer.More
	if then := s.then; then != nil {
		s.then = nil
		then(m)
	}
	return m.playHeld(s)
}

func (m *Model) searchLate(msg searchLateMsg) tea.Cmd {
	if !m.searches(msg.of, msg.turn) || !msg.of.awaited {
		return nil
	}
	msg.of.then = nil // the cursor may be somewhere else by then
	cmd := m.playHeld(msg.of)
	m.notice = "the search takes long"
	return cmd
}

// awaitsMatch keeps what is typed for when the match it is meant for is there,
// so that typing ahead does the same however far the server is. Leaving copy
// mode never waits.
func (m *Model) awaitsMatch(msg tea.Msg) bool {
	if m.copyMode == nil || m.copyMode.search == nil || !m.copyMode.search.awaited || m.overlay != nil {
		return false
	}
	if key, ok := msg.(tea.KeyPressMsg); ok {
		if k, ok := toDomainKey(tea.Key(key)); ok && m.keys.Runs(k, input.ActionLeaveCopy) {
			return false
		}
	}
	m.copyMode.search.held = append(m.copyMode.search.held, msg)
	return true
}

// playHeld does what was typed meanwhile.
func (m *Model) playHeld(s *textSearch) tea.Cmd {
	held := s.held
	s.awaited, s.held = false, nil
	var cmds []tea.Cmd
	for _, msg := range held {
		next, cmd := m.update(msg)
		*m = next
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

// searchStale is for news of the pane, which can have more matches.
func (m *Model) searchStale() {
	if m.copyMode != nil && m.copyMode.search != nil {
		m.copyMode.search.stale = true
	}
}

// refreshSearch searches again in a moment if the matches known are out of date.
func (m *Model) refreshSearch() tea.Cmd {
	if m.copyMode == nil || m.copyMode.search == nil || !m.backend.Connected() {
		return nil
	}
	s := m.copyMode.search
	if g, ok := m.shownGrid(m.copyMode.of.pane); ok && s.known && g.Size.W != s.width {
		s.stale = true
	}
	if !s.stale || !s.asked || s.asking || s.refreshing {
		return nil
	}
	s.refreshing = true
	return m.after(searchRefresh, searchAgainMsg{of: s})
}

func (m *Model) searchAgain(msg searchAgainMsg) tea.Cmd {
	s := msg.of
	s.refreshing = false
	// The next draw sets the timer again, if an answer is on its way.
	if !m.searches(s, s.turn) || !s.asked || !s.stale || s.asking {
		return nil
	}
	return m.askSearch()
}

// kept are the matches on lines that are still there.
func (c *copyMode) kept(m Model) []domain.Match {
	s := c.search
	if s == nil || !s.known {
		return nil
	}
	st, _ := m.backend.State(c.of.pane)
	first, _ := c.history(st)
	i, _ := slices.BinarySearchFunc(s.matches, first, func(a domain.Match, first int) int { return cmp.Compare(a.Line, first) })
	return s.matches[i:]
}

// matchCount is such as "3 of 12", or "12 matches" when the cursor is on none.
func (c *copyMode) matchCount(m Model) string {
	if c == nil || c.search == nil || c.search.query == "" {
		return ""
	}
	s := c.search
	switch {
	case !s.known && s.err != nil:
		return "search failed"
	case !s.known:
		return "…"
	}
	matches := c.kept(m)
	if len(matches) == 0 {
		return noMatches
	}
	total := fmt.Sprint(len(matches))
	if s.more {
		total += "+"
	}
	i, found := slices.BinarySearchFunc(matches, c.at, func(a domain.Match, at domain.Place) int {
		return cmp.Or(cmp.Compare(a.Line, at.Line), inMatch(a, at.X))
	})
	switch {
	case found:
		return fmt.Sprintf("%d of %s", i+1, total)
	case total == "1":
		return "1 match"
	}
	return total + " matches"
}

// inMatch is 0 if x is in the match, and else which of the two is first.
func inMatch(a domain.Match, x int) int {
	switch {
	case x < a.From:
		return 1
	case x > a.To:
		return -1
	}
	return 0
}

func (m *Model) goToFirstMatch() {
	c := m.copyMode
	by := 1
	if c.search.back {
		by = -1
	}
	if next, ok := m.matchFrom(c.search.origin.at, by); ok {
		m.goToMatch(next)
		return
	}
	m.goToSpot(c.search.origin)
}

// matchFrom is the nearest match after a place, or with by -1 before it. Past
// the last one it goes on with the first.
func (m Model) matchFrom(from domain.Place, by int) (next domain.Match, ok bool) {
	matches := m.copyMode.kept(m)
	if len(matches) == 0 {
		return next, false
	}
	i, on := slices.BinarySearchFunc(matches, from, func(a domain.Match, from domain.Place) int {
		return cmp.Or(cmp.Compare(a.Line, from.Line), cmp.Compare(a.From, from.X))
	})
	if by < 0 {
		i--
	} else if on {
		i++
	}
	return matches[(i+len(matches))%len(matches)], true
}

// stepMatch goes to the next match in the direction of the search, or against
// it with by -1.
func (m *Model) stepMatch(by int) {
	c := m.copyMode
	s := c.search
	switch {
	case s == nil:
		m.notice = "nothing to search for"
		if key := keyOf(m.keys.Keymap().Copy, "search"); key != "" {
			m.notice += ": press " + key + " first"
		}
		return
	case !m.backend.Connected():
		m.notice = "no search, as the server does not answer"
		return
	}
	if s.back {
		by = -by
	}
	step := func(m *Model) {
		if next, ok := m.matchFrom(m.copyMode.at, by); ok {
			m.goToMatch(next)
			return
		}
		m.notice = "no matches for " + s.query
	}
	next, ok := m.matchFrom(c.at, by)
	onward := ok && c.at.Before(domain.Place{Line: next.Line, X: next.From}) == (by > 0)
	g, _ := m.shownGrid(c.of.pane)
	if s.known && g.Size.W == s.width && (onward || !s.stale) {
		step(m)
		return
	}
	// There can be more matches by now than those to begin again from, or fewer
	// if the window was made narrower.
	s.then, s.awaited, s.due = step, true, true
}

// goToMatch puts the cursor on a match, amid what is around it if that does not
// show yet.
func (m *Model) goToMatch(a domain.Match) {
	c := m.copyMode
	g, ok := m.shownGrid(c.of.pane)
	st, known := m.backend.State(c.of.pane)
	if !ok || !known {
		return
	}
	if hidden := a.Line < g.Top || a.Line >= g.Top+g.Size.H; hidden && !c.altScreen && m.backend.Connected() {
		first, screen := c.history(st)
		m.setTop(c.of.pane, min(max(a.Line-g.Size.H/2, first), screen))
	}
	c.at.Line = a.Line
	c.toColumn(a.From)
	m.fitCopyMode()
}

func (m *Model) goToSpot(to spot) {
	c := m.copyMode
	c.at, c.column = to.at, to.column
	if !c.altScreen && m.backend.Connected() {
		m.setTop(c.of.pane, to.top)
	}
	m.fitCopyMode()
}

// drawMatches highlights what a search finds on the screen: the match with the
// cursor if current is set, or else the others.
func (m Model) drawMatches(scr uv.Screen, area domain.Rect, g domain.Grid, current bool) {
	c := m.copyMode
	if c.search == nil {
		return
	}
	fg, bg := m.theme.BarFg, m.theme.MatchBg
	if current {
		fg, bg = m.theme.BarBg, m.theme.Warn
	}
	for y := range min(g.Size.H, area.H) {
		for _, cells := range c.search.finder.In(g.Size.W, func(x int) (string, int) {
			cell := g.At(x, y)
			return cell.Content, cell.Width
		}) {
			at := g.Top+y == c.at.Line && inMatch(domain.Match{From: cells[0], To: cells[1]}, c.at.X) == 0
			if at != current {
				continue
			}
			row := selection{anchor: domain.Point{X: cells[0], Y: y}, head: domain.Point{X: cells[1], Y: y}}
			paintOver(scr, area, row, fg, bg)
		}
	}
}
