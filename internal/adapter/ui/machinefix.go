package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// machineFix is the overlay that asks whether to install floe on a machine or
// the like, or says why that cannot be done or went wrong. It goes back to where
// the user was.
type machineFix struct {
	id, name string
	fix      Fix
	failed   bool
	// clicked is set if the user came from the sidebar, not from the list.
	clicked bool
	// top is the first line shown of a text that does not fit.
	top int
}

func (o *machineFix) key(m *Model, k domain.Key) (domain.Command, bool) {
	switch {
	case k.Code == domain.KeyUp:
		o.top = max(o.top-1, 0)
		return nil, false
	case k.Code == domain.KeyDown:
		o.top++ // layout knows the end
		return nil, false
	case k.Code == 'y' && k.Mod&domain.ModCtrl == 0 && o.fix.Question != "":
		// What it asked about may be another machine by now.
		if s, ok := m.saved(o.id); ok && s.Fix == o.fix {
			m.later = append(m.later, m.install(o.id, o.clicked))
			return nil, false
		}
	}
	if o.clicked {
		return nil, true
	}
	m.openOverlay(&machineList{selected: o.id})
	return nil, false
}

func (o *machineFix) press(m *Model, p domain.Point) (bool, bool) {
	if _, _, box := o.layout(*m); !box.Contains(p.X, p.Y) {
		return true, false
	}
	return false, false
}

func (*machineFix) paste(string) {}

func (*machineFix) wheel() bool { return false }

// maxFixText keeps lines short enough to read.
const maxFixText = 74

func (o *machineFix) layout(m Model) (panel listBox, lines []string, box domain.Rect) {
	heading, help := o.name, "any key goes back"
	switch {
	case o.fix.Question != "":
		heading, help = o.fix.Question, "y yes · any other key no"
	case o.failed:
		heading = o.name + ": it did not work"
	}
	wrap := func(width int) []string {
		var out []string
		for text := range strings.SplitSeq(o.fix.Note, "\n") {
			out = append(out, strings.Split(ansi.Wrap(text, max(width, 1), ""), "\n")...)
		}
		return out
	}
	// A heading that is too long for one line is as much of the question.
	b := m.newListBox(0)
	width := min(b.inner-2, maxFixText)
	text := wrap(width)
	if lipgloss.Width(heading) > width {
		text = append(append(strings.Split(ansi.Wrap(heading, max(width, 1), ""), "\n"), ""), text...)
		heading = "Machines"
	}
	b = m.newListBox(len(text))
	longest := lipgloss.Width(heading)
	for _, l := range text {
		longest = max(longest, lipgloss.Width(l))
	}
	b.narrow(longest+2, help)
	from := max(min(o.top, len(text)-b.room), 0)
	o.top = from
	style := lipgloss.NewStyle().Background(m.theme.BarBg).Foreground(m.theme.BarFg)
	var rows []string
	for _, l := range text[from:min(from+b.room, len(text))] {
		l = ansi.Truncate(" "+l, b.inner, "…")
		rows = append(rows, style.Render(l+strings.Repeat(" ", max(b.inner-lipgloss.Width(l), 0))))
	}
	if len(text) > b.room {
		help = "↑↓ more · " + help
	}
	lines, _ = b.lines(heading, rows, help)
	return b, lines, b.place(lines)
}

func (o *machineFix) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	panel, lines, _ := o.layout(m)
	panel.draw(scr, lines)
	return nil, true
}
