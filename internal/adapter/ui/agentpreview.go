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

// agentPreview says more about the agent selected in the list. What it asks can
// be answered there, but only once all of it has been on the screen.
type agentPreview struct {
	lines []string
	// question is the one that can be answered by picking one of so many
	// answers, if any can.
	question string
	answers  int
	// complete is set once the end shows, which takes scrolling a long text.
	complete bool
}

// reading is how far the user got in the preview.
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

const (
	previewMargin = 3
	answerIndent  = 3
)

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

func (o *agentList) preview(m Model, a agentAt, width, height int) agentPreview {
	t := m.theme
	ground := lipgloss.NewStyle().Background(t.BarBg).Foreground(t.BarFg)
	quiet := ground.Foreground(t.BarDim)
	inner := width - 2*previewMargin
	var p agentPreview

	look, _ := lookOf(a.Agent, t)
	state := ground.Foreground(look.color).Bold(true).Render(agentStatus(a.Agent))
	place := shorten(agentPlace(a.Agent), inner-lipgloss.Width(state)-2)
	gap := max(inner-lipgloss.Width(state)-lipgloss.Width(place), 0)
	head := state + ground.Render(strings.Repeat(" ", gap)) + quiet.Render(place)

	var body, answers []string
	add := func(to *[]string, style lipgloss.Style, text string) {
		for _, l := range wrapped(text, inner) {
			*to = append(*to, style.Render(l))
		}
	}
	q, can := pickable(a.Agent)
	switch {
	case can:
		p.question = q.ID
		p.answers = len(q.Items[0].Options)
		if q.Kind == domain.QuestionPermission && q.Items[0].Header != "" {
			add(&body, quiet, q.Items[0].Header)
			body = append(body, "")
		}
		add(&body, ground, q.Items[0].Text)
		for i, option := range q.Items[0].Options {
			for j, l := range wrapped(option.Label, inner-answerIndent) {
				number := strings.Repeat(" ", answerIndent)
				if j == 0 {
					number = fmt.Sprintf("%-*d", answerIndent, i+1)
				}
				answers = append(answers, ground.Foreground(t.Warn).Bold(true).Render(number)+ground.Render(l))
			}
			if option.Description != "" {
				for _, l := range wrapped(option.Description, inner-answerIndent) {
					answers = append(answers, quiet.Render(strings.Repeat(" ", answerIndent)+l))
				}
			}
		}
	case a.Agent.Message != "":
		add(&body, ground, a.Agent.Message)
	}
	if !can && a.Agent.State == domain.AgentBlocked {
		body = append(body, "")
		add(&body, quiet, "It has to be answered in its window.")
	}
	if len(body) == 0 {
		for _, task := range a.Agent.Tasks {
			look := taskLook(task, m)
			mark := ground.Foreground(look.color).Render(look.marker)
			body = append(body, mark+ground.Render(" "+ansi.Truncate(visible(taskName(task)), inner-2, "…")))
		}
	}

	if of := (readingOf{agent: a.paneAt(), question: p.question}); of != o.of {
		o.of, o.scroll = of, 0
	}
	// Above and below are the margin, the head and a blank line each.
	room := height - 4
	if len(answers) > room/2 {
		// Too many to always show, they are read like the rest.
		body = append(append(body, ""), answers...)
		answers = nil
	}
	if len(answers) > 0 {
		room -= len(answers) + 1
	}
	over := len(body) > room
	if over {
		room-- // for how much more there is
	}
	o.page = max(room, 1)
	o.scroll = min(o.scroll, max(len(body)-room, 0))
	end := min(o.scroll+room, len(body))
	p.complete = end == len(body)

	lines := append([]string{"", head, ""}, body[o.scroll:end]...)
	if over {
		more := ""
		if left := len(body) - end; left == 1 {
			more = "↓ 1 more line"
		} else if left > 1 {
			more = fmt.Sprintf("↓ %d more lines", left)
		}
		lines = append(lines, ground.Foreground(t.Warn).Render(more))
	}
	if len(answers) > 0 {
		lines = append(append(lines, ""), answers...)
	}
	side := ground.Render(strings.Repeat(" ", previewMargin))
	for i := range height {
		var l string
		if i < len(lines) {
			l = ansi.Truncate(lines[i], inner, "…")
		}
		p.lines = append(p.lines, side+l+ground.Render(strings.Repeat(" ", inner-lipgloss.Width(l)))+side)
	}
	return p
}

// agentStatus is the heading of the preview.
func agentStatus(a domain.Agent) string {
	if a.State == domain.AgentBlocked {
		return "Waiting for you"
	}
	s := a.Status()
	return strings.ToUpper(s[:min(len(s), 1)]) + s[min(len(s), 1):]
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

// shown takes note of what was drawn. Only that can be answered.
func (o *agentList) shown(m Model, v agentListView) {
	if o.of.question != "" && v.preview.complete && o.read != o.of {
		o.read, o.readAt = o.of, m.now()
	}
}

type answeredMsg struct {
	list   *agentList
	of     readingOf
	result domain.Result
}

func (o *agentList) answer(m *Model, a agentAt, pick int) {
	q, ok := pickable(a.Agent)
	if !ok {
		return
	}
	of := readingOf{agent: a.paneAt(), question: q.ID}
	if of != o.read || of == o.sent || pick > len(q.Items[0].Options) || m.now().Sub(o.readAt) < answerPause {
		return
	}
	backend := m.backend
	if a.on != m.view {
		backend = a.on.link
	}
	if backend == nil {
		return
	}
	o.sent = of
	reply := backend.Request(domain.AnswerAgent{Pane: a.Pane, Question: q.ID, Answers: []domain.Answer{{Picks: []int{pick}}}})
	m.later = append(m.later, func() tea.Msg { return answeredMsg{list: o, of: of, result: <-reply} })
}

// answered lets a question be answered again if that did not work.
func (m *Model) answered(msg answeredMsg) {
	if msg.result.Err == nil {
		return
	}
	m.notice = msg.result.Err.Error()
	if msg.list.sent == msg.of {
		msg.list.sent = readingOf{}
	}
}
