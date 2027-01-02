package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// linkQuestion is the overlay that shows all of a link from a sandbox before it is followed.
// The text that was clicked need not say where the link goes, and the address itself can carry
// out what the program could read.
type linkQuestion struct {
	link domain.Link
	// top is the first line shown of an address that does not fit, and seen is set once its
	// last one was.
	top  int
	seen bool
}

func (o *linkQuestion) key(m *Model, k domain.Key) (domain.Command, bool) {
	switch {
	case k.Code == domain.KeyUp:
		o.top = max(o.top-1, 0)
		return nil, false
	case k.Code == domain.KeyDown:
		o.top++ // layout knows the end
		return nil, false
	case k.Code == 'y' && k.Mod&domain.ModCtrl == 0:
		if !o.seen {
			return nil, false
		}
		m.later = append(m.later, m.followLink(o.link))
	}
	return nil, true
}

func (o *linkQuestion) press(m *Model, p domain.Point) (bool, bool) {
	_, _, box := o.layout(*m)
	return !box.Contains(p.X, p.Y), false
}

func (*linkQuestion) paste(string) {}

func (*linkQuestion) wheel(Model, domain.Point) bool { return false }

func (o *linkQuestion) layout(m Model) (panel listBox, lines []string, box domain.Rect) {
	heading, help := "Open this link from a sandbox?", keyHelp{{"y", "open"}}
	if m.copiesLink(o.link) {
		heading, help = "Copy this link from a sandbox?", keyHelp{{"y", "copy"}}
	}
	b := m.newListBox(0)
	width := max(min(b.inner-2, maxFixText), 1)
	text := strings.Split(ansi.Hardwrap(plainAddress(o.link.URL), width, true), "\n")
	b = m.newListBox(len(text))
	from := max(min(o.top, len(text)-b.room), 0)
	o.top = from
	o.seen = o.seen || from+b.room >= len(text)
	if !o.seen {
		help = nil
	}
	if help = append(help, keyHelp{{"esc", "cancel"}}...); len(text) > b.room {
		help = append(keyHelp{{"↑↓", "more"}}, help...)
	}
	longest := lipgloss.Width(heading)
	var rows []listRow
	for _, l := range text {
		longest = max(longest, lipgloss.Width(l))
	}
	for _, l := range text[from:min(from+b.room, len(text))] {
		rows = append(rows, listRow{text: panelStyle(m.theme).Render(" " + l)})
	}
	b.narrow(longest+2, help)
	lines, _ = b.lines(heading, rows, help)
	return b, lines, b.place(lines)
}

func (o *linkQuestion) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	panel, lines, _ := o.layout(m)
	panel.draw(scr, lines)
	return nil, true
}

// plainAddress has the bytes of an address that are not plain ASCII as percent codes. Others
// can look like a letter that they are not, or turn the text around.
func plainAddress(url string) string {
	var out strings.Builder
	for _, c := range []byte(url) {
		if c > ' ' && c < 0x7f {
			out.WriteByte(c)
		} else {
			fmt.Fprintf(&out, "%%%02X", c)
		}
	}
	return out.String()
}
