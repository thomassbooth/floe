package ui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// stuckMarker is for an agent that says it cannot go on with its task.
const stuckMarker = "!"

// deepestLevel is how far an agent is indented at most. Those further down, which only
// jobs of old can have, are listed with the ones they work for.
const deepestLevel = 2

// jobPlace is where an agent is in the sidebar on account of who leads it and of
// the tasks that agents have. It is zero for one that works with no other.
type jobPlace struct {
	// level is how many agents it has above it.
	level int
	// tree joins an agent to the one above that it works for, or is "", and beside is
	// what the tree has there on the lines below its own.
	tree, beside string
	// leads is set for an agent with others below it, and count is how many of the
	// tasks of its job are done.
	leads bool
	count string
	// open is set while an agent below the top leads a job that is not over.
	open bool
	// over is set once every task in the tree is.
	over bool
	// task is the one the agent has, and after those it waits for.
	task  *domain.Task
	after []domain.Task
}

func (p jobPlace) inTree() bool { return p.tree != "" || p.leads }

// under is what the lines of an agent's subagents start with. The tree goes past those
// of one that leads, down to its helpers.
func (p jobPlace) under() string {
	if p.leads {
		return p.beside + "│ "
	}
	return p.beside
}

type placedAgent struct {
	window  domain.WindowView
	session domain.SessionID
	at      jobPlace
}

// placedJobs has the agents of each session as the sidebar lists them: those
// that work for another are under that one, whichever session they are in.
type placedJobs struct {
	sessions map[domain.SessionID][]placedAgent
}

