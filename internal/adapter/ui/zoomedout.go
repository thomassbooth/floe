package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// zoomedOut fills the whole screen with every agent on every machine, each
// under its session, so that where all of them stand can be read at once. It
// changes nothing of the screen it covers, which is there again on the way back.
type zoomedOut struct {
	selected paneAt
	// at is the place of the selected one, for when that agent goes.
	at  int
	top int
}

const (
	// From zoomTwoColumns, what an agent asks and where it works are beside its
	// name, and from zoomThreeColumns beside each other.
	zoomTwoColumns   = 72
	zoomThreeColumns = 110
	zoomGap          = 4
	// zoomAsks is how many lines a question or a failure gets.
	zoomAsks = 2
	// zoomText is where names start, past the bar that marks the window in
	// focus and a marker.
	zoomText = barMargin + 2
	// zoomPadded is the least height with blank lines around the list, and
	// zoomHelped with the keys under it.
	zoomPadded = 10
	zoomHelped = 4
	// zoomSpaced is the least with one more before machines that are away.
	zoomSpaced = 20
)

func (m *Model) zoomOut() tea.Cmd {
	o := &zoomedOut{}
	all := m.zoomAgents()
	if i := slices.IndexFunc(all, func(a zoomAgent) bool { return a.here }); i >= 0 {
		o.selected = all[i].paneAt()
	} else if waiting := sortAgents(m.allAgents()); len(waiting) > 0 {
		o.selected = waiting[0].paneAt()
	}
	if !m.openOverlay(o) {
		return nil
	}
	return agentListTick()
}

// zoomAgent is an agent in the order of the list.
type zoomAgent struct {
	agentAt
	// heading names the session, for the first agent of each.
	heading string
	front   bool
	// here is set for the window that has the keys.
	here bool
}

// zoomAgents has the order of the sidebar.
func (m Model) zoomAgents() []zoomAgent {
	var out []zoomAgent
	for _, v := range m.around() {
		if m.several() && m.troubleOf(v) != "" {
			continue
		}
		for _, g := range m.sessionGroups(v) {
			front := v == m.view && g.id == m.snap.Session
			for _, w := range g.windows {
				out = append(out, zoomAgent{
					agentAt: agentAt{on: v, WindowInfo: domain.WindowInfo{
						Session: g.id, SessionName: g.name, Window: w.ID, Pane: w.Pane, Label: heard.Outside(windowName(w)), Agent: w.Agent,
					}},
					heading: g.name, front: front, here: front && w.Focused,
				})
			}
		}
	}
	return out
}

func (a zoomAgent) sameSession(b zoomAgent) bool { return a.on == b.on && a.Session == b.Session }

func (o *zoomedOut) index(all []zoomAgent) int {
	if i := slices.IndexFunc(all, func(a zoomAgent) bool { return a.paneAt() == o.selected }); i >= 0 {
		return i
	}
	return max(min(o.at, len(all)-1), 0)
}

func (o *zoomedOut) key(m *Model, k domain.Key) (domain.Command, bool) {
	all := m.zoomAgents()
	i := o.index(all)
	switch {
	case k.Code == domain.KeyUp || k.Code == 'k':
		i--
	case k.Code == domain.KeyDown || k.Code == 'j':
		i++
	case k.Code == domain.KeyEnter && len(all) > 0:
		m.later = append(m.later, m.goToAgent(all[i].agentAt))
		return nil, true
	case k.Code == domain.KeyEscape || k.Code == 'q':
		return nil, true
	}
	if len(all) > 0 {
		o.at = min(max(i, 0), len(all)-1)
		o.selected = all[o.at].paneAt()
	}
	return nil, false
}

func (o *zoomedOut) press(m *Model, p domain.Point) (bool, bool) {
	v := o.layout(*m)
	if p.Y == m.height-1 && v.back.has(p.X) {
		return true, false
	}
	i, ok := v.rows[p.Y]
	if !ok {
		return false, false
	}
	m.countClick(p) // for clickedAway
	m.later = append(m.later, m.goToAgent(v.agents[i].agentAt))
	return true, false
}

func (*zoomedOut) paste(string) {}

func (*zoomedOut) wheel(Model, domain.Point) bool { return false }

func (o *zoomedOut) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	for y, l := range o.layout(m).lines {
		uv.NewStyledString(l).Draw(scr, uv.Rect(0, y, m.width, 1))
	}
	return nil, true
}

// zoomedOutView has a line for each row of the screen, and which agent each row
// of one shows.
type zoomedOutView struct {
	lines  []string
	agents []zoomAgent
	rows   map[int]int
	// back is where the last line says how to leave.
	back span
}

