package ui

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// addMachine is the row below the machines, in place of an ID.
const addMachine = "+"

// machineList is the overlay that lists the machines, this one first.
type machineList struct {
	// selected is kept by ID so the pick stays put while the list changes.
	selected string
	top      int
	// removing is set while it asks whether to remove the one selected.
	removing bool
}

func (m Model) machineRows() []string {
	rows := []string{""}
	for _, s := range m.list.Machines {
		rows = append(rows, s.ID)
	}
	return append(rows, addMachine)
}

func (o *machineList) index(rows []string) int {
	return max(slices.Index(rows, o.selected), 0)
}

func (o *machineList) key(m *Model, k domain.Key) (domain.Command, bool) {
	rows := m.machineRows()
	i := o.index(rows)
	s, saved := m.saved(rows[i])
	if o.removing {
		o.removing = false
		if saved && k.Code == 'y' {
			if err := m.machines.Remove(s.ID); err != nil {
				m.notice = err.Error()
				return nil, false
			}
			o.selected = rows[i+1]
			if o.selected == addMachine {
				o.selected = rows[i-1]
			}
			if s.ID == m.view.id {
				m.later = append(m.later, m.goHome(""))
			}
			m.later = append(m.later, m.machinesChanged())
		}
		return nil, false
	}
	switch {
	case k.Code == domain.KeyUp || k.Code == 'k':
		i = max(i-1, 0)
	case k.Code == domain.KeyDown || k.Code == 'j':
		i = min(i+1, len(rows)-1)
	case k.Code == domain.KeyEnter:
		o.enter(m, rows[i])
		return nil, false
	case k.Code == 'a':
		m.promptAddress(rows[i])
	case k.Code == 'r' && saved:
		m.promptMachine("rename machine", s, s.Machine.Name, m.machines.Rename)
	case k.Code == 'e' && saved:
		m.promptMachine("address", s, s.Address, m.machines.SetAddress)
	case k.Code == 'x' && saved:
		o.removing = true
	case k.Code == domain.KeyEscape || k.Code == 'q':
		m.opening = ""
		return nil, true
	}
	if o.selected != rows[i] {
		// Looking elsewhere is not waiting for that one any more.
		o.selected, m.opening = rows[i], ""
	}
	return nil, false
}

func (o *machineList) enter(m *Model, row string) {
	o.selected = row
	if row == addMachine {
		m.promptAddress(row)
		return
	}
	m.later = append(m.later, m.openMachine(row))
}

// press closes the list on a click outside it.
func (o *machineList) press(m *Model, p domain.Point) (bool, bool) {
	v := o.layout(*m)
	if !v.box.Contains(p.X, p.Y) {
		m.opening = ""
		return true, false
	}
	if row, ok := v.rows[p.Y]; ok {
		o.removing = false
		o.enter(m, row)
	}
	return false, false
}

func (*machineList) paste(string) {}

func (*machineList) wheel(Model, domain.Point) bool { return false }

const (
	// maxMachineNote is in lines, the last of which says what to do.
	maxMachineNote = 4
	minListedName  = 8
)

var machineListHelp = keyHelp{{"enter", "open"}, {"a", "add"}, {"r", "rename"}, {"e", "edit address"}, {"x", "remove"}, {"esc", "close"}}

// machineListView maps each screen row to the one it shows.
type machineListView struct {
	panel listBox
	box   domain.Rect
	lines []string
	rows  map[int]string
}

