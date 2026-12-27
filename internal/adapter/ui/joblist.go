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

// jobList is the other tab of the list of agents: the jobs they were given, under
// who gave them, beside what there is to know of the selected one.
type jobList struct {
	selected jobKey
	top      int
	reading
}

type jobKey struct {
	on *view
	id domain.JobID
}

// jobAt is a job on a machine, with its agent if that is still there.
type jobAt struct {
	on *view
	domain.Job
	agent agentAt
	has   bool
	crew  domain.Crew
}

func (j jobAt) key() jobKey { return jobKey{on: j.on, id: j.ID} }

func (j jobAt) asks() bool { return j.has && !j.Over() && j.agent.Agent.State == domain.AgentBlocked }

func (m Model) allJobs() []jobAt {
	var out []jobAt
	agents := m.allAgents()
	for _, c := range m.allCrews() {
		for _, j := range c.Jobs {
			at := jobAt{on: c.on, Job: j, crew: c.Crew}
			if i := slices.IndexFunc(agents, func(a agentAt) bool { return a.on == c.on && a.Pane == j.Agent.Pane }); i >= 0 {
				at.agent, at.has = agents[i], true
			}
			out = append(out, at)
		}
	}
	return out
}

// turnList goes to the other tab, if there are any jobs.
func (m *Model) turnList() {
	if _, ok := m.overlay.(*jobList); ok {
		m.overlay = newAgentList(m)
	} else if len(m.allCrews()) > 0 {
		m.overlay = newJobList(m)
	}
}

// withTabs has the box say which tab of the two it is. Without jobs there is but
// the one.
func (m Model) withTabs(box *listBox, help keyHelp, jobs bool) keyHelp {
	if !jobs && len(m.allCrews()) == 0 {
		return help
	}
	panel := panelStyle(m.theme)
	here, other := panel.Bold(true), panel.Foreground(m.theme.BarDim)
	turn := keyDoes{"tab", "jobs"}
	if jobs {
		here, other, turn = other, here, keyDoes{"tab", "agents"}
	}
	box.tabs = here.Render(" Agents") + panel.Render("   ") + other.Render("Jobs")
	help = slices.Insert(help, max(len(help)-1, 0), turn)
	// The way out has to show, and what everyone knows goes first.
	for _, least := range []string{"jk", "", "tab"} {
		if help.width()+2 > box.inner {
			help = slices.DeleteFunc(help, func(k keyDoes) bool { return k.key == least })
		}
	}
	return help
}

// newJobList selects what most needs someone.
func newJobList(m *Model) *jobList {
	o := &jobList{}
	jobs := m.allJobs()
	rank := func(j jobAt) int {
		switch {
		case j.asks():
			return 0
		case j.State == domain.JobStuck:
			return 1
		case !j.Settled():
			return 2
		}
		return 3
	}
	if len(jobs) > 0 {
		o.selected = slices.MinFunc(jobs, func(a, b jobAt) int { return rank(a) - rank(b) }).key()
	}
	return o
}

func (o *jobList) index(jobs []jobAt) int {
	return max(slices.IndexFunc(jobs, func(j jobAt) bool { return j.key() == o.selected }), 0)
}

func (o *jobList) choose(j jobAt) {
	if o.selected != j.key() {
		o.selected, o.scroll = j.key(), 0
	}
}

func (o *jobList) key(m *Model, k domain.Key) (domain.Command, bool) {
	jobs := m.allJobs()
	i := o.index(jobs)
	switch {
	case k.Code == domain.KeyTab:
		m.turnList()
		return nil, false
	case k.Code == domain.KeyEscape || k.Code == 'q':
		return nil, true
	case len(jobs) == 0:
		return nil, false
	case k.Code >= '1' && k.Code <= '9' && k.Mod == 0:
		if jobs[i].asks() {
			o.answer(m, jobs[i].agent, int(k.Code-'0'))
		}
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
	case k.Code == domain.KeyEnter:
		if !jobs[i].has {
			return nil, false
		}
		m.later = append(m.later, m.goToAgent(jobs[i].agent))
		return nil, true
	}
	o.choose(jobs[min(max(i, 0), len(jobs)-1)])
	return nil, false
}