// layout is shared by drawing and clicks, so a click always lands on the agent
// drawn there.
func (o *zoomedOut) layout(m Model) zoomedOutView {
	v := zoomedOutView{agents: m.zoomAgents(), rows: map[int]int{}}
	sel := o.index(v.agents)
	if len(v.agents) > 0 {
		o.selected, o.at = v.agents[sel].paneAt(), sel
	}
	base := m.barStyle()
	quiet := base.Foreground(m.theme.BarDim)
	line := func(s string) string { return zoomPad(s, m.width, base) }
	margin := base.Render(strings.Repeat(" ", barMargin))

	padded, helped := m.height >= zoomPadded, m.height >= zoomHelped
	var away []string
	room := m.height
	if helped {
		room--
	}
	if padded {
		away = m.zoomAway(max(m.height/6, 1), m.width-2*barMargin)
		room -= 2
		if len(away) > 0 {
			if m.height >= zoomSpaced {
				away = append([]string{""}, away...)
			}
			room -= len(away) + 1
		}
	}

	rows, agentOn, from, to := o.list(m, v.agents, sel, room)
	above, below := v.agents[:from], v.agents[to:]

	if padded {
		v.lines = append(v.lines, line(margin+m.zoomLeftOut("↑", above)))
	}
	for i, r := range rows {
		if agentOn[i] >= 0 {
			v.rows[len(v.lines)] = agentOn[i]
		}
		v.lines = append(v.lines, line(r))
	}
	if padded {
		foot := []string{line(margin + m.zoomLeftOut("↓", below))}
		for _, l := range away {
			foot = append(foot, line(margin+quiet.Render(l)))
		}
		if len(away) > 0 {
			foot = append(foot, line(""))
		}
		for len(v.lines)+len(foot)+1 < m.height {
			v.lines = append(v.lines, line(""))
		}
		v.lines = append(v.lines, foot...)
	}
	end := m.height
	if helped {
		end--
	}
	for len(v.lines) < end {
		v.lines = append(v.lines, line(""))
	}
	if helped {
		hidden := 0
		if !padded {
			hidden = len(above) + len(below)
		}
		help := m.zoomHelp(len(v.agents), hidden)
		last := help[len(help)-1:]
		v.back = newSpan(barMargin+help.width()-last.width(), last.width(), m.width)
		v.lines = append(v.lines, line(margin+help.render(base, m.theme)))
	}
	return v
}

// list returns as many rows as there is room for, with the agent that each is of
// or -1, and which agents show, [from, to). The selected one always does, and
// the first under its session's name even if that began further up.
func (o *zoomedOut) list(m Model, all []zoomAgent, sel, room int) (rows []string, agentOn []int, from, to int) {
	if len(all) == 0 {
		o.top = 0
		text := m.barStyle().Render(strings.Repeat(" ", barMargin)) + m.barStyle().Foreground(m.theme.BarDim).Render(agentListEmpty)
		return []string{text}, []int{-1}, 0, 0
	}
	entries := make([]zoomEntry, len(all))
	for i, a := range all {
		entries[i] = m.zoomEntry(a, i == sel)
	}
	headed := room > 2
	gap := 1
	// before is how many rows go between the agent above and this one's own.
	before := func(i, top int) int {
		switch {
		case i > top && all[i].sameSession(all[i-1]):
			return gap
		case !headed:
			return 0
		case i == top:
			return 1
		}
		return 2
	}
	high := func(top, last int) int {
		n := 0
		for i := top; i <= last; i++ {
			n += before(i, top) + entries[i].high()
		}
		return n
	}
	// Blank lines between agents go before any agent does.
	if high(0, len(all)-1) > room {
		gap = 0
	}
	o.top = min(o.top, sel)
	for o.top < sel && high(o.top, sel) > room {
		o.top++
	}
	// A list with room again, on a screen that grew, fills it.
	for o.top > 0 && high(o.top-1, len(all)-1) <= room {
		o.top--
	}

	put := func(i int, lines ...string) {
		for _, l := range lines {
			rows, agentOn = append(rows, l), append(agentOn, i)
		}
	}
	to = o.top
	for ; to < len(all); to++ {
		n := before(to, o.top)
		lines := entries[to].within(room-len(rows)-n, to == o.top)
		if lines == nil {
			break
		}
		if n > 0 && (to == o.top || !all[to].sameSession(all[to-1])) {
			put(-1, make([]string, n-1)...)
			put(-1, m.zoomHeading(all[to]))
		} else {
			put(-1, make([]string, n)...)
		}
		put(to, lines...)
	}
	return rows, agentOn, o.top, to
}

