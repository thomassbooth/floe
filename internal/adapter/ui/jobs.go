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

// stuckMarker is for an agent that says it cannot go on with its job.
const stuckMarker = "!"

// jobPlace is where an agent is in the sidebar on account of who opened it and of
// the jobs that agents have. It is zero for one that works with no other.
type jobPlace struct {
	// tree joins an agent to the one above that it works for, or is "".
	tree string
	// leads is set for an agent with others below it, and count is how many of the
	// jobs it gave are done.
	leads bool
	count string
	// over is set once every job in the tree is.
	over bool
	// job is the one the agent has, and after the name of the one it waits for.
	job   *domain.Job
	after string
	// names is how wide the names are that the jobs beside them line up with.
	names int
}

func (p jobPlace) inTree() bool { return p.tree != "" || p.leads }

// beside is what the tree has beside the subagents of an agent in it.
func (p jobPlace) beside() string {
	switch p.tree {
	case "":
		return ""
	case treeLast + " ":
		return "  "
	}
	return "│ "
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

// maxNameColumn is how long a name can be for the jobs to line up after it.
const maxNameColumn = 10

// placeJobs puts each agent under the one that gave it its last job, or else that
// opened it, for as long as both have a window.
func placeJobs(crews []domain.Crew, groups []sessionGroup, agentsOf []domain.WindowInfo) placedJobs {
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
		if _, ok := agents[w.OpenedBy]; ok && here {
			follow(leads, w.Pane, w.OpenedBy)
		}
	}

	names := make(map[domain.JobID]string)
	last := make(map[domain.PaneID]domain.Crew)
	var led []domain.Job // by an agent, and Giver.Pane is the key of that
	key := domain.PaneID(0)
	for _, c := range crews {
		for _, j := range c.Jobs {
			names[j.ID] = j.Name
		}
		lead := c.Lead.Pane
		if _, ok := agents[lead]; !ok && !c.Lead.IsUser() {
			// The jobs stay together under a name until they are over.
			i := slices.IndexFunc(c.Jobs, func(j domain.Job) bool { _, ok := agents[j.Agent.Pane]; return ok })
			if c.Settled() || i < 0 {
				continue
			}
			key--
			lead = key
			agents[lead] = placedAgent{window: domain.WindowView{Title: c.Lead.Name, Minimized: true}, session: agents[c.Jobs[i].Agent.Pane].session}
			order = append(order, lead)
		}
		last[lead] = c
	}
	jobs := make(map[domain.PaneID]domain.Job)
	for lead, c := range last {
		for _, j := range currentJobs(c.Jobs) {
			_, here := agents[j.Agent.Pane]
			switch {
			case c.Lead.IsUser():
				if here && !j.Settled() {
					j.Giver.Pane = 0
					led = append(led, j)
				}
			case here || !c.Settled():
				j.Giver.Pane = lead
				led = append(led, j)
			}
		}
	}
	slices.SortFunc(led, func(a, b domain.Job) int { return cmp.Compare(a.ID, b.ID) })
	helpers := make(map[domain.PaneID][]domain.PaneID)
	for _, j := range led {
		pane := j.Agent.Pane
		if _, here := agents[pane]; !here {
			key--
			pane = key
			agents[pane] = placedAgent{window: domain.WindowView{Title: j.Agent.Name}}
		}
		jobs[pane] = j
		if j.Giver.Pane != 0 {
			follow(leads, pane, j.Giver.Pane)
		}
	}
	// Those with a job come in the order of the jobs, then those without.
	add := func(pane domain.PaneID) {
		if lead, ok := leads[pane]; ok && !slices.Contains(helpers[lead], pane) {
			helpers[lead] = append(helpers[lead], pane)
		}
	}
	withJob := slices.SortedFunc(maps.Keys(jobs), func(a, b domain.PaneID) int { return cmp.Compare(jobs[a].ID, jobs[b].ID) })
	for _, pane := range slices.Concat(withJob, order) {
		add(pane)
	}

	out := placedJobs{sessions: make(map[domain.SessionID][]placedAgent)}
	place := func(pane domain.PaneID) placedAgent {
		p := agents[pane]
		if j, ok := jobs[pane]; ok {
			p.at.job, p.at.after = &j, names[j.After]
		}
		return p
	}
	for _, pane := range order {
		if _, ok := leads[pane]; ok {
			continue
		}
		root := place(pane)
		below := allBelow(helpers, pane)
		if len(below) > 0 {
			crew, gave := last[pane]
			root.at.leads, root.at.over = true, crew.Settled()
			if gave {
				root.at.count = countDone(crew)
			}
		}
		list := []placedAgent{root}
		width := 0
		for i, h := range below {
			p := place(h)
			p.at.tree, p.at.over = treeBranch+" ", root.at.over
			if i == len(below)-1 {
				p.at.tree = treeLast + " "
			}
			if w := lipgloss.Width(windowName(p.window)); w <= maxNameColumn {
				width = max(width, w)
			}
			list = append(list, p)
		}
		for i := range list[1:] {
			list[i+1].at.names = width
		}
		out.sessions[root.session] = append(out.sessions[root.session], list...)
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

func countDone(c domain.Crew) string {
	return fmt.Sprintf("%d of %d", c.Done(), len(c.Jobs))
}

// currentJobs has one job for each agent: the one it is on, or else the next, or
// else the last.
func currentJobs(jobs []domain.Job) []domain.Job {
	rank := func(j domain.Job) int {
		switch j.State {
		case domain.JobWaiting:
			return 1
		case domain.JobDone:
			return 0
		}
		return 2
	}
	var out []domain.Job
	for _, j := range jobs {
		i := slices.IndexFunc(out, func(o domain.Job) bool {
			return o.Agent.Pane == j.Agent.Pane && (j.Agent.Pane != 0 || o.Agent.Name == j.Agent.Name)
		})
		switch {
		case i < 0:
			out = append(out, j)
		case rank(j) > rank(out[i]), rank(j) == rank(out[i]) && rank(j) != 1:
			out[i] = j
		}
	}
	return out
}

// jobLook marks how far a job is, or what its agent needs, which matters more.
func (m Model) jobLook(j domain.Job, a domain.Agent) agentLook {
	t := m.theme
	switch {
	case a.State == domain.AgentBlocked:
	case j.State == domain.JobStuck:
		return agentLook{marker: stuckMarker, color: t.Error, bold: true}
	case j.State == domain.JobStopped:
		return agentLook{marker: failedMarker, color: t.Error}
	case j.State == domain.JobDone:
		return agentLook{marker: doneMarker, color: t.Success}
	case j.State == domain.JobWaiting && a.State != domain.AgentWorking:
		return agentLook{marker: idleMarker, color: t.BarDim}
	}
	if look, ok := lookOf(a, t); ok && look.marker != doneMarker {
		return look
	}
	return agentLook{marker: idleMarker, color: t.BarDim}
}

// jobSince is since when it has been as jobLook shows it.
func (m Model) jobSince(j domain.Job, a domain.Agent) time.Time {
	switch {
	case a.State == domain.AgentBlocked:
		return a.Since
	case j.State == domain.JobWorking:
		return j.Begun
	}
	return j.Since
}

// minJobRoom is the least of a job's name that is worth showing.
const minJobRoom = 5

// sameName reports whether a job is called what its agent is, as one opened for a
// single job often is. Showing both would look like a mistake.
func sameName(job, agent string) bool { return strings.EqualFold(job, agent) }

// helperLine has an agent's name and its job. The job's name is cut short, and
// then left out, before the agent's is.
func (m Model) helperLine(left, name, more string, label lipgloss.Style, at jobPlace, since, now time.Time, age, bg lipgloss.Style) string {
	job, right := visible(at.job.Name), agentAge(since, now)
	if sameName(job, name) {
		job = ""
	}
	if at.job.State == domain.JobWaiting && age.GetForeground() == bg.Foreground(m.theme.BarDim).GetForeground() {
		job, right = "waiting", ""
		if at.after != "" {
			job = "after " + visible(at.after)
		}
	}
	room := sidebarWidth - lipgloss.Width(left) - 1
	if right != "" {
		room -= lipgloss.Width(right) + 1
	}
	name = shorten(name, room-lipgloss.Width(more)) + more
	has, needs := lipgloss.Width(name), min(lipgloss.Width(job), minJobRoom)
	column := 0
	for _, c := range []int{max(at.names, has) + 2, max(at.names, has) + 1, has + 1} {
		if column = c; room-c >= lipgloss.Width(job) {
			break
		}
	}
	text := label.Render(name)
	if room-column >= needs {
		text += bg.Render(strings.Repeat(" ", column-has)) + bg.Foreground(m.theme.BarDim).Render(ansi.Truncate(job, room-column, "…"))
	}
	return fill(left+text, age.Render(right)+bg.Render(" "), bg)
}

// crewAt is a crew on a machine.
type crewAt struct {
	on *view
	domain.Crew
}

// allCrews leaves out those of a machine that is not connected, as allAgents
// does. Those with something left to do come first, then the newest.
func (m Model) allCrews() []crewAt {
	var out []crewAt
	for _, v := range m.around() {
		if m.several() && m.troubleOf(v) != "" {
			continue
		}
		for _, c := range v.crews {
			out = append(out, crewAt{on: v, Crew: c})
		}
	}
	slices.SortStableFunc(out, func(a, b crewAt) int {
		return cmp.Or(
			cmp.Compare(btoi(a.Settled()), btoi(b.Settled())),
			b.Jobs[len(b.Jobs)-1].Given.Compare(a.Jobs[len(a.Jobs)-1].Given),
		)
	})
	return out
}

func (m Model) stuckJobs() int {
	n := 0
	for _, c := range m.allCrews() {
		for _, j := range c.Jobs {
			if j.State == domain.JobStuck {
				n++
			}
		}
	}
	return n
}
