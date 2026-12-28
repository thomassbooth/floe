package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// answerSheet goes through the agents that ask something, the one that has
// waited longest first, at the bottom of the screen. The windows above it stay
// as they are, since the answer is often in them.
type answerSheet struct {
	selected paneAt
	// place is where the selected one was, so that the one after it is next
	// once it is gone.
	place int
	// settled is a question that was answered, which the list of agents can
	// still have for a moment.
	settled readingOf
	// leaders is set for one opened while no agent asks the user anything: it has the
	// questions that are with their leaders, which the user can answer too.
	leaders bool
	reading
}

const (
	// minSheet is how high the sheet is at least, if the screen is. The same
	// height for most questions keeps it from jumping between them.
	minSheet    = 16
	sheetMargin = 3
	// minPaddedSheet has blank lines at the edges, and minSpacedSheet between
	// its parts.
	minPaddedSheet = 10
	minSpacedSheet = 7
)

// asking returns the agents that wait for an answer of the user's, longest waiting first.
func (m Model) asking() []agentAt {
	return sortAgents(slices.DeleteFunc(m.allAgents(), func(a agentAt) bool { return !a.Agent.AsksUser() }))
}

func (m Model) askingLeaders() []agentAt {
	return sortAgents(slices.DeleteFunc(m.allAgents(), func(a agentAt) bool { return !a.Agent.AsksLeader }))
}

func (m *Model) openAnswerSheet() tea.Cmd {
	o := &answerSheet{leaders: len(m.asking()) == 0}
	if o.leaders && len(m.askingLeaders()) == 0 {
		m.info = "no agent is asking anything"
		return nil
	}
	if !m.openOverlay(o) {
		return nil
	}
	return agentListTick()
}

// items also brings the selection up to date with them.
func (o *answerSheet) items(m Model) []agentAt {
	items := m.asking()
	if o.leaders {
		// One may have come to be the user's since.
		items = append(items, m.askingLeaders()...)
	}
	items = slices.DeleteFunc(items, func(a agentAt) bool {
		q := a.Agent.Question
		return q != nil && o.settled == readingOf{agent: a.paneAt(), question: q.ID}
	})
	if len(items) == 0 {
		return nil
	}
	i := slices.IndexFunc(items, func(a agentAt) bool { return a.paneAt() == o.selected })
	if i < 0 {
		i = o.place % len(items)
	}
	o.selected, o.place = items[i].paneAt(), i
	return items
}

func (o *answerSheet) step(items []agentAt, by int) {
	o.place = (o.place + by + len(items)) % len(items)
	o.selected = items[o.place].paneAt()
}

// settle goes on to the next question, or closes the sheet after the last.
func (o *answerSheet) settle(m *Model, of readingOf) {
	o.settled = of
	if o.selected == of.agent {
		o.selected = paneAt{}
	}
	if len(o.items(*m)) == 0 {
		m.overlay = nil
	}
}

func (o *answerSheet) key(m *Model, k domain.Key) (domain.Command, bool) {
	if k.Code == domain.KeyEscape || k.Code == 'q' && k.Mod == 0 {
		return nil, true
	}
	items := o.items(*m)
	if len(items) == 0 {
		return nil, false
	}
	switch {
	case k.Code >= '1' && k.Code <= '9' && k.Mod == 0:
		o.answer(m, items[o.place], int(k.Code-'0'))
	case k.Code == domain.KeySpace && k.Mod == 0:
		o.scroll += o.page
	case k.Code == 'b' && k.Mod == 0:
		o.scroll = max(o.scroll-o.page, 0)
	case k.Code == domain.KeyDown || k.Code == 'j':
		o.scroll++
	case k.Code == domain.KeyUp || k.Code == 'k':
		o.scroll = max(o.scroll-1, 0)
	case k.Code == domain.KeyTab && k.Mod == domain.ModShift:
		o.step(items, -1)
	case k.Code == domain.KeyTab:
		o.step(items, 1)
	case k.Code == domain.KeyEnter:
		m.later = append(m.later, m.goToAgent(items[o.place]))
		return nil, true
	}
	return nil, false
}

// press answers with a click on an answer. One outside the sheet closes it and
// does what it does without it, as the windows there look no different.
func (o *answerSheet) press(m *Model, p domain.Point) (bool, bool) {
	v := o.layout(*m)
	if !v.box.Contains(p.X, p.Y) {
		return true, true
	}
	row := p.Y - v.box.Y
	switch {
	case v.picks[row] > 0:
		o.answer(m, v.items[o.place], v.picks[row])
	case v.next > 0 && row == v.next:
		o.step(v.items, 1)
	}
	return false, false
}

func (*answerSheet) paste(string) {}

func (o *answerSheet) wheel(m Model, p domain.Point) bool { return !o.layout(m).box.Contains(p.X, p.Y) }

type answerSheetView struct {
	box   domain.Rect
	lines []string
	items []agentAt
	// picks has the answer on each row of the box that has one, and next is
	// the row that names the agent after this one, or zero.
	picks    map[int]int
	next     int
	complete bool
}

