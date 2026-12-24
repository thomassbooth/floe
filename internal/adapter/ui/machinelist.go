package ui

import (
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

func (*machineList) wheel() bool { return false }

const (
	machineListHelp = "enter open · a add · r rename · x remove"
	// maxMachineNote is in lines, the last of which says what to do.
	maxMachineNote = 4
	minListedName  = 8
)

// machineListView maps each screen row to the one it shows.
type machineListView struct {
	panel listBox
	box   domain.Rect
	lines []string
	rows  map[int]string
}

// layout is shared by drawing and clicks, so a click always lands on the
// machine drawn there.
func (o *machineList) layout(m Model) machineListView {
	t := m.theme
	rows := m.machineRows()
	sel := o.index(rows)
	o.selected = rows[sel]

	nameW, statusW := lipgloss.Width(hereName()), 0
	for _, s := range m.list.Machines {
		nameW = max(nameW, lipgloss.Width(s.Machine.Name))
		statusW = max(statusW, lipgloss.Width(m.machineStatus(s)))
	}
	const around = 3 // the marker, with a space on each side
	box := m.newListBox(len(rows) + 1 + maxMachineNote)
	box.narrow(around+nameW+2+statusW+1, machineListHelp)
	inner := box.inner
	if statusW > 0 && inner < around+minListedName+2+statusW+1 {
		statusW = 0 // the names need the room
	}
	if statusW > 0 {
		nameW = inner - around - 2 - statusW - 1
	} else {
		nameW = inner - around
	}

	note, hint, noteColor := o.note(m, rows[sel])
	// The rows matter more, so the note gets what they leave.
	noteLines := wrapNote(note, hint, max(inner-around-1, 1), min(maxMachineNote, box.room-min(len(rows), 3)-1))
	if len(noteLines) > 0 {
		box.room -= 1 + len(noteLines)
	}
	from, to, help := box.window(o.top, sel, len(rows), machineListHelp)
	o.top = from

	panel := lipgloss.NewStyle().Background(t.BarBg).Foreground(t.BarFg)
	highlight := lipgloss.NewStyle().Background(t.Accent).Foreground(t.BadgeFg).Bold(true)
	pad := func(s string, w int, style lipgloss.Style) string {
		s = ansi.Truncate(s, w, "…")
		return style.Render(s + strings.Repeat(" ", max(w-lipgloss.Width(s), 0)))
	}
	var lines []string
	for i, row := range rows[from:to] {
		base := panel
		if from+i == sel {
			base = highlight
		}
		marker, name, status, statusColor := " ", hereName(), "", t.BarDim
		if row == m.view.id {
			marker = "●"
		}
		switch s, saved := m.saved(row); {
		case row == addMachine:
			marker, name = "+", "Add a machine"
		case saved:
			name, status = s.Machine.Name, m.machineStatus(s)
			switch {
			case s.State == MachineConnected && status == s.Status:
				statusColor = t.Success
			case s.State == MachineNeedsLogin:
				statusColor = t.Warn
			case s.State == MachineStuck:
				statusColor = t.Error
			}
		}
		line := pad(" "+marker+" ", around, base) + pad(name, nameW, base)
		if statusW > 0 {
			style := base
			if from+i != sel {
				style = style.Foreground(statusColor)
			}
			line += base.Render("  ") + pad(status, statusW, style) + base.Render(" ")
		}
		lines = append(lines, line)
	}
	if len(noteLines) > 0 {
		lines = append(lines, pad("", inner, panel))
		for _, l := range noteLines {
			lines = append(lines, pad(strings.Repeat(" ", around)+l, inner, panel.Foreground(noteColor)))
		}
	}
	all, firstRow := box.lines("Machines", lines, help)
	v := machineListView{panel: box, lines: all, box: box.place(all), rows: map[int]string{}}
	for i, row := range rows[from:to] {
		v.rows[v.box.Y+firstRow+i] = row
	}
	return v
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
