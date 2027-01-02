package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// reading is how far the user got in what an agent says, in the list of agents
// or the answer sheet. A question can be answered there, but only once all of it
// has been on the screen.
type reading struct {
	// of is what scroll is for, and page the lines that show at once.
	of           readingOf
	scroll, page int
	// shown is how much of the question has been on the screen, from its start and
	// without a gap, counted as in saidLine.asks.
	shown int
	drawn drawnPage
	// read is the question last seen to its end, and readAt when. sent is one
	// whose answer is on its way.
	read   readingOf
	readAt time.Time
	sent   readingOf
}

type readingOf struct {
	agent    paneAt
	question string
}

// drawnPage is what the last frame has of a question. Bubble Tea writes the latest
// frame at times of its own and does not say when, so a page can be replaced before
// it is written. It counts once it has stood for pagePause since Bubble Tea had it.
type drawnPage struct {
	of readingOf
	extent
	// since is zero until Bubble Tea has the frame.
	since time.Time
}

// pagePause is many times what lies between two frames that Bubble Tea writes, and
// less than anyone takes to read a page.
const pagePause = 100 * time.Millisecond

// answerPause is how long a question has to have been read. A key pressed as one
// question takes the place of another was meant for the first.
const answerPause = 300 * time.Millisecond

const answerIndent = 3

// pickable returns the question if picking one of its options answers it. The
// text of a permission has all that its dialog shows, such as the command.
func pickable(a domain.Agent) (*domain.Question, bool) {
	q := a.Question.ForUser()
	if a.State != domain.AgentBlocked || q == nil || len(q.Items) != 1 || q.Items[0].Multi {
		return nil, false
	}
	n := len(q.Items[0].Options)
	return q, n > 0 && n <= 9
}

// saidLine is a line of what an agent says. pick is the number of the answer it
// is part of, if it is. asks is how many characters, spaces aside, it has of a
// question that can be answered. However wide the lines, their sum is the same.
type saidLine struct {
	text string
	pick int
	asks int
}

func asked(lines []saidLine) int {
	n := 0
	for _, l := range lines {
		n += l.asks
	}
	return n
}

func letters(text string) int {
	return utf8.RuneCountInString(text) - strings.Count(text, " ")
}

// said is all there is to tell of an agent, wrapped to a width.
type said struct {
	body, answers []saidLine
	// question is the one that can be answered by picking one of so many
	// answers, if any can.
	question string
	picks    int
}

func (m Model) saying(a domain.Agent, ground lipgloss.Style, width int) said {
	quiet := ground.Foreground(m.theme.BarDim)
	number := ground.Foreground(m.theme.Warn).Bold(true)
	var s said
	q, can := pickable(a)
	add := func(style lipgloss.Style, text string) {
		for _, l := range wrapped(text, width) {
			line := saidLine{text: style.Render(l)}
			if can {
				line.asks = letters(l)
			}
			s.body = append(s.body, line)
		}
	}
	switch {
	case can:
		s.question = q.ID
		s.picks = len(q.Items[0].Options)
		if q.Kind == domain.QuestionPermission && q.Items[0].Header != "" {
			add(quiet, q.Items[0].Header)
			s.body = append(s.body, saidLine{})
		}
		add(ground, q.Items[0].Text)
		if dir := q.Items[0].Dir; dir != "" {
			s.body = append(s.body, saidLine{})
			add(quiet, "Runs in "+dir)
		}
		for i, option := range q.Items[0].Options {
			label, numbered, labelled, pick := option.Label, number, ground, i+1
			if option.InWindow {
				label, numbered, labelled, pick = label+" (only in its window)", quiet, quiet, 0
			}
			for j, l := range wrapped(label, width-answerIndent) {
				n := strings.Repeat(" ", answerIndent)
				if j == 0 {
					n = fmt.Sprintf("%-*d", answerIndent, i+1)
				}
				s.answers = append(s.answers, saidLine{text: numbered.Render(n) + labelled.Render(l), pick: pick, asks: letters(l)})
			}
			if option.Description != "" {
				for _, l := range wrapped(option.Description, width-answerIndent) {
					s.answers = append(s.answers, saidLine{text: quiet.Render(strings.Repeat(" ", answerIndent) + l), pick: i + 1, asks: letters(l)})
				}
			}
		}
	case a.Message.Any():
		add(ground, a.Message.ForUser())
	}
	if !can && a.State == domain.AgentBlocked {
		if len(s.body) > 0 {
			s.body = append(s.body, saidLine{})
		}
		add(quiet, "It has to be answered in its window.")
	}
	if len(s.body) == 0 {
		doing := agentDoing(a)
		switch {
		case doing != "":
			add(ground, doing)
			if len(a.Subagents) > 0 {
				s.body = append(s.body, saidLine{})
			}
		case len(a.Subagents) == 0 && !a.Failed:
			add(quiet, "It has not said what it is working on.")
		}
		for _, task := range a.Subagents {
			look := subagentLook(task, m)
			mark := ground.Foreground(look.color).Render(look.marker)
			s.body = append(s.body, saidLine{text: mark + ground.Render(" "+ansi.Truncate(visible(subagentName(task)), width-2, "…"))})
		}
	}
	return s
}

