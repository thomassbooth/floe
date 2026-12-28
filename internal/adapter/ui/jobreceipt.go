package ui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// maxReceipt is how wide a receipt is drawn at most, as its lines are short.
const maxReceipt = 104

// receiptView draws the receipt of a task's job in place of the list of tasks: what floe
// itself knows of how the job went, as domain.Job.Receipt words it.
func (o *jobList) receiptView(m Model, v jobListView, t taskAt) jobListView {
	box := m.newListBox(3)
	box.narrow(maxReceipt, nil)
	rows := m.receiptRows(t, box.inner)

	// Its title stays, and of the rest a line less than the page is turned, so that the
	// last one read is still there.
	room := max(box.room-1, 1)
	o.receiptPage = max(room-1, 1)
	o.receiptTop = max(min(o.receiptTop, len(rows)-room), 0)
	end := min(o.receiptTop+room, len(rows))
	title := "Receipt of " + t.job.Title()
	if m.several() {
		title += " on " + m.nameOf(t.on)
	}
	if len(rows) > room {
		title += fmt.Sprintf(", lines %d to %d of %d", o.receiptTop+1, end, len(rows))
	}
	head := listRow{text: panelStyle(m.theme).Bold(true).Render(" " + ansi.Truncate(visible(title), max(box.inner-4, 1), "…"))}
	help := keyHelp{{"r", "tasks"}, {"esc", "close"}}
	if len(rows) > room {
		help = append(keyHelp{{"space b", "page"}, {"jk", "line"}}, help...)
	}
	help = m.withTabs(&box, help, true)
	lines, _ := box.lines("Jobs", append([]listRow{head}, rows[o.receiptTop:end]...), help)
	v.lines, v.panel, v.box = lines, box, box.place(lines)
	v.listEnd = v.box.Right()
	if box.heading {
		v.tabs = v.box.Y + btoi(box.margin)
	}
	return v
}

// receiptRows wraps the receipt of a task's job to a width, without its title. Its last
// line says how to see all that a check printed, and where, as the files are on the job's
// machine.
func (m Model) receiptRows(t taskAt, width int) []listRow {
	th := m.theme
	base := panelStyle(th)
	styles := map[domain.ReceiptKind]lipgloss.Style{
		domain.ReceiptPlain:   base,
		domain.ReceiptHeading: base.Bold(true),
		domain.ReceiptGood:    base.Foreground(th.Success),
		domain.ReceiptBad:     base.Foreground(th.Error),
		domain.ReceiptNote:    base.Foreground(th.BarDim),
	}
	styles[domain.ReceiptMore] = base
	away := m.several() && t.on.id != ""
	var rows []listRow
	// The first line is the title, which receiptView draws.
	for _, l := range t.job.Receipt(time.Local)[1:] {
		text := l.Text
		if away && l.Kind == domain.ReceiptNote && text == "All that a check printed: "+t.job.OutputHelp() {
			text += ", run on " + m.nameOf(t.on)
		}
		if text == "" {
			rows = append(rows, listRow{})
			continue
		}
		indent := 1 + 2*l.Indent
		for k, part := range wrapWords(text, width-indent-3) {
			if k > 0 {
				// Spaces that a row would begin with are where it was wrapped.
				if part = strings.TrimLeft(part, " "); part == "" {
					continue
				}
				part = wrapMark + part
			}
			rows = append(rows, listRow{text: base.Render(fmt.Sprintf("%*s", indent, "")) + styles[l.Kind].Render(part)})
		}
	}
	return rows
}

// wrapMark begins each further row of a line that is too long for one, so that the end
// of what someone wrote cannot pass for a line of floe's.
const wrapMark = "… "

// wrapWords wraps a text at its spaces alone, as a receipt has commands and paths, where
// a hyphen is no place for a new line. Only a word that is longer than a line is cut.
func wrapWords(text string, width int) []string {
	width = max(width, 1)
	var out []string
	for _, para := range strings.Split(visible(text), "\n") {
		line := ""
		for i, word := range strings.Split(para, " ") {
			if i > 0 && lipgloss.Width(line)+1+lipgloss.Width(word) <= width {
				line += " " + word
				continue
			}
			if i > 0 {
				out = append(out, line)
			}
			parts := strings.Split(ansi.Hardwrap(word, width, true), "\n")
			out = append(out, parts[:len(parts)-1]...)
			line = parts[len(parts)-1]
		}
		out = append(out, line)
	}
	return out
}
