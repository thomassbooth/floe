package ui

import (
	"cmp"
	"slices"

	"github.com/thomassbooth/floe/internal/domain"
)

type rowKind int

const (
	rowSession rowKind = iota
	rowAgent
	// rowIdle stands for the agents at rest of a session once they are merged.
	rowIdle
	// rowMachine is a machine without a session to list.
	rowMachine
)

type sidebarRow struct {
	kind rowKind
	to   sidebarTarget
	// heading is the line of a session or a machine.
	heading string
	// session is the place of the heading it goes under, or its own.
	session int
	// lead is the place of the agent that this one works for, or 0.
	lead int
	// tree is set for one that works for another, and that other.
	tree bool
	// stuck is set for one that cannot go on with its task.
	stuck bool
	// over is set for one at rest in a tree whose tasks are all done.
	over    bool
	entry   sidebarEntry
	agent   domain.Agent
	focused bool
	// stands is how many agents a rowIdle has.
	stands int

	// What it gave up for want of room.
	doneCounted, allCounted, merged, close bool

	// show is how many of the lines show.
	show int
}

// resting is an agent that wants nothing and is not looked at. One that went quiet
// is not known to be idle.
func (r sidebarRow) resting() bool {
	return r.kind == rowAgent && !r.tree && !r.focused && r.agent.State == domain.AgentIdle && agentRank(r.agent) == rankIdle && len(r.agent.Subagents) == 0
}

func (r sidebarRow) tasks() []string {
	switch {
	case r.allCounted:
		return r.entry.count
	case r.doneCounted:
		return r.entry.counted
	}
	return r.entry.tasks
}

// brief is how many of the lines come before those of its subagents.
func (r sidebarRow) brief() int {
	switch {
	case r.merged, r.kind == rowIdle && r.stands == 0:
		return 0
	case r.kind == rowAgent && r.entry.reason != "":
		return 2
	}
	return 1
}

func (r sidebarRow) high() int {
	if r.merged || r.kind != rowAgent {
		return r.brief()
	}
	return r.brief() + len(r.tasks())
}

func (r sidebarRow) lines() []string {
	if r.kind != rowAgent {
		return []string{r.heading}
	}
	out := []string{r.entry.name}
	if r.allCounted && r.entry.folded != "" {
		out[0] = r.entry.folded
	}
	if r.entry.reason != "" {
		out = append(out, r.entry.reason)
	}
	return append(out, r.tasks()...)
}

// sidebarSavings are what the sidebar gives up when not all fits, the least
// useful first. Each is made row by row from the bottom, and only until the rest
// fits.
var sidebarSavings = []func(rows []sidebarRow, i int){
	mergeResting,
	func(rows []sidebarRow, i int) { rows[i].doneCounted = true },
	func(rows []sidebarRow, i int) { rows[i].allCounted = rows[i].allCounted || !rows[i].focused },
	func(rows []sidebarRow, i int) { rows[i].close = true },
	func(rows []sidebarRow, i int) { rows[i].allCounted = true },
}

// mergeResting puts the agents at rest above a rowIdle on its line, if there are
// several.
func mergeResting(rows []sidebarRow, i int) {
	if rows[i].kind != rowIdle {
		return
	}
	var resting []int
	for j := rows[i].session + 1; j < i; j++ {
		if rows[j].resting() {
			resting = append(resting, j)
		}
	}
	if len(resting) < 2 {
		return
	}
	for _, j := range resting {
		rows[j].merged = true
		rows[j].show = 0
	}
	rows[i].stands = len(resting)
}

// gapsBefore says which of the rows that show have a blank line before them.
// Machines without sessions stay together.
func gapsBefore(rows []sidebarRow) []bool {
	gaps := make([]bool, len(rows))
	last := -1
	for i, r := range rows {
		if r.show == 0 {
			continue
		}
		heads := r.kind == rowSession || r.kind == rowMachine && last >= 0 && rows[last].kind != rowMachine
		if r.kind != rowSession && r.lead == 0 && last >= 0 && rows[last].kind == rowAgent {
			heads = heads || r.tree || rows[last].tree
		}
		gaps[i] = last >= 0 && heads && !r.close
		last = i
	}
	return gaps
}

func rowsHigh(rows []sidebarRow) int {
	n := 0
	for i, gap := range gapsBefore(rows) {
		n += rows[i].show
		if gap {
			n++
		}
	}
	return n
}

// bareShare is the part of a sidebar that is too small, one in so many, that
// machines without agents may take before agents that need no one.
const bareShare = 4

// fitRows decides what shows in room lines. If that is not all agents and
// machines, the last line is left to say so.
func fitRows(rows []sidebarRow, room int) {
	for i := range rows {
		rows[i].show = rows[i].high()
	}
	high := rowsHigh(rows)
	for _, save := range sidebarSavings {
		for i := len(rows) - 1; i >= 0 && high > room; i-- {
			save(rows, i)
			rows[i].show = rows[i].high()
			high = rowsHigh(rows)
		}
	}
	if high > room && !leaveOut(rows, room) {
		leaveOut(rows, room-1)
	}
}