// placeJobs puts each agent under its leader, for as long as both have a window.
// Only what has no window is placed by the tasks, and only until its task is done.
func placeJobs(all []domain.Job, groups []sessionGroup, agentsOf []domain.WindowInfo) placedJobs {
	agents := make(map[domain.PaneID]placedAgent)
	var order []domain.PaneID
	for _, g := range groups {
		for _, w := range g.windows {
			agents[w.Pane] = placedAgent{window: w, session: g.id}
			order = append(order, w.Pane)
		}
	}
	slices.Sort(order)
	leads := make(map[domain.PaneID]domain.PaneID)
	for _, w := range agentsOf {
		_, here := agents[w.Pane]
		if _, ok := agents[w.Leader]; ok && here {
			follow(leads, w.Pane, w.Leader)
		}
	}

	var tasks []domain.Task
	// jobOf has what each agent leads: all of its open jobs taken together, or else the
	// one it led last.
	jobOf := make(map[domain.PaneID]domain.Job)
	open := make(map[domain.PaneID]bool)
	key := domain.PaneID(0)
	for _, j := range all {
		if j.Open() {
			open[j.Leader.Pane] = true
		}
		if len(j.Tasks) == 0 {
			continue
		}
		tasks = append(tasks, j.Tasks...)
		lead := j.Leader.Pane
		if _, ok := agents[lead]; !ok && !j.Leader.IsUser() {
			// The tasks stay together under a name until they are over.
			i := slices.IndexFunc(j.Tasks, func(t domain.Task) bool { _, ok := agents[t.Agent.Pane]; return ok })
			if j.Settled() || i < 0 {
				continue
			}
			key--
			lead = key
			agents[lead] = placedAgent{window: domain.WindowView{Title: j.Leader.Name.ForUser(), Minimized: true}, session: agents[j.Tasks[i].Agent.Pane].session}
			order = append(order, lead)
		}
		old, ok := jobOf[lead]
		switch {
		case !ok || old.Settled():
			jobOf[lead] = j
		case !j.Settled():
			old.Tasks = slices.Concat(old.Tasks, j.Tasks)
			jobOf[lead] = old
		}
	}
	// led are the tasks to show, each with the key in agents of who leads it.
	type ledTask struct {
		domain.Task
		lead domain.PaneID
	}
	var led []ledTask
	for lead, j := range jobOf {
		for _, t := range currentTasks(j.Tasks) {
			_, here := agents[t.Agent.Pane]
			switch {
			case j.Leader.IsUser():
				if here && !t.Settled(j.Leader) {
					led = append(led, ledTask{Task: t})
				}
			// One that is done and whose window has closed has nothing left to show: a
			// row for it would look like a window that will not close.
			case here || !j.Settled() && t.State != domain.TaskDone:
				led = append(led, ledTask{Task: t, lead: lead})
			}
		}
	}
	slices.SortFunc(led, func(a, b ledTask) int { return cmp.Compare(a.ID, b.ID) })
	taskOf := make(map[domain.PaneID]domain.Task)
	helpers := make(map[domain.PaneID][]domain.PaneID)
	for _, t := range led {
		pane := t.Agent.Pane
		if _, here := agents[pane]; !here {
			key--
			pane = key
			agents[pane] = placedAgent{window: domain.WindowView{Title: t.Agent.Name.ForUser()}}
		}
		taskOf[pane] = t.Task
		if pane < 0 || t.lead < 0 {
			follow(leads, pane, t.lead)
		}
	}
	// Those with a task come in the order of the tasks, then those without.
	add := func(pane domain.PaneID) {
		if lead, ok := leads[pane]; ok && !slices.Contains(helpers[lead], pane) {
			helpers[lead] = append(helpers[lead], pane)
		}
	}
	withTask := slices.SortedFunc(maps.Keys(taskOf), func(a, b domain.PaneID) int { return cmp.Compare(taskOf[a].ID, taskOf[b].ID) })
	for _, pane := range slices.Concat(withTask, order) {
		add(pane)
	}

	out := placedJobs{sessions: make(map[domain.SessionID][]placedAgent)}
	place := func(pane domain.PaneID) placedAgent {
		p := agents[pane]
		if t, ok := taskOf[pane]; ok {
			p.at.task, p.at.after = &t, t.WaitsFor(tasks)
		}
		return p
	}
	var over func(domain.PaneID) bool
	over = func(pane domain.PaneID) bool {
		return jobOf[pane].Settled() && !slices.ContainsFunc(helpers[pane], func(h domain.PaneID) bool { return !over(h) })
	}
	// list has an agent and, at the levels below it, those that work for it.
	var list func(pane domain.PaneID, at jobPlace) []placedAgent
	list = func(pane domain.PaneID, at jobPlace) []placedAgent {
		p := place(pane)
		at.task, at.after = p.at.task, p.at.after
		at.open = at.level > 0 && open[pane]
		below := helpers[pane]
		switch at.level {
		case deepestLevel:
			below = nil
		case deepestLevel - 1:
			below = allBelow(helpers, pane)
		}
		if len(below) > 0 {
			at.leads = true
			if job := jobOf[pane]; len(job.Tasks) > 0 {
				at.count = countDone(job)
			}
		}
		p.at = at
		out := []placedAgent{p}
		for i, h := range below {
			next := jobPlace{level: at.level + 1, over: at.over || over(pane), tree: at.beside + treeBranch + " ", beside: at.beside + "│ "}
			if i == len(below)-1 {
				next.tree, next.beside = at.beside+treeLast+" ", at.beside+"  "
			}
			out = append(out, list(h, next)...)
		}
		return out
	}
	for _, pane := range order {
		if _, ok := leads[pane]; ok {
			continue
		}
		root := jobPlace{over: len(helpers[pane]) > 0 && over(pane)}
		session := agents[pane].session
		out.sessions[session] = append(out.sessions[session], list(pane, root)...)
	}
	return out
}

// follow puts pane under lead. What it is newer than gives way, so that no agent
// is under itself.
func follow(leads map[domain.PaneID]domain.PaneID, pane, lead domain.PaneID) {
	if pane == lead {
		return
	}
	for at := lead; ; {
		next, ok := leads[at]
		if !ok {
			break
		}
		if next == pane {
			delete(leads, at)
			break
		}
		at = next
	}
	leads[pane] = lead
}

// allBelow has the helpers of an agent, each followed by its own.
func allBelow(helpers map[domain.PaneID][]domain.PaneID, lead domain.PaneID) []domain.PaneID {
	var out []domain.PaneID
	for _, h := range helpers[lead] {
		out = append(append(out, h), allBelow(helpers, h)...)
	}
	return out
}

func countDone(j domain.Job) string {
	return fmt.Sprintf("%d/%d", j.Done(), len(j.Tasks))
}

// currentTasks has one task for each agent: the one it is on, or else the next, or
// else the last.
func currentTasks(tasks []domain.Task) []domain.Task {
	rank := func(t domain.Task) int {
		switch t.State {
		case domain.TaskWaiting:
			return 1
		case domain.TaskDone:
			return 0
		}
		return 2
	}
	var out []domain.Task
	for _, t := range tasks {
		i := slices.IndexFunc(out, func(o domain.Task) bool {
			return o.Agent.Pane == t.Agent.Pane && (t.Agent.Pane != 0 || o.Agent.Name == t.Agent.Name)
		})
		switch {
		case i < 0:
			out = append(out, t)
		case rank(t) > rank(out[i]), rank(t) == rank(out[i]) && rank(t) != 1:
			out[i] = t
		}
	}
	return out
}