// layout is shared by drawing and clicks, so a click always lands on the
// machine drawn there. Each machine has a second line if they all fit with it.
func (o *machineList) layout(m Model) machineListView {
	t := m.theme
	rows := m.machineRows()
	sel := o.index(rows)
	o.selected = rows[sel]

	entries := make([]machineEntry, len(rows))
	nameW, statusW, detailW := 0, 0, 0
	for i, row := range rows {
		e := m.machineEntry(row)
		entries[i] = e
		statusW = max(statusW, lipgloss.Width(e.status))
		if row != addMachine {
			nameW = max(nameW, lipgloss.Width(e.name))
			detailW = max(detailW, lipgloss.Width(e.address), lipgloss.Width(e.detail))
		}
	}
	const around = 3 // the marker, with a space on each side
	box := m.newListBox(len(rows) + 1 + maxMachineNote)
	tall := box.margin && box.room >= 2*len(rows)+1+maxMachineNote
	wide := around + nameW + 2 + statusW + 1
	if tall {
		wide += min(detailW, maxMachineDetail) + 2
	}
	box.narrow(wide, machineListHelp)
	inner := box.inner
	tall = tall && inner >= around+nameW+2+minMachineDetail+2+statusW+1
	if !tall && inner < around+minListedName+2+statusW+1 {
		statusW = 0 // the names need the room
	}
	switch {
	case tall:
		detailW = inner - around - nameW - 2 - 2 - statusW - 1
	case statusW > 0:
		nameW = inner - around - 2 - statusW - 1
	default:
		nameW = inner - around
	}

	note, hint, noteColor := o.note(m, rows[sel])
	if tall && note == entries[sel].detail && lipgloss.Width(note) <= detailW+2+statusW {
		note = "" // it shows already
	}
	// The rows matter more, so the note gets what they leave.
	noteLines := wrapNote(note, hint, max(inner-around-1, 1), min(maxMachineNote, box.room-min(len(rows), 3)-1))
	if len(noteLines) > 0 {
		box.room -= 1 + len(noteLines)
	}
	from, to, help := 0, len(rows), machineListHelp
	if !tall {
		from, to, help = box.window(o.top, sel, len(rows), machineListHelp)
	}
	o.top = from
	spaced := tall && 3*len(rows)-2 <= box.room

	panel := panelStyle(t)
	var lines []listRow
	machineOn := map[int]string{} // by place in lines
	for i, row := range rows[from:to] {
		e, chosen := entries[from+i], from+i == sel
		base := panel
		if chosen {
			base = selectedStyle(t).Bold(false)
		}
		name := base.Bold(true)
		if row == m.view.id || row == addMachine {
			name = name.Foreground(t.Accent)
		}
		add := func(text string) {
			machineOn[len(lines)] = row
			lines = append(lines, listRow{text: text, selected: chosen})
		}
		if spaced && i > 0 {
			lines = append(lines, listRow{})
		}
		status := base.Render(strings.Repeat(" ", max(statusW-lipgloss.Width(e.status), 0))) + base.Foreground(e.color).Render(e.status) + base.Render(" ")
		switch {
		case row == addMachine:
			add(name.Render(" + ") + base.Render(ansi.Truncate(e.name, inner-around, "…")))
		case tall:
			indent := strings.Repeat(" ", around)
			add(base.Render(indent) + name.Render(pad(e.name, nameW)) + base.Render("  "+pad(shorten(e.address, detailW), detailW)+"  ") + status)
			below := base
			if !chosen {
				below = below.Foreground(t.BarDim)
			}
			add(below.Render(strings.Repeat(" ", around+nameW+2) + ansi.Truncate(e.detail, detailW+2+statusW, "…")))
		default:
			marker := " "
			if row == m.view.id {
				marker = "●"
			}
			line := name.Render(" "+marker+" ") + name.Render(pad(e.name, nameW))
			if statusW > 0 {
				line += base.Render("  ") + status
			}
			add(line)
		}
	}
	if len(noteLines) > 0 {
		lines = append(lines, listRow{})
		for _, l := range noteLines {
			lines = append(lines, listRow{text: panel.Foreground(noteColor).Render(strings.Repeat(" ", around) + l)})
		}
	}
	all, firstRow := box.lines("Machines", lines, help)
	v := machineListView{panel: box, lines: all, box: box.place(all), rows: map[int]string{}}
	for i, row := range machineOn {
		v.rows[v.box.Y+firstRow+i] = row
	}
	return v
}

const (
	minMachineDetail = 24
	maxMachineDetail = 48
)

// machineEntry is what the list says of a machine.
type machineEntry struct {
	name, address, detail, status string
	color                         color.Color
}