// leaveOut shows only some of the rows: agents that need someone first, then the
// focused one, a few machines without agents, others at work and those at rest. An
// agent never shows without the heading that says where it is. It reports whether
// all agents and machines show after all, with less said of them.
func leaveOut(rows []sidebarRow, room int) bool {
	for i := range rows {
		rows[i].show = 0
	}
	// take shows n lines of a row, if there is room for them.
	take := func(i, n int) {
		type shown struct{ row, lines int }
		var before []shown
		show := func(i, n int) {
			before = append(before, shown{i, rows[i].show})
			rows[i].show = max(rows[i].show, n)
		}
		show(rows[i].session, 1)
		for lead := rows[i].lead; lead > 0; lead = rows[lead].lead {
			show(lead, 1)
		}
		show(i, min(n, rows[i].high()))
		if rowsHigh(rows) > room {
			for _, b := range slices.Backward(before) {
				rows[b.row].show = b.lines
			}
		}
	}

	var first, working, idle, machines []int
	for i, r := range rows {
		switch {
		case r.kind == rowMachine:
			machines = append(machines, i)
		case r.kind == rowSession || r.high() == 0:
		case r.kind == rowIdle || r.resting() || r.over && !r.focused:
			idle = append(idle, i)
		case r.agent.Attention() || r.focused || r.stuck:
			first = append(first, i)
		default:
			working = append(working, i)
		}
	}
	slices.SortStableFunc(first, func(a, b int) int {
		x, y := rows[a].agent, rows[b].agent
		return cmp.Or(
			cmp.Compare(btoi(y.Attention() || rows[b].stuck), btoi(x.Attention() || rows[a].stuck)),
			cmp.Compare(agentRank(x), agentRank(y)),
			x.Since.Compare(y.Since),
		)
	})
	some := min(len(machines), max(room, 0)/bareShare)
	for _, i := range slices.Concat(first, machines[:some], working, idle, machines[some:]) {
		take(i, 1)
	}
	// Who there is matters more than why one failed or what it started.
	for _, i := range slices.Concat(first, working) {
		if rows[i].show > 0 {
			take(i, rows[i].brief())
		}
	}
	for _, i := range slices.Concat(first, working) {
		if rows[i].show == rows[i].brief() {
			take(i, rows[i].high())
		}
	}
	return !slices.ContainsFunc(rows, func(r sidebarRow) bool { return r.show == 0 && r.high() > 0 })
}

// sidebarRows has nothing of the agents of a machine that is not connected.
func (m Model) sidebarRows() []sidebarRow {
	groups := map[*view][]sessionGroup{}
	placed := map[*view]placedJobs{}
	for _, v := range m.around() {
		if m.several() && m.troubleOf(v) != "" {
			continue
		}
		groups[v] = m.sessionGroups(v)
		placed[v] = placeJobs(v.jobs, groups[v], v.agents)
		// One whose agents all work for another session's is not listed.
		groups[v] = slices.DeleteFunc(groups[v], func(g sessionGroup) bool { return len(placed[v].sessions[g.id]) == 0 })
	}

	var rows []sidebarRow
	for _, v := range m.around() {
		if m.several() && len(groups[v]) == 0 {
			state := m.troubleOf(v)
			if state == "" && v.agentsKnown {
				state = noAgents
			}
			rows = append(rows, sidebarRow{kind: rowMachine, to: sidebarTarget{on: v}, heading: m.machineLine(v, state), session: len(rows)})
		}
		now := m.now().Add(v.clockAhead)
		for _, g := range groups[v] {
			session := len(rows)
			to := sidebarTarget{on: v, session: g.id}
			rows = append(rows, sidebarRow{kind: rowSession, to: to, heading: m.sessionHeading(v, g), session: session})
			var leads [deepestLevel + 1]int // the last agent at each level
			for _, p := range placed[v].sessions[g.id] {
				w := p.window
				r := sidebarRow{kind: rowAgent, to: to, session: session, entry: m.sidebarEntry(w, p.at, now), agent: w.Agent, focused: w.Focused, tree: p.at.inTree()}
				r.stuck = p.at.task != nil && p.at.task.State == domain.TaskStuck
				r.over = p.at.over && p.at.inTree() && w.Agent.State == domain.AgentIdle
				leads[p.at.level] = len(rows)
				if p.at.level > 0 {
					r.lead = leads[p.at.level-1]
				}
				// Nowhere is where a closed window leads.
				if r.to.window, r.to.idle = w.ID, w.ID == 0; w.ID != 0 {
					r.to.session = p.session
				}
				// The time orders those that need someone, across machines.
				r.agent.Since = agentAt{on: v, WindowInfo: domain.WindowInfo{Agent: w.Agent}}.since()
				rows = append(rows, r)
			}
			to.idle = true
			rows = append(rows, sidebarRow{kind: rowIdle, to: to, session: session})
		}
	}
	return rows
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
