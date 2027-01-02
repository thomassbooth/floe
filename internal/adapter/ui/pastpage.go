package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// pastPage fills the screen with what agents did while the user was away: a line
// through time for each.
type pastPage struct {
	*pastLook
	selected paneAt
	top      int
}

func (m *Model) openPast() tea.Cmd {
	look, cmd := m.askPast()
	if !m.openOverlay(&pastPage{pastLook: look}) {
		return nil
	}
	m.missed = agentCounts{}
	return cmd
}

const (
	pastMargin = 3
	// minWidePast has the name, the line and what was said beside each other.
	// On a narrower screen they are below each other.
	minWidePast = 90
	pastName    = 26
	pastGap     = 3
	// pastWaited has room for such as "2h 14m".
	pastWaited = 7
	// The rows of a low screen are worth more than what is around them.
	minPastPadded = 14
	minPastLegend = 24
	minPastAxis   = 9
)

const (
	workingLine = "━"
	waitingLine = "╌"
)

// pastLine is a line of the page. row is the place of the agent it is about, or
// -1 for none.
type pastLine struct {
	text string
	row  int
}

type pastPageView struct {
	lines []pastLine
	rows  []pastRow
}

func (o *pastPage) index(rows []pastRow) int {
	return max(slices.IndexFunc(rows, func(r pastRow) bool { return r.paneAt() == o.selected }), 0)
}

// layout is shared by drawing and clicks. It has a line for each row of the
// screen.
func (o *pastPage) layout(m Model) pastPageView {
	ground := m.barStyle()
	quiet := ground.Foreground(m.theme.BarDim)
	margin := min(pastMargin, m.width/16)
	inner := m.width - 2*margin
	from, to, away := o.period(m.now())
	rows := o.rows(m.around(), from, to)
	v := pastPageView{rows: rows}
	put := func(text string, row int, style lipgloss.Style) {
		text = ansi.Truncate(text, inner, "…")
		side := style.Render(strings.Repeat(" ", margin))
		v.lines = append(v.lines, pastLine{text: side + text + style.Render(strings.Repeat(" ", inner-lipgloss.Width(text))) + side, row: row})
	}
	blank := func(n int) {
		for range n {
			put("", -1, ground)
		}
	}

	padded := m.height >= minPastPadded
	if padded {
		blank(1)
	}
	title := "The last hour"
	if away {
		title = "Away for " + longTime(to.Sub(from))
	}
	if m.height >= 3 {
		put(ground.Bold(true).Render(title)+quiet.Render("   "+clock(from)+" to "+clock(to)), -1, ground)
	}
	if padded {
		blank(1)
		put(ground.Render(o.summary(rows)), -1, ground)
		blank(1)
	}
	wide := inner >= minWidePast
	line := inner
	if wide {
		line = (inner - pastName - pastWaited - 3*pastGap) * 3 / 5
	}
	indent := 0
	if wide {
		indent = pastName + pastWaited + pastGap
	}
	if m.height >= minPastAxis && len(rows) > 0 {
		put(quiet.Render(strings.Repeat(" ", indent)+timeAxis(from, to, line)), -1, ground)
	}

	below := 1 // the keys
	if padded {
		below = 3
	}
	legend := m.height >= minPastLegend && len(rows) > 0
	if legend {
		below += 2
	}
	room := max(m.height-len(v.lines)-below, 1)
	shown := o.list(m, rows, room, inner, line, wide, from, to)
	hidden := map[int]bool{}
	for i := range rows {
		hidden[i] = true
	}
	for _, l := range shown {
		delete(hidden, l.row)
		style := ground
		if l.row >= 0 && l.row == o.index(rows) {
			style = selectedStyle(m.theme).Bold(false)
		}
		put(l.text, l.row, style)
	}
	if legend {
		blank(m.height - len(v.lines) - below + 1)
		put(o.legend(m, indent), -1, ground)
		blank(1)
	} else {
		blank(m.height - len(v.lines) - 1)
	}
	if padded {
		v.lines = v.lines[:min(len(v.lines), m.height-2)]
		blank(m.height - 2 - len(v.lines))
	}
	help := keyHelp{{"enter", "open"}, {"esc", "back"}, {"jk", "select"}}
	if len(rows) == 0 {
		help = keyHelp{{"esc", "back"}}
	}
	if m.height > 1 {
		put(withHidden(len(hidden), help).render(ground, m.theme), -1, ground)
	}
	if padded {
		blank(1)
	}
	return v
}