// zoomColumns is where things go on a line. says is the width of what an agent
// asks and place of where it works, 0 without a column of its own.
type zoomColumns struct{ left, says, place int }

func (m Model) zoomColumns() zoomColumns {
	switch {
	case m.width >= zoomThreeColumns:
		left := min(max(m.width/5, 32), 48)
		rest := m.width - left - 2*zoomGap - barMargin
		says := min(rest*3/5, 100)
		return zoomColumns{left: left, says: says, place: rest - says}
	case m.width >= zoomTwoColumns:
		left := min(m.width/3, 32)
		return zoomColumns{left: left, says: m.width - left - zoomGap - barMargin}
	}
	return zoomColumns{left: max(m.width-1, 0)}
}

// zoomHeading has the machine too, if it is another.
func (m Model) zoomHeading(a zoomAgent) string {
	base := m.barStyle()
	width := m.zoomColumns().left
	var where string
	if m.several() && a.on != m.home() {
		where = "on " + shorten(m.nameOf(a.on), max((width-barMargin)/2-3, 5))
	}
	room := width - barMargin - lipgloss.Width(where) - 1
	name := base.Foreground(m.theme.SidebarSession).Bold(a.front).Render(shorten(a.heading, room))
	return zoomPad(base.Render(strings.Repeat(" ", barMargin))+name, width-lipgloss.Width(where), base) + base.Foreground(m.theme.BarDim).Render(where)
}

// zoomEntry has the lines of an agent and those of each of its subagents.
type zoomEntry struct {
	own   []string
	tasks [][]string
	// more is the line for the last n subagents.
	more func(n int) string
}

func (e zoomEntry) high() int {
	n := len(e.own)
	for _, t := range e.tasks {
		n += len(t)
	}
	return n
}

// within returns the lines that fit room, with a count of the subagents that do
// not, or nil if even the agent does not. It is cut off only if it must show.
func (e zoomEntry) within(room int, must bool) []string {
	switch {
	case e.high() <= room:
		return slices.Concat(append([][]string{e.own}, e.tasks...)...)
	case len(e.own) < room && len(e.tasks) > 0:
	case must:
		return e.own[:min(len(e.own), max(room, 1))]
	default:
		return nil
	}
	lines, shown := slices.Clone(e.own), 0
	for _, t := range e.tasks {
		if len(lines)+len(t)+1 > room {
			break
		}
		lines = append(lines, t...)
		shown++
	}
	return append(lines, e.more(len(e.tasks)-shown))
}

func (m Model) zoomEntry(a zoomAgent, selected bool) zoomEntry {
	t, cols := m.theme, m.zoomColumns()
	ground := m.barStyle()
	base := ground
	if selected {
		base = base.Background(t.ActiveTabBg)
	}
	dim := base.Foreground(t.BarDim)
	name, age := base, dim
	switch {
	case a.Agent.AsksUser():
		name = base.Foreground(t.Warn).Bold(true)
		age = name
	case a.here:
		name = base.Bold(true)
	case agentRank(a.Agent) == rankIdle && !selected:
		name = dim
	}
	gutter := base.Render(strings.Repeat(" ", barMargin))
	if a.here {
		gutter = base.Foreground(t.Accent).Render(sidebarFocusBar) + base.Render(strings.Repeat(" ", barMargin-1))
	}
	look, _ := lookOf(a.Agent, t)
	now := m.now()
	first := gutter + zoomName(a.Label.ForUser(), look, name, age, base, cols.left-barMargin, agentAge(a.since(), now))

	asks := m.zoomAsks(a.Agent, base, zoomSaysWidth(m.width, cols))
	if doing := agentDoing(a.Agent); len(asks) == 0 && doing != "" {
		style, lines := base, 1
		if agentRank(a.Agent) == rankIdle {
			style = dim
		}
		if cols.says > 0 {
			lines = zoomAsks
		}
		asks = zoomWrap(doing, style, zoomSaysWidth(m.width, cols), lines)
	}
	place := agentPlace(a.Agent)
	var e zoomEntry
	switch {
	case cols.place > 0:
		e.own = zoomBeside(first, asks, cols.left, cols.says, base)
		if place != "" {
			e.own[0] = zoomPad(e.own[0], cols.left+cols.says+2*zoomGap, base) + dim.Render(shorten(place, cols.place))
		}
	case cols.says > 0:
		if place != "" {
			asks = append(asks, dim.Render(shorten(place, cols.says)))
		}
		e.own = zoomBeside(first, asks, cols.left, cols.says, base)
	default:
		if place != "" {
			asks = append(asks, dim.Render(shorten(place, zoomSaysWidth(m.width, cols))))
		}
		e.own = []string{first}
		for _, l := range asks {
			e.own = append(e.own, gutter+base.Render("  ")+l)
		}
	}
	for i, l := range e.own {
		// The bar is as high as the agent.
		if i > 0 && cols.says > 0 {
			l = gutter + ansi.TruncateLeft(l, barMargin, "")
		}
		e.own[i] = zoomPad(l, m.width, base)
	}
	for _, task := range a.Agent.Subagents {
		e.tasks = append(e.tasks, m.zoomSubagent(a, task, cols, now))
	}
	e.more = func(n int) string {
		return ground.Render(strings.Repeat(" ", zoomText+2)) + ground.Foreground(t.BarDim).Render(fmt.Sprintf("%d more subagents", n))
	}
	return e
}