// high is how many rows it takes to show all of it.
func (s said) high() int {
	if len(s.answers) == 0 {
		return len(s.body)
	}
	return len(s.body) + 1 + len(s.answers)
}

// extent is how far what fits on the screen goes: whether the end is among it, and
// from where to where in the question, counted as reading.shown is.
type extent struct {
	complete    bool
	from, shown int
}

// fit returns what to show in room rows. It never leaves out a part of a question
// that has yet to be on the screen, however far the user scrolled or the text moved
// as the screen changed its size.
func (r *reading) fit(now time.Time, agent paneAt, s said, room int, more lipgloss.Style) ([]saidLine, extent) {
	r.count(now)
	if of := (readingOf{agent: agent, question: s.question}); of != r.of {
		r.of, r.scroll, r.shown = of, 0, 0
	}
	body, answers := s.body, s.answers
	if s.high() > room && (len(answers) > room/2 || len(answers)+1 >= room) {
		// Too many to always show, they are read like the rest.
		body = append(append(body, saidLine{}), answers...)
		answers = nil
	}
	if len(answers) > 0 {
		room -= len(answers) + 1
	}
	over := len(body) > room
	counted := over && room > 1
	if counted {
		room-- // for how much more there is
	}
	r.page = max(room, 1)
	r.scroll = min(r.scroll, max(len(body)-room, 0), r.unseen(body))
	end := min(r.scroll+room, len(body))
	lines := slices.Clone(body[r.scroll:end])
	to := extent{complete: end == len(body), from: asked(body[:r.scroll]), shown: asked(body[:end])}
	if to.complete {
		to.shown += asked(answers)
	}
	if counted {
		var left string
		if n := len(body) - end; n == 1 {
			left = "↓ 1 more line"
		} else if n > 1 {
			left = fmt.Sprintf("↓ %d more lines", n)
		}
		lines = append(lines, saidLine{text: more.Render(left)})
	}
	if len(answers) > 0 {
		lines = append(append(lines, saidLine{}), answers...)
	}
	return lines, to
}

// unseen is the first line with some of the question that has yet to be on the
// screen, or how many lines there are.
func (r *reading) unseen(lines []saidLine) int {
	n := 0
	for i, l := range lines {
		if n += l.asks; n > r.shown {
			return i
		}
	}
	return len(lines)
}

// wrapped breaks a text into lines at spaces and after hyphens, or within a word
// that is wider than a line. None is wider than asked, as the end of one that is
// would be cut off. ansi.Wrap makes such lines.
func wrapped(text string, width int) []string {
	var lines []string
	for _, l := range strings.Split(visible(text), "\n") {
		lines = append(lines, wrapLine(l, max(width, 1))...)
	}
	return lines
}