// list returns the rows of agents under their sessions, as many as fit with the
// selected one among them.
func (o *pastPage) list(m Model, rows []pastRow, room, inner, line int, wide bool, from, to time.Time) []pastLine {
	ground := m.barStyle()
	quiet := ground.Foreground(m.theme.BarDim)
	if len(rows) == 0 {
		text := "No agent did anything."
		if o.pending > 0 {
			text = ""
		}
		return []pastLine{{text: quiet.Render(text), row: -1}}
	}
	selected := o.index(rows)
	o.selected = rows[selected].paneAt()
	build := func(gaps, headings bool) (all []pastLine, first, last int) {
		for i, r := range rows {
			fresh := i == 0 || rows[i-1].on != r.on || rows[i-1].Session != r.Session
			if i > 0 && gaps {
				all = append(all, pastLine{row: -1})
			}
			if i == selected {
				first = len(all)
			}
			if fresh && headings {
				name := r.SessionName
				if m.several() {
					name += " on " + m.nameOf(r.on)
				}
				all = append(all, pastLine{text: quiet.Render(visible(name)), row: -1})
			}
			for _, l := range o.entry(m, r, i == selected, inner, line, wide, from, to) {
				all = append(all, pastLine{text: l, row: i})
			}
			if i == selected {
				last = len(all)
			}
		}
		return all, first, last
	}
	all, first, last := build(true, true)
	if len(all) > room {
		all, first, last = build(false, room > 4)
	}
	if last-first > room {
		first = max(last-room, 0)
		for first < last-1 && all[first].row < 0 {
			first++
		}
		// What it is comes before what it did.
		for first > 0 && all[first-1].row == selected {
			first--
		}
		last = first + min(room, last-first)
	}
	o.top = max(min(o.top, first, len(all)-room), last-room, 0)
	return all[o.top:min(o.top+room, len(all))]
}

func (o *pastPage) entry(m Model, r pastRow, selected bool, inner, line int, wide bool, from, to time.Time) []string {
	t := m.theme
	base := m.barStyle()
	if selected {
		base = selectedStyle(t).Bold(false)
	}
	quiet := base.Foreground(t.BarDim)
	look, ok := lookOf(r.agent(), t)
	if !ok {
		look = agentLook{marker: " ", color: t.BarDim}
	}
	name := base
	if look.marker == blockedMarker {
		name = base.Foreground(t.Warn)
	}
	var waited string
	if r.waited >= time.Second {
		waited = longTime(r.waited)
	}
	says, saysStyle := agentPlace(r.Agent), quiet
	switch {
	case r.last.State == domain.AgentBlocked, r.last.Failed:
		says, saysStyle = visible(oneRow(r.last.Message.ForUser())), base.Foreground(look.color)
	case r.last.State == domain.AgentNone:
		says = "gone"
	}
	// head is the marker, the name and how long it waited, in width cells.
	head := func(width int) string {
		room := width - 2 - pastWaited - 1
		return base.Foreground(look.color).Bold(look.bold).Render(look.marker) + base.Render(" ") +
			name.Bold(selected || look.marker == blockedMarker).Render(pad(shorten(visible(agentListName(r.agentAt)), room), room)) +
			base.Render(" ") + quiet.Render(fmt.Sprintf("%*s", pastWaited, waited))
	}
	drawn := m.timeline(r, from, to, line, base)
	if wide {
		gap := base.Render(strings.Repeat(" ", pastGap))
		return []string{head(pastName+pastWaited) + gap + drawn + gap +
			saysStyle.Render(ansi.Truncate(says, max(inner-pastName-pastWaited-2*pastGap-line, 0), "…"))}
	}
	out := []string{head(inner), drawn}
	if says != "" && r.last.State != domain.AgentNone {
		out = append(out, saysStyle.Render(ansi.Truncate(says, inner, "…")))
	}
	return out
}

// oneRow has a text of several lines on one.
func oneRow(s string) string { return strings.Join(strings.Fields(s), " ") }

// timeline draws what an agent did from left to right. Where more happened than
// one cell can say, what wants someone wins.
func (m Model) timeline(r pastRow, from, to time.Time, width int, base lipgloss.Style) string {
	t := m.theme
	type cell struct {
		text string
		look agentLook
		rank int
	}
	cells := make([]cell, width)
	set := func(i, rank int, text string, look agentLook) {
		if i >= 0 && i < width && rank > cells[i].rank {
			cells[i] = cell{text: text, look: look, rank: rank}
		}
	}
	at := func(when time.Time) int {
		return min(int(float64(width)*float64(when.Sub(from))/float64(to.Sub(from))), width-1)
	}
	was := domain.AgentNone
	for i, s := range r.spans {
		start, end := at(later(s.At, from)), at(to)
		if i+1 < len(r.spans) {
			end = at(r.spans[i+1].At)
		}
		began := !s.At.Before(from)
		look, _ := lookOf(domain.Agent{State: s.State, Failed: s.Failed, Unseen: true}, t)
		line, rank := "", 0
		switch {
		case s.State == domain.AgentBlocked:
			line, rank = waitingLine, 3
			if began {
				set(start, 6, look.marker, look)
			}
		case s.State == domain.AgentWorking:
			line, rank = workingLine, 2
			look = agentLook{color: t.Accent}
		case s.State == domain.AgentQuiet:
			line, rank = waitingLine, 1
			look = agentLook{color: t.BarDim}
		case s.Failed && began:
			set(start, 5, look.marker, look)
		case s.State == domain.AgentIdle && began && was != domain.AgentNone && was != domain.AgentIdle:
			set(start, 4, look.marker, look)
		}
		if line != "" {
			for x := start; x <= end; x++ {
				set(x, rank, line, look)
			}
		}
		was = s.State
	}
	// Runs of cells that look alike are drawn at once.
	var b strings.Builder
	for i := 0; i < width; {
		var text strings.Builder
		first := cells[i]
		for ; i < width && cells[i].look == first.look; i++ {
			if cells[i].text == "" {
				text.WriteByte(' ')
			}
			text.WriteString(cells[i].text)
		}
		style := base
		if first.look.color != nil {
			style = base.Foreground(first.look.color).Bold(first.look.bold)
		}
		b.WriteString(style.Render(text.String()))
	}
	return b.String()
}

