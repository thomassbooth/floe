package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// agentList is the overlay that lists the coding agents in every session,
// beside what the selected one asks where there is room.
type agentList struct {
	// selected is kept by pane so the pick stays put while the list
	// changes under it.
	selected paneAt
	top      int
	reading
}

type paneAt struct {
	on   *view
	pane domain.PaneID
}

func (a agentAt) paneAt() paneAt { return paneAt{on: a.on, pane: a.Pane} }

func newAgentList(m *Model) *agentList {
	o := &agentList{}
	if items := sortAgents(m.allAgents()); len(items) > 0 {
		o.selected = items[0].paneAt()
	}
	return o
}

// index falls back to the first when the picked agent has gone.
func (o *agentList) index(items []agentAt) int {
	return max(slices.IndexFunc(items, func(a agentAt) bool { return a.paneAt() == o.selected }), 0)
}

func (o *agentList) key(m *Model, k domain.Key) (domain.Command, bool) {
	items := sortAgents(m.allAgents())
	i := o.index(items)
	switch {
	case k.Code >= '1' && k.Code <= '9' && k.Mod == 0 && len(items) > 0:
		o.answer(m, items[i], int(k.Code-'0'))
		return nil, false
	case k.Code == domain.KeySpace && k.Mod == 0:
		o.scroll += o.page
		return nil, false
	case k.Code == 'b' && k.Mod == 0:
		o.scroll = max(o.scroll-o.page, 0)
		return nil, false
	case k.Code == domain.KeyUp || k.Code == 'k':
		i--
	case k.Code == domain.KeyDown || k.Code == 'j':
		i++
	case k.Code == domain.KeyEnter && len(items) > 0:
		m.later = append(m.later, m.goToAgent(items[i]))
		return nil, true
	case k.Code == domain.KeyEscape || k.Code == 'q':
		return nil, true
	case k.Code == domain.KeyTab:
		m.turnList()
		return nil, false
	}
	if len(items) > 0 {
		o.selected = items[min(max(i, 0), len(items)-1)].paneAt()
	}
	return nil, false
}

// press closes the list on a click outside it.
func (o *agentList) press(m *Model, p domain.Point) (bool, bool) {
	v := o.layout(*m)
	if !v.box.Contains(p.X, p.Y) {
		return true, false
	}
	if p.Y == v.tabs {
		m.turnList()
		return false, false
	}
	if i, ok := v.rows[p.Y]; ok && p.X < v.listEnd {
		a := v.items[i]
		o.selected = a.paneAt()
		m.countClick(p) // for clickedAway
		m.later = append(m.later, m.goToAgent(a))
		return true, false
	}
	return false, false
}

const (
	agentListEmpty = "No coding agents are running."
	// minAgentList keeps a short list reading as a panel.
	minAgentList = 48
	maxAgentList = 64

	// With a preview, the list gets two parts in five, within limits.
	minListBeside = 34
	maxListBeside = 46
	maxBeside     = 116
	minBeside     = 84
	maxBesideHigh = 20
	minBesideHigh = 10
	// minSpacedRows is how many rows a list has at least for lines between
	// agents, unless all fit with them.
	minSpacedRows = 14
)

// agentListView maps each screen row to the agent it shows.
type agentListView struct {
	panel listBox
	box   domain.Rect
	lines []string
	items []agentAt
	rows  map[int]int
	// tabs is the screen row with the tabs, or -1.
	tabs int
	// listEnd is the column where the list ends and a preview begins.
	listEnd int
	// preview is the zero value without room for one.
	preview agentPreview
}