func (m Model) machineEntry(row string) machineEntry {
	t := m.theme
	e := machineEntry{name: hereName(), address: "this machine", color: t.BarDim}
	s, saved := m.saved(row)
	switch {
	case row == addMachine:
		return machineEntry{name: "Add a machine", color: t.BarDim}
	case !saved:
		e.detail = m.machineSummary(m.home())
	default:
		e.name, e.address, e.status = s.Machine.Name, s.Address, m.machineStatus(s)
		switch {
		case s.State == MachineConnected && e.status == s.Status:
			e.color = t.Success
			if v := m.views[s.ID]; v != nil {
				e.detail = m.machineSummary(v)
			}
		case s.State == MachineNeedsLogin:
			e.color, e.detail = t.Warn, s.Problem
		case s.State == MachineStuck:
			e.color, e.detail = t.Error, s.Problem
		default:
			e.detail = s.Problem
		}
	}
	if row == m.view.id && m.machineTrouble() == "" && m.opening == "" {
		e.status, e.color = "you are here", t.Accent
	}
	return e
}

// machineSummary is such as "2 sessions, 4 agents, 1 needs you".
func (m Model) machineSummary(v *view) string {
	count := func(n int, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %ss", n, one)
	}
	var parts []string
	if n := len(v.sessions.Sessions); n > 0 {
		parts = append(parts, count(n, "session"))
	}
	agents := 0
	for _, w := range v.agents {
		agents += btoi(w.Agent.Active())
	}
	if agents > 0 {
		parts = append(parts, count(agents, "agent"))
	}
	if n := countAgents(v.agents, 0).needYou(); n > 0 {
		parts = append(parts, needYou(n))
	}
	return strings.Join(parts, ", ")
}

// wrapNote puts text and then hint, which has a line of its own, on at most so
// many lines. The hint goes first, then the end of the text.
func wrapNote(text, hint string, width, most int) []string {
	var lines []string
	if text != "" {
		lines = strings.Split(ansi.Wrap(text, width, ""), "\n")
	}
	if hint != "" && most > min(len(lines), 1) {
		most--
	} else {
		hint = ""
	}
	if most = max(most, 0); len(lines) > most {
		cut := strings.Join(lines[max(most-1, 0):], " ")
		if lines = lines[:most]; most > 0 {
			lines[most-1] = ansi.Truncate(cut, width, "…")
		}
	}
	if hint != "" {
		lines = append(lines, hint)
	}
	return lines
}

// machineStatus goes by the connection for the machine on the screen, whose
// silence the UI hears of first.
func (m Model) machineStatus(s SavedMachine) string {
	switch {
	case s.State == MachineConnected && m.opening == s.ID:
		return "opening"
	case s.State == MachineConnected && s.Backend != nil && !s.Backend.Connected():
		return disconnected
	}
	return s.Status
}

// note says more about the machine that is selected, and what can be done.
func (o *machineList) note(m Model, id string) (text, hint string, fg color.Color) {
	t := m.theme
	s, saved := m.saved(id)
	switch {
	case !saved:
		return m.list.Problem, "", t.Error
	case o.removing:
		return "Remove " + s.Machine.Name + " from this list? Nothing there is touched.", "y removes it · any other key keeps it", t.Warn
	}
	switch s.State {
	case MachineAway:
		hint = "enter tries now · e edits address"
	case MachineNeedsLogin:
		hint = "enter logs in · e edits address"
	case MachineStuck:
		switch {
		case s.Fix.Verb != "":
			hint = "enter " + s.Fix.Verb + "s it, after asking"
		case s.Fix.Note != "":
			hint = "enter says what to do"
		default:
			hint = "enter tries again · e edits address"
		}
	case MachineConnected:
		if s.Same != "" {
			return "It is " + s.Same + ".", "", t.BarDim
		}
	}
	return s.Problem, hint, t.BarDim
}

func (o *machineList) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	v := o.layout(m)
	v.panel.draw(scr, v.lines)
	return nil, true
}