func (o *jobList) press(m *Model, p domain.Point) (bool, bool) {
	v := o.layout(*m)
	switch i, ok := v.rows[p.Y]; {
	case !v.box.Contains(p.X, p.Y):
		return true, false
	case p.Y == v.tabs:
		m.turnList()
	case ok && p.X < v.listEnd:
		o.choose(v.jobs[i])
	}
	return false, false
}

func (*jobList) paste(string) {}

func (*jobList) wheel(Model, domain.Point) bool { return false }

func (o *jobList) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	v := o.layout(m)
	o.seen(m.now(), v.preview.complete)
	v.panel.draw(scr, v.lines)
	return nil, true
}

type jobListView struct {
	panel listBox
	box   domain.Rect
	lines []string
	jobs  []jobAt
	// rows has the job on each screen row, and tabs is the row of the tabs, or -1.
	rows    map[int]int
	tabs    int
	listEnd int
	preview agentPreview
}

// layout is shared by drawing and clicks, as agentList's is.
func (o *jobList) layout(m Model) jobListView {
	t := m.theme
	jobs := m.allJobs()
	v := jobListView{jobs: jobs, rows: map[int]int{}, tabs: -1}
	sel := o.index(jobs)
	quiet := panelStyle(t).Foreground(t.BarDim)

	box := m.newListBox(3 * len(jobs))
	beside := len(jobs) > 0 && box.blanks && box.inner >= minBeside && box.room >= minBesideHigh
	listW := 0
	if beside {
		box.inner = min(box.inner, maxBeside)
		box.room = min(box.room, maxBesideHigh)
		listW = min(max(box.inner*2/5, minListBeside), maxListBeside)
		v.preview = o.detail(m, jobs[sel], box.inner-listW, box.room)
	} else {
		box.narrow(maxAgentList, nil)
		listW = box.inner
	}

	var rows []listRow
	var on []int // the job of each row, or -1
	put := func(job int, r ...listRow) {
		for _, r := range r {
			rows, on = append(rows, r), append(on, job)
		}
	}
	spaced := box.room >= minSpacedRows
	from, to := 0, 0 // the rows of the selected job
	n := 0
	for i, c := range m.allCrews() {
		if box.room > 2 {
			if i > 0 {
				put(-1, listRow{})
			}
			put(-1, listRow{text: crewHeading(m, c, listW)})
		}
		for k := range c.Jobs {
			if k > 0 && spaced {
				put(-1, listRow{})
			}
			if n == sel {
				from = len(rows)
				if k == 0 && box.room > 4 {
					from-- // with whose it is
				}
			}
			entry := m.jobEntry(jobs[n], n == sel, listW, !beside)
			if box.room <= 2 {
				entry = entry[:1]
			}
			put(n, entry...)
			if n == sel {
				to = len(rows)
			}
			n++
		}
	}
	if len(jobs) == 0 {
		put(-1, listRow{text: quiet.Render(" No agent has a job.")})
	}
	o.top = max(min(o.top, from, len(rows)-box.room), to-box.room, 0)
	end := min(o.top+box.room, len(rows))
	hidden := map[int]bool{}
	for r, j := range on {
		if j >= 0 && (r < o.top || r >= end) {
			hidden[j] = true
		}
	}
	rows, on = rows[o.top:end], on[o.top:end]
	if beside {
		for len(rows) < box.room {
			put(-1, listRow{})
		}
		for i := range rows {
			rows[i].beside = v.preview.lines[i]
		}
	}

	help := keyHelp{{"esc", "close"}}
	if len(jobs) > 0 {
		help = withHidden(len(hidden), jobListHelp(jobs[sel], v.preview))
	}
	help = m.withTabs(&box, help, true)
	lines, firstRow := box.lines("Jobs", rows, help)
	v.lines, v.panel, v.box = lines, box, box.place(lines)
	v.listEnd = v.box.Right()
	if beside {
		v.listEnd = v.box.X + listMargin + listW
	}
	if box.heading {
		v.tabs = v.box.Y + btoi(box.margin)
	}
	for r, j := range on {
		if j >= 0 {
			v.rows[v.box.Y+firstRow+r] = j
		}
	}
	return v
}