// layout is shared by drawing and clicks, so a click always lands on the
// agent drawn there.
func (o *agentList) layout(m Model) agentListView {
	t := m.theme
	items := sortAgents(m.allAgents())
	v := agentListView{items: items, rows: map[int]int{}, tabs: -1}
	sel := o.index(items)
	if len(items) > 0 {
		o.selected = items[sel].paneAt()
	}

	box := m.newListBox(3 * len(items))
	beside := len(items) > 0 && box.blanks && box.inner >= minBeside && box.room >= minBesideHigh
	listW := 0
	if beside {
		box.inner = min(box.inner, maxBeside)
		box.room = min(box.room, maxBesideHigh)
		listW = min(max(box.inner*2/5, minListBeside), maxListBeside)
		v.preview = o.preview(m, items[sel], box.inner-listW, box.room)
	} else {
		widest := 0
		for _, a := range items {
			widest = max(widest, lipgloss.Width(agentListName(a))+8, lipgloss.Width(m.agentWhere(a))+4, lipgloss.Width(cmp.Or(a.Agent.Message.ForUser(), agentDoing(a.Agent)))+4)
		}
		box.narrow(min(max(widest, minAgentList), maxAgentList), agentListHelp(v.preview))
		listW = box.inner
	}

	entries := make([][]listRow, len(items))
	total := 0
	for i, a := range items {
		entries[i] = m.agentListEntry(a, i == sel, listW, !beside && box.room > 2)
		if box.room <= 2 {
			entries[i] = m.agentListLine(a, i == sel, listW)
		}
		total += len(entries[i])
	}
	gap := 0
	if box.room >= minSpacedRows || total+len(items)-1 <= box.room {
		gap = 1
	}
	high := func(top, last int) int {
		n := gap * (last - top)
		for i := top; i <= last; i++ {
			n += len(entries[i])
		}
		return n
	}
	o.top = min(o.top, sel)
	for o.top < sel && high(o.top, sel) > box.room {
		o.top++
	}
	// A list with room again, on a screen that grew, fills it.
	for o.top > 0 && high(o.top-1, len(entries)-1) <= box.room {
		o.top--
	}

	var rows []listRow
	agentOn := make(map[int]int) // by place in rows
	shown := 0
	for i := o.top; i < len(entries) && (i == o.top || high(o.top, i) <= box.room); i++ {
		if shown > 0 && gap > 0 {
			rows = append(rows, listRow{})
		}
		for _, r := range entries[i][:min(len(entries[i]), box.room)] {
			agentOn[len(rows)] = i
			rows = append(rows, r)
		}
		shown++
	}
	quiet := panelStyle(t).Foreground(t.BarDim)
	if len(items) == 0 {
		rows = append(rows, listRow{text: quiet.Render(" " + agentListEmpty)})
	}
	if away := m.machinesAway(); shown == len(items) && len(rows)+1+len(away) <= box.room {
		for i, text := range away {
			if i == 0 {
				rows = append(rows, listRow{})
			}
			rows = append(rows, listRow{text: quiet.Render("   " + shorten(text, listW-4))})
		}
	}
	if beside {
		for len(rows) < box.room {
			rows = append(rows, listRow{})
		}
		for i := range rows {
			rows[i].beside = v.preview.lines[i]
		}
	}

	if len(items) > 0 {
		box.about = m.agentTotal(items)
	}
	help := keyHelp{{"esc", "close"}}
	if len(items) > 0 {
		help = withHidden(len(items)-shown, agentListHelp(v.preview))
	}
	help = m.withTabs(&box, help, false)
	lines, firstRow := box.lines("Agents", rows, help)
	v.lines, v.panel, v.box = lines, box, box.place(lines)
	v.listEnd = v.box.Right()
	if beside {
		v.listEnd = v.box.X + listMargin + listW
	}
	if box.tabs != "" && box.heading {
		v.tabs = v.box.Y + btoi(box.margin)
	}
	for r, i := range agentOn {
		v.rows[v.box.Y+firstRow+r] = i
	}
	return v
}

func agentListHelp(p agentPreview) keyHelp {
	help := keyHelp{{"enter", "go to window"}, {"jk", "select"}, {"esc", "close"}}
	switch {
	case p.answers > 0 && !p.complete:
		return append(keyHelp{{"space", "read the rest to answer"}}, help...)
	case p.answers > 1:
		return append(keyHelp{{fmt.Sprintf("1-%d", p.answers), "answer from here"}}, help...)
	case p.answers == 1:
		return append(keyHelp{{"1", "answer from here"}}, help...)
	case !p.complete && p.lines != nil:
		return append(keyHelp{{"space", "more"}}, help...)
	}
	return help
}