func clock(t time.Time) string { return t.Local().Format("15:04") }

// timeAxis has the time at the start and then at round times, as far apart as
// they need to be to read.
func timeAxis(from, to time.Time, width int) string {
	const apart = 10
	span := to.Sub(from)
	step := 24 * time.Hour
	for _, s := range []time.Duration{time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour} {
		if float64(width)*float64(s)/float64(span) >= apart {
			step = s
			break
		}
	}
	out := clock(from)
	local := from.Local()
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.Local)
	for t := day.Add(local.Sub(day).Truncate(step)); t.Before(to); t = t.Add(step) {
		x := int(float64(width) * float64(t.Sub(from)) / float64(span))
		if gap := x - len(out); t.After(from) && gap >= 2 && x+len("15:04") <= width {
			out += strings.Repeat(" ", gap) + clock(t)
		}
	}
	return pad(out, width)
}

// longTime is such as "2h 14m", "58m" or "40s".
func longTime(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		if m := int(d/time.Minute) % 60; m > 0 {
			return fmt.Sprintf("%dh %dm", int(d/time.Hour), m)
		}
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	if h := int(d/time.Hour) % 24; h > 0 {
		return fmt.Sprintf("%dd %dh", int(d/(24*time.Hour)), h)
	}
	return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
}

func (o *pastPage) summary(rows []pastRow) string {
	waited, n := time.Duration(0), 0
	for _, r := range rows {
		if r.waited >= time.Second {
			waited += r.waited
			n++
		}
	}
	switch {
	case len(rows) == 0:
		return ""
	case n == 0:
		return "No agent had to wait for you."
	case n == 1:
		return "1 agent waited " + longTime(waited) + " for you."
	}
	return fmt.Sprintf("%d agents waited for you, %s between them.", n, longTime(waited))
}

func (o *pastPage) legend(m Model, indent int) string {
	t := m.theme
	ground := m.barStyle()
	part := func(mark string, look agentLook, text string) string {
		return ground.Foreground(look.color).Bold(look.bold).Render(mark) + ground.Foreground(t.BarDim).Render(" "+text)
	}
	return ground.Render(strings.Repeat(" ", indent)) + strings.Join([]string{
		part(strings.Repeat(workingLine, 2), agentLook{color: t.Accent}, "working"),
		part(strings.Repeat(waitingLine, 2), agentLook{color: t.Warn}, "waiting"),
		part(doneMarker, agentLook{color: t.Success, bold: true}, "done"),
		part(failedMarker, agentLook{color: t.Error, bold: true}, "failed"),
	}, ground.Render(helpGap))
}

func (o *pastPage) key(m *Model, k domain.Key) (domain.Command, bool) {
	rows := o.layout(*m).rows
	i := o.index(rows)
	switch {
	case k.Code == domain.KeyUp || k.Code == 'k':
		i--
	case k.Code == domain.KeyDown || k.Code == 'j':
		i++
	case k.Code == domain.KeyEnter && len(rows) > 0:
		m.later = append(m.later, m.goToAgent(rows[i].agentAt))
		return nil, true
	case k.Code == domain.KeyEscape || k.Code == 'q':
		return nil, true
	}
	if len(rows) > 0 {
		o.selected = rows[min(max(i, 0), len(rows)-1)].paneAt()
	}
	return nil, false
}

func (o *pastPage) press(m *Model, p domain.Point) (bool, bool) {
	v := o.layout(*m)
	if p.Y < 0 || p.Y >= len(v.lines) || v.lines[p.Y].row < 0 {
		return false, false
	}
	m.countClick(p) // for clickedAway
	m.later = append(m.later, m.goToAgent(v.rows[v.lines[p.Y].row].agentAt))
	return true, false
}

func (*pastPage) paste(string) {}

func (*pastPage) wheel(Model, domain.Point) bool { return false }

func (o *pastPage) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	for y, l := range o.layout(m).lines {
		if y < m.height {
			uv.NewStyledString(l.text).Draw(scr, uv.Rect(0, y, m.width, 1))
		}
	}
	return nil, true
}