func jobListHelp(j jobAt, p agentPreview) keyHelp {
	help := keyHelp{{"jk", "select"}, {"esc", "close"}}
	switch {
	case j.has && j.State == domain.JobStuck:
		help = append(keyHelp{{"enter", "reply to " + shorten(agentListName(j.agent), maxNameColumn)}}, help...)
	case j.has:
		help = append(keyHelp{{"enter", "go to window"}}, help...)
	}
	switch {
	case p.answers > 0 && !p.complete:
		return append(keyHelp{{"space", "read the rest to answer"}}, help...)
	case p.answers > 1:
		return append(keyHelp{{fmt.Sprintf("1-%d", p.answers), "answer"}}, help...)
	case p.answers == 1:
		return append(keyHelp{{"1", "answer"}}, help...)
	case !p.complete && p.lines != nil:
		return append(keyHelp{{"space", "more"}}, help...)
	}
	return help
}

func crewHeading(m Model, c crewAt, width int) string {
	base := panelStyle(m.theme).Foreground(m.theme.BarDim)
	name := "from you"
	if !c.Lead.IsUser() {
		name = visible(c.Lead.Name)
	}
	if m.several() {
		name += " on " + m.nameOf(c.on)
	}
	done := fmt.Sprintf("%d of %d done", c.Done(), len(c.Jobs))
	room := width - lipgloss.Width(done) - 3
	return base.Render(" ") + base.Bold(true).Render(pad(shorten(name, room), room)) + base.Render(" "+done+" ")
}

// jobEntry has a job and its agent on one line, unless they share a name, and how far it is on the next.
// Where there is no preview, a third says what the agent says of it.
func (m Model) jobEntry(j jobAt, selected bool, width int, more bool) []listRow {
	t := m.theme
	base := panelStyle(t)
	if selected {
		base = selectedStyle(t).Bold(false)
	}
	name, below := base.Bold(selected), base.Foreground(t.BarDim)
	if selected {
		below = base
	}
	look := m.jobLook(j.Job, j.agent.Agent)
	switch {
	case j.asks() || j.State == domain.JobStuck:
		name = base.Foreground(look.color).Bold(true)
	case j.State == domain.JobWaiting && !selected:
		name = below
	}
	room := width - 4
	agent := visible(j.agentName())
	if sameName(visible(j.Name), agent) {
		agent = ""
	}
	agent = shorten(agent, room/2)
	job := shorten(visible(j.Name), room-lipgloss.Width(agent)-1)
	gap := max(room-lipgloss.Width(job)-lipgloss.Width(agent), 0)
	rows := []listRow{
		{text: base.Render(" ") + renderMarker(look, base) + base.Render(" ") + name.Render(job) +
			base.Render(strings.Repeat(" ", gap)) + below.Render(agent) + base.Render(" "), selected: selected},
		{text: below.Render("   " + ansi.Truncate(m.jobProgress(j), room, "…")), selected: selected},
	}
	if says := oneLine(j.Report); more && says != "" {
		rows = append(rows, listRow{text: below.Render("   " + ansi.Truncate(says, room, "…")), selected: selected})
	} else if asks := oneLine(j.agent.Agent.Message); more && j.asks() && asks != "" {
		rows = append(rows, listRow{text: base.Foreground(t.Warn).Render("   " + ansi.Truncate(asks, room, "…")), selected: selected})
	}
	return rows
}

func (j jobAt) agentName() string {
	if j.has {
		return agentListName(j.agent)
	}
	return j.Agent.Name
}