// zoomSubagent is a subagent, quieter than the agents as in the sidebar.
func (m Model) zoomSubagent(a zoomAgent, task domain.Subagent, cols zoomColumns, now time.Time) []string {
	base := m.barStyle()
	look := m.noteLook(task)
	name, says, age := base.Foreground(m.theme.BarDim), base.Foreground(look.color), ""
	switch {
	case task.Failed:
		name = base
	case task.State == domain.AgentBlocked && !task.Finished():
		name = says
		age = agentAge(agentAt{on: a.on, WindowInfo: domain.WindowInfo{Agent: domain.Agent{Since: task.Since}}}.since(), now)
	}
	margin := base.Render(strings.Repeat(" ", zoomText))
	left := cols.left - zoomText
	room := left - 2
	if age != "" {
		room -= lipgloss.Width(age) + 1
	}
	text := ansi.Truncate(visible(subagentName(task)), max(room, 0), "…")
	line := margin + zoomName(text, look, name, says, base, left, age)

	message := task.Message.ForUser()
	if task.Message == a.Agent.Message {
		message = "" // it is there already, as the agent's own
	}
	if message == "" {
		return []string{line}
	}
	width := cols.says
	if width == 0 {
		width = max(m.width-zoomText-barMargin-1, 1)
	}
	why := says.Render(ansi.Truncate(zoomOneLine(message), width, "…"))
	if cols.says > 0 {
		return zoomBeside(line, []string{why}, cols.left, cols.says, base)
	}
	return []string{line, margin + base.Render("  ") + why}
}

// zoomName is a marker and a name, with an age at the end of width.
func zoomName(name string, look agentLook, style, ageStyle, base lipgloss.Style, width int, age string) string {
	marker := base.Foreground(look.color).Bold(look.bold).Render(cmp.Or(look.marker, " "))
	room := width - 2
	if room-lipgloss.Width(age)-1 < 5 {
		age = ""
	}
	if age != "" {
		room -= lipgloss.Width(age) + 1
	}
	return marker + base.Render(" ") + zoomPad(style.Render(shorten(name, room)), width-2-lipgloss.Width(age), base) + ageStyle.Render(age)
}

// zoomSaysWidth is how wide a line of what an agent asks can be. Without a
// column of its own, it is under the name.
func zoomSaysWidth(width int, cols zoomColumns) int {
	if cols.says > 0 {
		return cols.says
	}
	return max(width-zoomText-1, 1)
}

// zoomAsks is what a blocked agent asks, why one failed, what floe makes of a
// quiet one, or what it does for one at work. The others have only their own words on
// what they do.
func (m Model) zoomAsks(a domain.Agent, base lipgloss.Style, width int) []string {
	warn := base.Foreground(m.theme.Warn)
	switch {
	case a.State == domain.AgentBlocked:
		q := a.Question.ForUser()
		if q == nil || len(q.Items) != 1 {
			return zoomWrap(a.Message.ForUser(), warn, width, zoomAsks)
		}
		it := q.Items[0]
		if q.Kind != domain.QuestionPermission || it.Header == "" {
			return zoomWrap(it.Text, warn, width, zoomAsks)
		}
		// The command or the file comes first, and then more about it.
		does, more, _ := strings.Cut(strings.TrimSpace(it.Text), "\n")
		if strings.TrimSpace(more) != "" {
			does = ansi.Truncate(zoomOneLine(does), max(width-2, 1), "") + " …"
		}
		return append(zoomWrap(it.Header, warn, width, 1), zoomWrap(does, base.Bold(true), width, zoomAsks-1)...)
	case a.Failed:
		return zoomWrap(a.Message.ForUser(), base.Foreground(m.theme.Error), width, zoomAsks)
	case a.State == domain.AgentQuiet && a.Unseen:
		return zoomWrap("Went quiet: it is done, or waiting for an answer", base.Foreground(m.theme.BarDim), width, zoomAsks)
	case a.Message.Any():
		return zoomWrap(a.Message.ForUser(), base.Foreground(m.theme.Accent), width, zoomAsks)
	}
	return nil
}