// layout is shared by drawing and clicks, so a click always lands on the answer
// drawn there.
func (o *answerSheet) layout(m Model) answerSheetView {
	t := m.theme
	ground := panelStyle(t)
	v := answerSheetView{items: o.items(m), picks: map[int]int{}}
	width := m.width - m.sessionX
	margin := min(sheetMargin, width/16)
	inner := width - 2*margin

	var s said
	switch {
	case len(v.items) > 0:
		s = m.saying(v.items[o.place].Agent, ground, inner)
	case o.sent == readingOf{}:
		s.body = []saidLine{{text: ground.Foreground(t.BarDim).Render("No agent is asking anything any more.")}}
	}

	// Around it are the head, the keys, and blank lines between and at the
	// edges. The agent after this one takes a line, and a blank one.
	const around, teaser = 6, 2
	want := s.high() + around
	if len(v.items) > 1 && want+teaser+minWindowsLeft <= m.height {
		want += teaser
	}
	// To read a question whole is worth more than a few rows of the windows.
	high := min(max(minSheet, m.height*2/5, want), m.height)
	pad, gap := 0, 0
	if high >= minPaddedSheet {
		pad = 1
	}
	if high >= minSpacedSheet {
		gap = 1
	}
	room := high - 2*pad - 2*gap
	head, keys := high >= 3, high >= 2
	if head {
		room--
	}
	if keys {
		room--
	}

	put := func(l string) {
		l = ansi.Truncate(l, inner, "…")
		side := ground.Render(strings.Repeat(" ", margin))
		v.lines = append(v.lines, side+l+ground.Render(strings.Repeat(" ", inner-lipgloss.Width(l)))+side)
	}
	blank := func(n int) {
		for range n {
			put("")
		}
	}
	blank(pad)
	if head {
		put(o.head(m, v.items, inner))
		blank(gap)
	}
	var lines []saidLine
	if len(v.items) > 0 {
		lines, v.complete = o.fit(o.selected, s, room, ground.Foreground(t.Warn))
	} else {
		lines = s.body
	}
	for _, l := range lines {
		if l.pick > 0 {
			v.picks[len(v.lines)] = l.pick
		}
		put(l.text)
	}
	left := room - len(lines)
	if len(v.items) > 1 && left >= teaser {
		blank(left - 1)
		v.next = len(v.lines)
		put(m.sheetNext(v.items[(o.place+1)%len(v.items)], inner))
	} else {
		blank(left)
	}
	if keys {
		blank(gap)
		put(o.help(m, v, s, inner))
	}
	blank(pad)
	v.box = domain.Rect{X: m.sessionX, Y: m.height - len(v.lines), W: width, H: len(v.lines)}
	return v
}

// head says who asks, for how long, and how many do.
func (o *answerSheet) head(m Model, items []agentAt, width int) string {
	ground := panelStyle(m.theme)
	quiet := ground.Foreground(m.theme.BarDim)
	if len(items) == 0 {
		return ""
	}
	a := items[o.place]
	right := agentAge(a.since(), m.now())
	if right != "" && width >= minAgentList {
		right = "waiting " + right
		if a.Agent.AsksLeader {
			right = "asks its leader, " + right
		}
	}
	if len(items) > 1 {
		right = strings.TrimSpace(fmt.Sprintf("%s   %d of %d", right, o.place+1, len(items)))
	}
	look, _ := lookOf(a.Agent, m.theme)
	room := width - lipgloss.Width(right) - 2 - 2 // the marker, and a gap
	name := shorten(visible(agentListName(a)), room)
	left := ground.Foreground(look.color).Bold(true).Render(look.marker) + ground.Bold(true).Render(" "+name)
	where := m.agentWhere(a)
	if place := agentPlace(a.Agent); place != "" {
		where += " · " + place
	}
	if room -= lipgloss.Width(name) + 2; room >= minTitle {
		left += quiet.Render("  " + ansi.Truncate(where, room, "…"))
	}
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(right), 0)
	return left + ground.Render(strings.Repeat(" ", gap)) + quiet.Render(right)
}

// sheetNext is such as "Then  rate limits  Which limit should come first?".
func (m Model) sheetNext(a agentAt, width int) string {
	ground := panelStyle(m.theme)
	quiet := ground.Foreground(m.theme.BarDim)
	name := shorten(visible(agentListName(a)), max(width/3, minTitle))
	return ansi.Truncate(quiet.Render("Then  ")+ground.Render(name)+quiet.Render("  "+asksOnOneLine(a.Agent)), width, "…")
}

func asksOnOneLine(a domain.Agent) string {
	asks := a.Message
	if q, ok := pickable(a); ok {
		asks = q.Items[0].Text
	}
	return strings.Join(strings.Fields(visible(asks)), " ")
}

func (o *answerSheet) help(m Model, v answerSheetView, s said, width int) string {
	ground := panelStyle(m.theme)
	switch {
	case m.notice != "":
		return ground.Foreground(m.theme.Error).Render("✗ " + m.notice)
	case len(v.items) == 0:
		return keyHelp{{"esc", "close"}}.render(ground, m.theme)
	case s.question != "" && o.sent == o.of:
		return ground.Foreground(m.theme.BarDim).Render("Answering…")
	}
	var help keyHelp
	open := keyDoes{"enter", "go to window"}
	switch {
	case s.picks == 0:
		help = keyHelp{{"enter", "answer in its window"}}
	case !v.complete:
		help = keyHelp{{"space", "read the rest to answer"}, open}
	case s.picks == 1:
		help = keyHelp{{"1", "answer"}, open}
	default:
		help = keyHelp{{fmt.Sprintf("1-%d", s.picks), "answer"}, open}
	}
	if len(v.items) > 1 {
		help = append(help, keyDoes{"tab", "next"})
	}
	help = append(help, keyDoes{"esc", "later"})
	if help.width() > width && help[0].key == "space" {
		help[0].does = "read on"
	}
	for help.width() > width && len(help) > 1 {
		help = slices.Delete(help, 1, 2)
	}
	return help.render(ground, m.theme)
}

func (o *answerSheet) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	v := o.layout(m)
	o.seen(m.now(), v.complete)
	uv.NewStyledString(strings.Join(v.lines, "\n")).Draw(scr, uv.Rect(v.box.X, v.box.Y, v.box.W, v.box.H))
	return nil, true
}