// taskLook marks how far a task is, or what its agent needs, which matters more.
func (m Model) taskLook(t domain.Task, a domain.Agent) agentLook {
	th := m.theme
	a = a.ForUser()
	switch {
	case a.State == domain.AgentBlocked:
	case t.State == domain.TaskStuck:
		return agentLook{marker: stuckMarker, color: th.Error, bold: true}
	case t.State == domain.TaskStopped:
		return agentLook{marker: failedMarker, color: th.Error}
	case t.State == domain.TaskDone:
		return agentLook{marker: doneMarker, color: th.Success}
	case t.Awaiting():
		return agentLook{marker: workingMarker, color: th.Accent}
	case t.State == domain.TaskWaiting && a.State != domain.AgentWorking:
		return agentLook{marker: idleMarker, color: th.BarDim}
	}
	if look, ok := lookOf(a, th); ok && look.marker != doneMarker {
		return look
	}
	return agentLook{marker: idleMarker, color: th.BarDim}
}

// taskSince is since when it has been as taskLook shows it.
func (m Model) taskSince(t domain.Task, a domain.Agent) time.Time {
	switch {
	case a.AsksUser():
		return a.Since
	case t.State == domain.TaskWorking, t.Awaiting():
		return t.Begun
	}
	return t.Since
}

// maxNameColumn is how long a name can be for the tasks to line up after it.
const maxNameColumn = 10

// sameName reports whether a task is called what its agent is, as one opened for a
// single task often is. Showing both would look like a mistake.
func sameName(task, agent string) bool { return strings.EqualFold(task, agent) }

// waitsFor is before the name of the task that one waits for.
const waitsFor = "← "

// helperName is how much of its name an agent keeps beside the task it waits for.
const helperName = 10

// helperLine has the name of an agent with a task and how long it has been at it,
// or the first task that it waits for and how many more.
func (m Model) helperLine(left, name, more string, label lipgloss.Style, at jobPlace, since, now time.Time, age, bg lipgloss.Style, tail string) string {
	right := agentAge(since, now)
	room := sidebarWidth - lipgloss.Width(left) - 1 - tailWidth(tail)
	if at.task.State == domain.TaskWaiting && age.GetForeground() == bg.Foreground(m.theme.BarDim).GetForeground() {
		right = "waiting"
		if len(at.after) > 0 {
			others := ""
			if n := len(at.after) - 1; n > 0 {
				others = fmt.Sprintf(" +%d", n)
			}
			left := room - min(lipgloss.Width(name+more), helperName) - 1 - len(others)
			right = ansi.Truncate(waitsFor+visible(at.after[0].Name), left, "…") + others
		}
	}
	if right != "" {
		room -= lipgloss.Width(right) + 1
	}
	name = shorten(name, room-lipgloss.Width(more)) + more
	return fill(left+label.Render(name), age.Render(right)+bg.Render(" ")+withTail(tail, bg), bg)
}

// jobAt is a job on a machine.
type jobAt struct {
	on *view
	domain.Job
}

// allJobs leaves out those of a machine that is not connected, as allAgents
// does. Those with something left to do come first, then the newest.
func (m Model) allJobs() []jobAt {
	var out []jobAt
	for _, v := range m.around() {
		if m.several() && m.troubleOf(v) != "" {
			continue
		}
		for _, j := range v.jobs {
			// One whose tasks nobody has given yet has nothing to list.
			if len(j.Tasks) > 0 {
				out = append(out, jobAt{on: v, Job: j})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b jobAt) int {
		return cmp.Or(
			cmp.Compare(btoi(a.Settled()), btoi(b.Settled())),
			b.Tasks[len(b.Tasks)-1].Given.Compare(a.Tasks[len(a.Tasks)-1].Given),
		)
	})
	return out
}

// failedChecks counts the jobs that are done but for their check, and that have no
// leader to hear of it.
func (m Model) failedChecks() int {
	n := 0
	for _, j := range m.allJobs() {
		if j.FailedCheck() && j.Hearer().IsUser() {
			n++
		}
	}
	return n
}

func (m Model) stuckTasks() int {
	n := 0
	for _, j := range m.allJobs() {
		for _, t := range j.Tasks {
			if t.State == domain.TaskStuck {
				n++
			}
		}
	}
	return n
}