func zoomOneLine(text string) string { return visible(strings.Join(strings.Fields(text), " ")) }

// zoomWrap breaks text over at most n lines, the last of them cut short.
func zoomWrap(text string, style lipgloss.Style, width, n int) []string {
	text = zoomOneLine(text)
	if text == "" {
		return nil
	}
	var out []string
	for len(out) < n-1 && lipgloss.Width(text) > width {
		first, _, _ := strings.Cut(ansi.Wrap(text, width, ""), "\n")
		first = strings.TrimRight(first, " ")
		out = append(out, style.Render(first))
		text = strings.TrimSpace(strings.TrimPrefix(text, first))
	}
	return append(out, style.Render(ansi.Truncate(text, width, "…")))
}

// zoomBeside puts lines in a column beside first.
func zoomBeside(first string, lines []string, left, width int, base lipgloss.Style) []string {
	out := []string{first}
	for i, l := range lines {
		if i > 0 {
			out = append(out, "")
		}
		out[i] = zoomPad(zoomPad(out[i], left+zoomGap, base)+l, left+zoomGap+width, base)
	}
	return out
}

func zoomPad(s string, width int, base lipgloss.Style) string {
	s = ansi.Truncate(s, max(width, 0), "")
	return s + base.Render(strings.Repeat(" ", max(width-lipgloss.Width(s), 0)))
}

// zoomLeftOut counts the agents that there is no room for on one side, and those
// of them that need someone.
func (m Model) zoomLeftOut(arrow string, agents []zoomAgent) string {
	if len(agents) == 0 {
		return ""
	}
	base := m.barStyle()
	text := base.Foreground(m.theme.BarDim).Render(fmt.Sprintf("%s %d more", arrow, len(agents)))
	var infos []domain.WindowInfo
	for _, a := range agents {
		infos = append(infos, a.WindowInfo)
	}
	if n := countAgents(infos, 0).needYou(); n > 0 {
		text += base.Render("  ") + base.Foreground(m.theme.Warn).Bold(true).Render(needYou(n))
	}
	return text
}

// zoomAway names the machines whose agents cannot be listed, on at most n lines.
func (m Model) zoomAway(n, width int) []string {
	var lines, names []string
	for _, v := range m.around() {
		trouble := m.troubleOf(v)
		if trouble == "" {
			continue
		}
		name := cmp.Or(m.nameOf(v), hereName())
		says := " is not connected"
		switch s, saved := m.saved(v.id); {
		case saved && s.State == MachineConnecting:
			says = " is " + trouble
		case trouble != disconnected && s.State != MachineAway:
			says += ": " + trouble
		}
		names = append(names, name)
		lines = append(lines, shorten(name, max(width-lipgloss.Width(says), 5))+says)
	}
	if len(lines) <= n {
		return lines
	}
	for shown := len(names) - 1; shown > 0; shown-- {
		text := fmt.Sprintf("Not connected: %s and %d more", strings.Join(names[:shown], ", "), len(names)-shown)
		if shown == 1 || lipgloss.Width(text) <= width {
			return []string{text}
		}
	}
	return []string{"Not connected: " + strings.Join(names, ", ")}
}

// zoomHelp gives up keys that do not fit, but not the count of agents left out or
// the key that leaves.
func (m Model) zoomHelp(agents, hidden int) keyHelp {
	width := m.width - barMargin
	var help keyHelp
	if agents > 0 {
		help = keyHelp{{"jk", "choose"}, {"enter", "open"}}
	}
	help = withHidden(hidden, help)
	name := m.sessionLabel()
	if w, ok := m.snap.FocusedWindow(); ok {
		name = windowName(w)
	}
	const least = 8 // of a name, to tell anything
	back := keyDoes{"esc", "back to "}
	if room := width - append(slices.Clone(help), back).width() - 1; room >= min(least, lipgloss.Width(name)) {
		back.does += shorten(name, room)
	} else {
		back.does = "back"
	}
	help = append(help, back)
	first := 0
	if hidden > 0 {
		first = 1
	}
	for len(help) > first+1 && help.width() > width {
		help = slices.Delete(help, first, first+1)
	}
	return help
}
