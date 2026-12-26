package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// stuckMarker is for an agent that says it cannot go on with its job.
const stuckMarker = "!"

// jobPlace is where an agent is in the sidebar on account of the jobs that agents
// have. It is zero for one that has nothing to do with any.
type jobPlace struct {
	// tree joins an agent to the one above that gave it its job, or is "".
	tree string
	// leads is set for an agent with others below it, and count is how many of the
	// jobs it gave are done.
	leads bool
	count string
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

func placeJobs(crews []domain.Crew, groups []sessionGroup) placedJobs {
	out := placedJobs{sessions: make(map[domain.SessionID][]placedAgent)}
	agents := make(map[domain.PaneID]placedAgent)
	for _, g := range groups {
		for _, w := range g.windows {
			agents[w.Pane] = placedAgent{window: w, session: g.id}
		}
	}
	names := make(map[domain.JobID]string)
	leads := make(map[domain.PaneID][]placedAgent)
	own := make(map[domain.PaneID]jobPlace)
	helps := make(map[domain.PaneID]bool)
	// orphans are the crews whose lead has no agent any more, by session.
	orphans := make(map[domain.SessionID][]placedAgent)
	for _, c := range crews {
		for _, j := range c.Jobs {
			names[j.ID] = j.Name
		}
		if c.Settled() {
			continue
		}
		if c.Lead.IsUser() {
			for _, j := range currentJobs(c.Jobs) {
				if !j.Settled() && j.Agent.Pane != 0 {
					own[j.Agent.Pane] = jobPlace{job: &j, after: names[j.After]}
				}
			}
			continue
		}
		var helpers []placedAgent
		width := 0
		jobs := currentJobs(c.Jobs)
		for i, j := range jobs {
			p, ok := agents[j.Agent.Pane]
			if !ok {
				p.window = domain.WindowView{Title: j.Agent.Name}
			}
			p.at = jobPlace{tree: treeBranch + " ", job: &j, after: names[j.After]}
			if i == len(jobs)-1 {
				p.at.tree = treeLast + " "
			}
			if w := lipgloss.Width(windowName(p.window)); w <= maxNameColumn {
				width = max(width, w)
			}
			helpers = append(helpers, p)
			helps[j.Agent.Pane] = true
		}
		for i := range helpers {
			helpers[i].at.names = width
		}
		at := jobPlace{leads: true, count: countDone(c)}
		if lead, ok := agents[c.Lead.Pane]; ok && c.Lead.Pane != 0 {
			lead.at = at
			leads[c.Lead.Pane] = append([]placedAgent{lead}, helpers...)
			continue
		}
		if i := slices.IndexFunc(helpers, func(p placedAgent) bool { return p.session != 0 }); i >= 0 {
			gone := placedAgent{window: domain.WindowView{Title: c.Lead.Name, Minimized: true}, session: helpers[i].session, at: at}
			orphans[gone.session] = append(append(orphans[gone.session], gone), helpers...)
		}
	}
	for _, g := range groups {
		list := []placedAgent{}
		for _, w := range g.windows {
			switch tree, isLead := leads[w.Pane]; {
			case isLead:
				list = append(list, tree...)
			case !helps[w.Pane]:
				p := agents[w.Pane]
				p.at = own[w.Pane]
				list = append(list, p)
			}
		}
		out.sessions[g.id] = append(list, orphans[g.id]...)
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

// helperLine has an agent's name and its job. The job's name is cut short, and
// then left out, before the agent's is.
func (m Model) helperLine(left, name, more string, label lipgloss.Style, at jobPlace, since, now time.Time, age, bg lipgloss.Style) string {
	job, right := visible(at.job.Name), agentAge(since, now)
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