// after names the jobs that one waits for, such as "api, css and docs".
func (j jobAt) after() string {
	var names []string
	for _, o := range j.WaitsFor(j.crew.Jobs) {
		names = append(names, visible(o.Name))
	}
	if n := len(names) - 1; n > 0 {
		return strings.Join(names[:n], ", ") + " and " + names[n]
	}
	return strings.Join(names, "")
}

// jobProgress is such as "took 20m", "after api" or "stuck, 4m".
func (m Model) jobProgress(j jobAt) string {
	now := m.now().Add(j.on.clockAhead)
	since := agentAge(m.jobSince(j.Job, j.agent.Agent), now)
	switch {
	case j.asks():
		return "needs you, " + since
	case j.State == domain.JobWaiting && j.after() != "":
		return "after " + j.after()
	case j.State == domain.JobWaiting:
		return "waiting"
	case j.State == domain.JobDone:
		return "took " + took(j.Since.Sub(j.Begun))
	case j.State == domain.JobWorking:
		return since
	}
	return j.State.String() + ", " + since
}

// detail says what came of a job, or what its agent asks, what the job is, and
// what waits for it.
func (o *jobList) detail(m Model, j jobAt, width, height int) agentPreview {
	t := m.theme
	ground := lipgloss.NewStyle().Background(t.BarBg).Foreground(t.BarFg)
	quiet := ground.Foreground(t.BarDim)
	inner := width - 2*previewMargin
	name := visible(j.agentName())

	var s said
	add := func(style lipgloss.Style, text string) {
		if text == "" {
			return
		}
		if len(s.body) > 0 {
			s.body = append(s.body, saidLine{})
		}
		for _, l := range wrapped(text, inner) {
			s.body = append(s.body, saidLine{text: style.Render(l)})
		}
	}
	look := m.jobLook(j.Job, j.agent.Agent)
	head := ""
	switch {
	case j.asks():
		head = name + " is waiting for you"
		s = m.saying(j.agent.Agent, ground, inner)
	case j.State == domain.JobStuck:
		head = name + " is stuck"
		add(ground.Bold(true), j.Report)
	case j.State == domain.JobStopped:
		head = name + " stopped, and may not be done"
		add(ground, j.Report)
	case j.State == domain.JobDone:
		head = name + " is done"
		add(ground, j.Report)
	case j.State == domain.JobWaiting:
		head = "Waits for its turn"
		if j.after() != "" {
			is := " is done"
			if len(j.WaitsFor(j.crew.Jobs)) > 1 {
				is = " are done"
			}
			head = "Waits until " + j.after() + is
		}
	default:
		head = name + " is at work"
		if j.agent.Agent.State == domain.AgentQuiet {
			head = name + " went quiet"
		}
		add(ground, agentDoing(j.agent.Agent))
	}
	add(ground, "Its job: "+j.Task)
	var rest []string
	if j.State != domain.JobDone {
		for _, w := range j.crew.Jobs {
			if slices.Contains(w.After, j.ID) && w.State == domain.JobWaiting {
				rest = append(rest, w.Name+" waits until this is done.")
			}
		}
	}
	if lead := j.Giver.Name; !j.Giver.IsUser() {
		says := lead + " gave this job."
		if j.Heard && j.State != domain.JobWorking && j.State != domain.JobWaiting {
			says = lead + " gave this job, and has been told."
		}
		rest = append(rest, says)
	}
	add(quiet, strings.Join(rest, "\n"))

	at := paneAt{on: j.on, pane: j.Agent.Pane}
	fits, complete := o.fit(at, s, height-4, ground.Foreground(t.Warn))
	p := agentPreview{answers: s.picks, complete: complete}
	title := ground.Bold(true)
	if j.asks() || j.State == domain.JobStuck || j.State == domain.JobStopped {
		title = title.Foreground(look.color)
	}
	lines := []string{"", title.Render(shorten(head, inner)), ""}
	for _, l := range fits {
		lines = append(lines, l.text)
	}
	p.lines = previewBox(ground, lines, inner, height)
	return p
}