func wrapLine(rest string, width int) []string {
	var lines []string
	for {
		at, used, breakAt := 0, 0, 0
		begun, inWord := false, false // so that no indent or dash is left by itself
		for at < len(rest) {
			cluster, w := ansi.FirstGraphemeCluster(rest[at:], ansi.GraphemeWidth)
			if used+w > width && at > 0 {
				if cluster == " " {
					breakAt = at
				}
				break
			}
			at += len(cluster)
			used += w
			switch {
			case cluster == " ":
				inWord = false
				if begun {
					breakAt = at
				}
			case cluster != "-":
				begun, inWord = true, true
			default:
				begun = true
				if inWord {
					breakAt = at
				}
			}
		}
		if at == len(rest) {
			return append(lines, rest)
		}
		if breakAt == 0 {
			breakAt = at
		}
		lines = append(lines, strings.TrimRight(rest[:breakAt], " "))
		if rest = strings.TrimLeft(rest[breakAt:], " "); rest == "" {
			return lines
		}
	}
}

// visible shows what would otherwise change or hide part of a text, such as
// escape sequences and marks that turn its direction.
func visible(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || unicode.IsPrint(r) {
			return r
		}
		return '\uFFFD'
	}, strings.ReplaceAll(strings.TrimRight(text, "\n"), "\t", "    "))
}

// seen takes note of what was drawn.
func (r *reading) seen(now time.Time, to extent) {
	r.count(now)
	if r.drawn.of != r.of || r.drawn.extent != to {
		r.drawn = drawnPage{of: r.of, extent: to}
	}
}

// count has the page on the screen count as shown, if it stood for long enough. Only
// a question that was shown to its end can be answered.
func (r *reading) count(now time.Time) {
	d := r.drawn
	if d.since.IsZero() || now.Sub(d.since) < pagePause || d.of != r.of {
		return
	}
	r.shown = max(r.shown, d.shown)
	if d.of.question != "" && d.complete && r.read != d.of {
		r.read, r.readAt = d.of, d.since
	}
}

type handedOverMsg struct {
	by   *reading
	page drawnPage
}

// handOver returns a command for after a draw. Its message is handled only once
// Bubble Tea has the frame, for which it can have to wait while the terminal is slow.
func (r *reading) handOver() tea.Cmd {
	page := r.drawn
	if page.of.question == "" || !page.since.IsZero() {
		return nil
	}
	return func() tea.Msg { return handedOverMsg{by: r, page: page} }
}

func (r *reading) handedOver(now time.Time, page drawnPage) {
	if r.drawn == page {
		r.drawn.since = now
	}
}

type answeredMsg struct {
	by     *reading
	of     readingOf
	result domain.Result
}

func (r *reading) answer(m *Model, a agentAt, pick int) {
	q, ok := pickable(a.Agent)
	if !ok {
		return
	}
	r.count(m.now())
	of := readingOf{agent: a.paneAt(), question: q.ID}
	answers := []domain.Answer{{Picks: []int{pick}}}
	if of != r.read || of == r.sent || q.Check(answers) != nil || m.now().Sub(r.readAt) < answerPause {
		return
	}
	backend := m.backend
	if a.on != m.view {
		backend = a.on.link
	}
	if backend == nil {
		return
	}
	r.sent = of
	reply := backend.Request(domain.AnswerAgent{Pane: a.Pane, Question: q.ID, Answers: answers})
	m.later = append(m.later, func() tea.Msg { return answeredMsg{by: r, of: of, result: <-reply} })
}

// answered lets a question be answered again if that did not work.
func (m *Model) answered(msg answeredMsg) {
	if msg.result.Err == nil {
		if s, ok := m.overlay.(*answerSheet); ok && msg.by == &s.reading {
			s.settle(m, msg.of)
		}
		return
	}
	m.notice = msg.result.Err.Error()
	if msg.by.sent == msg.of {
		msg.by.sent = readingOf{}
	}
}
