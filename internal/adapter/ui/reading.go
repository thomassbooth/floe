package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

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

// answerPause is how long a question has to have been read. A key pressed as one
// question takes the place of another was meant for the first.
const answerPause = 300 * time.Millisecond

const answerIndent = 3

// pickable returns the question if picking one of its options answers it. The
// text of a permission has all that its dialog shows, such as the command.
func pickable(a domain.Agent) (*domain.Question, bool) {
	q := a.Question
	if a.State != domain.AgentBlocked || q == nil || len(q.Items) != 1 || q.Items[0].Multi {
		return nil, false
	}
	n := len(q.Items[0].Options)
	return q, n > 0 && n <= 9
}

// saidLine is a line of what an agent says. pick is the number of the answer it
// is part of, if it is.
type saidLine struct {
	text string
	pick int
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
	add := func(style lipgloss.Style, text string) {
		for _, l := range wrapped(text, width) {
			s.body = append(s.body, saidLine{text: style.Render(l)})
		}
	}
	q, can := pickable(a)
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
				s.answers = append(s.answers, saidLine{text: numbered.Render(n) + labelled.Render(l), pick: pick})
			}
			if option.Description != "" {
				for _, l := range wrapped(option.Description, width-answerIndent) {
					s.answers = append(s.answers, saidLine{text: quiet.Render(strings.Repeat(" ", answerIndent) + l), pick: i + 1})
				}
			}
		}
	case a.Message != "":
		add(ground, a.Message)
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

// fit returns what to show in room rows, and whether the end is among it.
func (r *reading) fit(agent paneAt, s said, room int, more lipgloss.Style) (lines []saidLine, complete bool) {
	if of := (readingOf{agent: agent, question: s.question}); of != r.of {
		r.of, r.scroll = of, 0
	}
	body, answers := s.body, s.answers
	if len(answers) > room/2 && s.high() > room {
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
	r.scroll = min(r.scroll, max(len(body)-room, 0))
	end := min(r.scroll+room, len(body))
	lines = append(lines, body[r.scroll:end]...)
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
	return lines, end == len(body)
}

func wrapped(text string, width int) []string {
	return strings.Split(ansi.Wrap(visible(text), max(width, 1), ""), "\n")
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

// seen takes note of what was drawn. Only that can be answered.
func (r *reading) seen(now time.Time, complete bool) {
	if r.of.question != "" && complete && r.read != r.of {
		r.read, r.readAt = r.of, now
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
