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

// jobList is the other tab of the list of agents: the tasks they were given, under
// their jobs, beside what there is to know of the selected one.
type jobList struct {
	selected taskKey
	top      int
	// receipt is set while the receipt of the selected task's job shows in place of the
	// list, from line receiptTop on and receiptPage lines at a time.
	receipt                 bool
	receiptTop, receiptPage int
	reading
}

type taskKey struct {
	on *view
	id domain.TaskID
}

// taskAt is a task on a machine, with its agent if that is still there.
type taskAt struct {
	on *view
	domain.Task
	agent agentAt
	has   bool
	job   domain.Job
}

func (t taskAt) key() taskKey { return taskKey{on: t.on, id: t.ID} }

// asks reports whether its agent waits for an answer, be it the user's or its leader's.
func (t taskAt) asks() bool { return t.has && !t.Over() && t.agent.Agent.State == domain.AgentBlocked }

func (t taskAt) asksUser() bool { return t.asks() && !t.agent.Agent.AsksLeader }

func (m Model) allTasks() []taskAt {
	var out []taskAt
	agents := m.allAgents()
	for _, j := range m.allJobs() {
		for _, t := range j.Tasks {
			at := taskAt{on: j.on, Task: t, job: j.Job}
			if i := slices.IndexFunc(agents, func(a agentAt) bool { return a.on == j.on && a.Pane == t.Agent.Pane }); i >= 0 {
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
	} else if len(m.allJobs()) > 0 {
		m.overlay = newJobList(m)
	}
}

// withTabs has the box say which tab of the two it is. Without jobs there is but
// the one.
func (m Model) withTabs(box *listBox, help keyHelp, jobs bool) keyHelp {
	if !jobs && len(m.allJobs()) == 0 {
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
	tasks := m.allTasks()
	rank := func(t taskAt) int {
		switch {
		case t.asksUser():
			return 0
		case t.State == domain.TaskStuck:
			return 1
		case !t.Settled(t.job.Hearer()):
			return 2
		}
		return 3
	}
	if len(tasks) > 0 {
		o.selected = slices.MinFunc(tasks, func(a, b taskAt) int { return rank(a) - rank(b) }).key()
	}
	return o
}

func (o *jobList) index(tasks []taskAt) int {
	return max(slices.IndexFunc(tasks, func(t taskAt) bool { return t.key() == o.selected }), 0)
}

func (o *jobList) choose(t taskAt) {
	if o.selected != t.key() {
		o.selected, o.scroll = t.key(), 0
	}
}

func (o *jobList) key(m *Model, k domain.Key) (domain.Command, bool) {
	tasks := m.allTasks()
	i := o.index(tasks)
	switch {
	case k.Code == domain.KeyTab:
		m.turnList()
		return nil, false
	case k.Code == domain.KeyEscape || k.Code == 'q':
		return nil, true
	case len(tasks) == 0:
		return nil, false
	case k.Code == 'r' && k.Mod == 0:
		o.receipt, o.receiptTop = !o.receipt, 0
		return nil, false
	case o.receipt:
		switch {
		case k.Code == domain.KeySpace && k.Mod == 0:
			o.receiptTop += o.receiptPage
		case k.Code == 'b' && k.Mod == 0:
			o.receiptTop -= o.receiptPage
		case k.Code == domain.KeyDown || k.Code == 'j':
			o.receiptTop++
		case k.Code == domain.KeyUp || k.Code == 'k':
			o.receiptTop--
		}
		o.receiptTop = max(o.receiptTop, 0)
		return nil, false
	case k.Code >= '1' && k.Code <= '9' && k.Mod == 0:
		if tasks[i].asks() {
			o.answer(m, tasks[i].agent, int(k.Code-'0'))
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
		if !tasks[i].has {
			return nil, false
		}
		m.later = append(m.later, m.goToAgent(tasks[i].agent))
		return nil, true
	}
	o.choose(tasks[min(max(i, 0), len(tasks)-1)])
	return nil, false
}

func (o *jobList) press(m *Model, p domain.Point) (bool, bool) {
	v := o.layout(*m)
	switch i, ok := v.rows[p.Y]; {
	case !v.box.Contains(p.X, p.Y):
		return true, false
	case p.Y == v.tabs:
		m.turnList()
	case o.receipt:
	case ok && p.X < v.listEnd:
		o.choose(v.tasks[i])
	}
	return false, false
}

func (*jobList) paste(string) {}

func (*jobList) wheel(Model, domain.Point) bool { return false }

func (o *jobList) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	v := o.layout(m)
	o.seen(m.now(), v.preview.extent)
	v.panel.draw(scr, v.lines)
	return nil, true
}

type jobListView struct {
	panel listBox
	box   domain.Rect
	lines []string
	tasks []taskAt
	// rows has the task on each screen row, and tabs is the row of the tabs, or -1.
	rows    map[int]int
	tabs    int
	listEnd int
	preview agentPreview
}

// layout is shared by drawing and clicks, as agentList's is.
func (o *jobList) layout(m Model) jobListView {
	t := m.theme
	tasks := m.allTasks()
	v := jobListView{tasks: tasks, rows: map[int]int{}, tabs: -1}
	sel := o.index(tasks)
	if o.receipt && len(tasks) > 0 {
		return o.receiptView(m, v, tasks[sel])
	}
	quiet := panelStyle(t).Foreground(t.BarDim)

	box := m.newListBox(3 * len(tasks))
	beside := len(tasks) > 0 && box.blanks && box.inner >= minBeside && box.room >= minBesideHigh
	listW := 0
	if beside {
		box.inner = min(box.inner, maxBeside)
		box.room = min(box.room, maxBesideHigh)
		listW = min(max(box.inner*2/5, minListBeside), maxListBeside)
		v.preview = o.detail(m, tasks[sel], box.inner-listW, box.room)
	} else {
		box.narrow(maxAgentList, nil)
		listW = box.inner
	}

	var rows []listRow
	var on []int // the task of each row, or -1
	put := func(task int, r ...listRow) {
		for _, r := range r {
			rows, on = append(rows, r), append(on, task)
		}
	}
	spaced := box.room >= minSpacedRows
	from, to := 0, 0 // the rows of the selected task
	n := 0
	for i, j := range m.allJobs() {
		if box.room > 2 {
			if i > 0 {
				put(-1, listRow{})
			}
			put(-1, listRow{text: jobHeading(m, j, listW)})
		}
		for k := range j.Tasks {
			if k > 0 && spaced {
				put(-1, listRow{})
			}
			if n == sel {
				from = len(rows)
				if k == 0 && box.room > 4 {
					from-- // with whose it is
				}
			}
			entry := m.taskEntry(tasks[n], n == sel, listW, !beside)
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
	if len(tasks) == 0 {
		put(-1, listRow{text: quiet.Render(" No agent has a task.")})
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
	if len(tasks) > 0 {
		help = withHidden(len(hidden), jobListHelp(tasks[sel], v.preview))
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

func jobListHelp(t taskAt, p agentPreview) keyHelp {
	help := keyHelp{{"r", "receipt"}, {"jk", "select"}, {"esc", "close"}}
	switch {
	case t.has && t.State == domain.TaskStuck:
		help = append(keyHelp{{"enter", "reply to " + shorten(agentListName(t.agent), maxNameColumn)}}, help...)
	case t.has:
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

func jobHeading(m Model, j jobAt, width int) string {
	base := panelStyle(m.theme).Foreground(m.theme.BarDim)
	name := visible(j.Title())
	if j.Name == "" && j.Leader.IsUser() {
		name = "from you"
	}
	if m.several() {
		name += " on " + m.nameOf(j.on)
	}
	done, how := fmt.Sprintf("%d of %d done", j.Done(), len(j.Tasks)), base
	switch {
	case j.FailedCheck():
		done, how = "check failed", base.Foreground(m.theme.Error)
	case j.Paused():
		// The reason names the state too, but the name of the job goes first.
		if done = "paused"; lipgloss.Width(name)+lipgloss.Width(j.Why)+3 <= width {
			done = j.Why
		}
	case j.Checking():
		done = j.Status()
	}
	room := width - lipgloss.Width(done) - 3
	return base.Render(" ") + base.Bold(true).Render(pad(shorten(name, room), room)) + how.Render(" "+done+" ")
}

// taskEntry has a task and its agent on one line, unless they share a name, and how far it is on the next.
// Where there is no preview, a third says what the agent says of it.
func (m Model) taskEntry(t taskAt, selected bool, width int, more bool) []listRow {
	th := m.theme
	base := panelStyle(th)
	if selected {
		base = selectedStyle(th).Bold(false)
	}
	name, below := base.Bold(selected), base.Foreground(th.BarDim)
	if selected {
		below = base
	}
	look := m.taskLook(t.Task, t.agent.Agent)
	switch {
	case t.asksUser() || t.State == domain.TaskStuck:
		name = base.Foreground(look.color).Bold(true)
	case t.State == domain.TaskWaiting && !selected:
		name = below
	}
	room := width - 4
	agent := visible(t.agentName())
	if sameName(visible(t.Name), agent) {
		agent = ""
	}
	agent = shorten(agent, room/2)
	task := shorten(visible(t.Name), room-lipgloss.Width(agent)-1)
	gap := max(room-lipgloss.Width(task)-lipgloss.Width(agent), 0)
	rows := []listRow{
		{text: base.Render(" ") + renderMarker(look, base) + base.Render(" ") + name.Render(task) +
			base.Render(strings.Repeat(" ", gap)) + below.Render(agent) + base.Render(" "), selected: selected},
		{text: below.Render("   " + ansi.Truncate(m.taskProgress(t), room, "…")), selected: selected},
	}
	if says := oneLine(t.Report.ForUser()); more && says != "" {
		rows = append(rows, listRow{text: below.Render("   " + ansi.Truncate(says, room, "…")), selected: selected})
	} else if asks := oneLine(t.agent.Agent.Message.ForUser()); more && t.asks() && asks != "" {
		style := below
		if t.asksUser() {
			style = base.Foreground(th.Warn)
		}
		rows = append(rows, listRow{text: style.Render("   " + ansi.Truncate(asks, room, "…")), selected: selected})
	}
	return rows
}

func (t taskAt) agentName() string {
	if t.has {
		return agentListName(t.agent)
	}
	return t.Agent.Name.ForUser()
}

// after names the tasks that one waits for, such as "api, css and docs".
func (t taskAt) after() string {
	var names []string
	for _, o := range t.WaitsFor(t.job.Tasks) {
		names = append(names, visible(o.Name))
	}
	if n := len(names) - 1; n > 0 {
		return strings.Join(names[:n], ", ") + " and " + names[n]
	}
	return strings.Join(names, "")
}

// taskProgress is such as "took 20m", "after api" or "stuck, 4m".
func (m Model) taskProgress(t taskAt) string {
	now := m.now().Add(t.on.clockAhead)
	since := agentAge(m.taskSince(t.Task, t.agent.Agent), now)
	switch {
	case t.asksUser():
		return "needs you, " + since
	case t.asks():
		return "asks leader, " + agentAge(t.agent.Agent.Since, now)
	case t.State == domain.TaskWaiting && t.after() != "":
		return "after " + t.after()
	case t.State == domain.TaskWaiting:
		return "waiting"
	case t.State == domain.TaskDone:
		return "took " + took(t.Since.Sub(t.Begun))
	case t.Retrying() && t.job.Paused():
		return "retrying once resumed"
	case t.Retrying():
		return retryingIn(t.RetryAt, now)
	case t.State == domain.TaskWorking:
		return since
	case t.Awaiting():
		return t.Progress() + ", " + agentAge(t.Since, now)
	}
	return t.State.String() + ", " + since
}

func retryingIn(at, now time.Time) string {
	// Not in seconds, as for agentAge.
	if left := at.Sub(now); left >= time.Minute {
		return "retrying in " + took(left)
	}
	return "retrying soon"
}

// detail says what came of a task, or what its agent asks, what the task is, and
// what waits for it.
func (o *jobList) detail(m Model, t taskAt, width, height int) agentPreview {
	th := m.theme
	ground := lipgloss.NewStyle().Background(th.BarBg).Foreground(th.BarFg)
	quiet := ground.Foreground(th.BarDim)
	inner := width - 2*previewMargin
	name := visible(t.agentName())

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
	look := m.taskLook(t.Task, t.agent.Agent)
	head := ""
	switch {
	case t.asks():
		head = name + " is waiting for you"
		if !t.asksUser() {
			head = name + " asks its leader"
		}
		s = m.saying(t.agent.Agent, ground, inner)
	case t.State == domain.TaskStuck:
		head = name + " is stuck"
		add(ground.Bold(true), t.Report.ForUser())
	case t.State == domain.TaskStopped:
		head = name + " stopped, and may not be done"
		add(ground, t.Report.ForUser())
		add(ground, t.Failure.Output.ForUser())
	case t.State == domain.TaskDone:
		head = name + " is done"
		add(ground, t.Report.ForUser())
		if review := t.ReviewText(); t.Unreviewed() {
			add(ground.Foreground(th.Warn), "Its review: "+review)
		} else if review != "" {
			add(quiet, "Its review: "+review)
		}
	case t.State == domain.TaskWaiting:
		head = "Waits for its turn"
		if t.after() != "" {
			is := " is done"
			if len(t.WaitsFor(t.job.Tasks)) > 1 {
				is = " are done"
			}
			head = "Waits until " + t.after() + is
		}
	case t.Retrying() && t.job.Paused():
		head = name + " is retrying once resumed"
		add(ground, "Its turn failed: "+t.TurnFailure.ForUser())
	case t.Retrying():
		head = name + " is " + retryingIn(t.RetryAt, m.now().Add(t.on.clockAhead))
		add(ground, "Its turn failed: "+t.TurnFailure.ForUser())
		add(quiet, "floe asks it to go on then. Type to it to have it go on now.")
	case t.State == domain.TaskChecking:
		head = name + " is done if its check passes"
		add(ground, t.Report.ForUser())
	case t.State == domain.TaskReviewing:
		head = name + " is done if its review finds nothing"
		if reviewer := t.Round.Reviewer; reviewer.Pane != 0 {
			add(quiet, "Reviewed by "+reviewer.Name.ForUser()+", in a checkout of its own.")
		}
		add(ground, t.Report.ForUser())
	default:
		head = name + " is at work"
		if t.agent.Agent.State == domain.AgentQuiet {
			head = name + " went quiet"
		}
		add(ground, agentDoing(t.agent.Agent))
	}
	if t.job.FailedCheck() {
		for _, c := range t.job.Failed() {
			add(ground.Foreground(th.Error), "T"+c.Called()[1:]+" of "+t.job.Title()+" failed, "+c.Failure.How+": "+oneLine(c.Check))
			add(ground, c.Failure.Output.ForUser())
		}
	}
	if t.job.Paused() {
		add(ground.Foreground(th.Warn), "The job is "+t.job.Why+": "+t.job.PausedHelp()+".")
	}
	add(ground, "Its task: "+t.Prompt)
	var rest []string
	if t.State != domain.TaskDone {
		for _, w := range t.job.Tasks {
			if slices.Contains(w.After, t.ID) && w.State == domain.TaskWaiting {
				rest = append(rest, w.Name+" waits until this is done.")
			}
		}
	}
	if goal := t.job.Goal; goal != "" {
		rest = append(rest, "The goal of "+t.job.Title()+": "+oneLine(goal))
	}
	if cost := t.job.Cost(m.now().Add(t.on.clockAhead)); cost.Counted() {
		rest = append(rest, "The job "+cost.String()+".")
	}
	if lead := t.job.Leader.Name.ForUser(); !t.job.Leader.IsUser() {
		says := lead + " gave this task"
		if t.job.Name != "" {
			says = lead + " leads this job"
		}
		if t.Heard && (t.Over() || t.State == domain.TaskStuck) {
			says += ", and has been told"
		}
		says += "."
		rest = append(rest, says)
	}
	add(quiet, strings.Join(rest, "\n"))

	at := paneAt{on: t.on, pane: t.Agent.Pane}
	fits, to := o.fit(m.now(), at, s, height-4, ground.Foreground(th.Warn))
	p := agentPreview{answers: s.picks, extent: to}
	title := ground.Bold(true)
	if t.asksUser() || t.State == domain.TaskStuck || t.State == domain.TaskStopped {
		title = title.Foreground(look.color)
	}
	lines := []string{"", title.Render(shorten(head, inner)), ""}
	for _, l := range fits {
		lines = append(lines, l.text)
	}
	p.lines = previewBox(ground, lines, inner, height)
	return p
}