// agentTotal is such as "5 on 2 machines".
func (m Model) agentTotal(items []agentAt) string {
	total := fmt.Sprint(len(items))
	machines := map[*view]bool{}
	for _, a := range items {
		machines[a.on] = true
	}
	if len(machines) > 1 {
		total += fmt.Sprintf(" on %d machines", len(machines))
	}
	return total
}

// machinesAway says whose agents are not in the list.
func (m Model) machinesAway() []string {
	var out []string
	if m.several() {
		for _, v := range m.around() {
			if trouble := m.troubleOf(v); trouble != "" {
				out = append(out, m.nameOf(v)+": "+trouble)
			}
		}
	}
	return out
}

// agentListEntry has the name on one line and where that is on the next. Where
// there is no preview, a third says what a blocked one asks, why one failed, or
// what the others say they do.
func (m Model) agentListEntry(a agentAt, selected bool, width int, message bool) []listRow {
	t := m.theme
	look, _ := lookOf(a.Agent, t)
	base := panelStyle(t)
	name, below := base, base.Foreground(t.BarDim)
	if selected {
		name = selectedStyle(t)
		base = name.Bold(false)
		below = base
	}
	age := agentAge(a.since(), m.now())
	text := base.Render(" ") + base.Foreground(look.color).Bold(look.bold).Render(look.marker) + base.Render(" ") +
		name.Render(pad(shorten(agentListName(a), width-5-lipgloss.Width(age)), width-4-lipgloss.Width(age))) + below.Render(age) + base.Render(" ")
	rows := []listRow{
		{text: text, selected: selected},
		{text: below.Render("   " + ansi.Truncate(m.agentWhere(a), width-4, "…")), selected: selected},
	}
	if !message {
		return rows
	}
	if doing := agentDoing(a.Agent); a.Agent.Message.Any() {
		rows = append(rows, listRow{text: base.Foreground(look.color).Render("   " + ansi.Truncate(a.Agent.Message.ForUser(), width-4, "…")), selected: selected})
	} else if doing != "" {
		rows = append(rows, listRow{text: below.Render("   " + ansi.Truncate(doing, width-4, "…")), selected: selected})
	}
	return rows
}

// agentListLine has all that fits on one line, for a screen of a few.
func (m Model) agentListLine(a agentAt, selected bool, width int) []listRow {
	look, _ := lookOf(a.Agent, m.theme)
	base := panelStyle(m.theme)
	if selected {
		base = selectedStyle(m.theme)
	}
	where := ansi.Truncate(a.Target()+" "+agentListName(a), max(width-4, 0), "…")
	return []listRow{{text: base.Render(" ") + base.Foreground(look.color).Render(cmp.Or(look.marker, " ")) + base.Render(" "+where), selected: selected}}
}

func agentListName(a agentAt) string { return cmp.Or(a.Label.ForUser(), agentName(a.WindowInfo)) }

// agentWhere is such as "workbox · api:2 · claude". The kind is there only if
// the name does not say it.
func (m Model) agentWhere(a agentAt) string {
	var parts []string
	if m.several() {
		parts = append(parts, m.nameOf(a.on))
	}
	parts = append(parts, a.Target())
	if kind := a.Agent.Kind; !strings.Contains(strings.ToLower(agentListName(a)), strings.ToLower(kind)) {
		parts = append(parts, kind)
	}
	return strings.Join(parts, " · ")
}

func (*agentList) paste(string) {}

func (*agentList) wheel(Model, domain.Point) bool { return false }

func (o *agentList) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	v := o.layout(m)
	o.seen(m.now(), v.preview.extent)
	v.panel.draw(scr, v.lines)
	return nil, true
}
