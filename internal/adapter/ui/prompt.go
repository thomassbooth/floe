package ui

import (
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// prompt is a one-line input over the status bar. It stays open until its
// command succeeds, so a refused name can be fixed rather than retyped.
type prompt struct {
	label string
	text  []rune
	// at is where typing goes, as so many runes into the text.
	at     int
	submit func(string) domain.Command
	// act takes the text instead, in a prompt that is not for a session. It
	// opens whatever comes next, and back what escape goes back to.
	act  func(*Model, string) error
	back func(*Model)
	// example shows until something is typed.
	example string
	// hints show at the end of the line, the longest that there is room for.
	hints []string
	// err is why the last submit failed, until the text changes.
	err string
	// suggested is nil in a prompt that has nothing to choose from.
	suggested *suggestions
	// of is nil in a prompt that is not about a window.
	of *windowRef
}

func (p *prompt) window() (windowRef, bool) {
	if p.of == nil {
		return windowRef{}, false
	}
	return *p.of, true
}

func newPrompt(label, initial string, submit func(string) domain.Command) *prompt {
	p := &prompt{label: label, submit: submit, hints: []string{"enter save · esc cancel "}}
	p.set(initial)
	return p
}

func (p *prompt) set(text string) {
	p.text = []rune(text)
	p.at = len(p.text)
}

func (p *prompt) key(m *Model, k domain.Key) (domain.Command, bool) {
	switch {
	case k.Code == domain.KeyEnter && p.act != nil:
		if err := p.act(m, string(p.text)); err != nil {
			p.err = err.Error()
		}
		return nil, false
	case k.Code == domain.KeyEscape && p.back != nil:
		p.back(m)
		return nil, false
	case k.Code == domain.KeyEnter:
		cmd := p.submit(string(p.text))
		return cmd, cmd == nil
	case k.Code == domain.KeyEscape:
		return nil, true
	}
	before := string(p.text)
	switch {
	case k.Code == domain.KeyBackspace:
		if p.at > 0 {
			p.at--
			p.text = slices.Delete(p.text, p.at, p.at+1)
		}
	case k.Code == domain.KeyDelete:
		if p.at < len(p.text) {
			p.text = slices.Delete(p.text, p.at, p.at+1)
		}
	case k.Code == 'u' && k.Mod == domain.ModCtrl:
		p.set("")
	case k.Code == domain.KeyLeft:
		p.at = max(p.at-1, 0)
	case k.Code == domain.KeyRight:
		p.at = min(p.at+1, len(p.text))
	case k.Code == domain.KeyHome || k.Code == 'a' && k.Mod == domain.ModCtrl:
		p.at = 0
	case k.Code == domain.KeyEnd || k.Code == 'e' && k.Mod == domain.ModCtrl:
		p.at = len(p.text)
	case p.suggested != nil && (k.Code == domain.KeyDown || k.Code == domain.KeyTab && k.Mod == 0):
		p.set(p.suggested.move(1))
		p.err = ""
		return nil, false
	case p.suggested != nil && (k.Code == domain.KeyUp || k.Code == domain.KeyTab && k.Mod == domain.ModShift):
		p.set(p.suggested.move(-1))
		p.err = ""
		return nil, false
	case k.Text != "" && k.Mod&domain.ModCtrl == 0:
		p.insert(k.Text)
	}
	if string(p.text) != before {
		p.changed()
	}
	return nil, false
}

func (p *prompt) changed() {
	p.err = ""
	if p.suggested != nil {
		p.suggested.narrow(string(p.text))
	}
}

func (p *prompt) insert(text string) {
	for _, r := range text {
		if unicode.IsPrint(r) {
			p.text = slices.Insert(p.text, p.at, r)
			p.at++
			p.changed()
		}
	}
}

var lineBreaks = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\t", " ")

// paste puts several lines on one. A break never submits, since a line copied
// whole ends in one.
func (p *prompt) paste(text string) {
	p.insert(lineBreaks.Replace(strings.Trim(text, "\r\n")))
}

// wheel leaves windows free to scroll, as press does to click.
func (*prompt) wheel(Model, domain.Point) bool { return true }

func (p *prompt) result(_ *Model, r domain.Result) bool {
	if r.Err != nil {
		p.err = r.Err.Error()
		return false
	}
	return true
}

// press leaves the prompt open, so windows can still be clicked, but
// swallows clicks on the status bar, which the prompt covers. One on a
// suggestion picks it.
func (p *prompt) press(m *Model, at domain.Point) (bool, bool) {
	if p.suggested != nil {
		if i, inside := p.suggested.at(*m, at); inside {
			if i >= 0 {
				p.set(p.suggested.pick(i))
				p.err = ""
			}
			return false, false
		}
	}
	return false, at.Y != m.statusBarRow()
}

const (
	// minPromptText is what the label leaves the text on a narrow screen.
	minPromptText = 12
	// minPromptLabel is the least of the label worth showing.
	minPromptLabel = 7
	// aroundLabel is the badge's padding and the space after it.
	aroundLabel = 3
)

func (p *prompt) draw(m Model, scr uv.Screen) (*tea.Cursor, bool) {
	t := m.theme
	bar := m.barStyle()
	badge := lipgloss.NewStyle().Background(t.Accent).Foreground(t.BadgeFg).Bold(true).Padding(0, 1)

	text := string(p.text)
	textW := lipgloss.Width(text) + 1 // with the cursor
	options, hintStyle := p.hints, bar.Foreground(t.BarDim)
	if p.suggested != nil {
		if _, _, _, ok := p.suggested.box(m); ok {
			options = []string{"↑↓ pick · " + options[0]}
		}
	}
	if p.err != "" {
		options, hintStyle = []string{"✗ " + p.err + " "}, bar.Foreground(t.Error)
	}
	hint := options[0]
	hintW := lipgloss.Width(hint)

	name := ansi.Truncate(p.label, max(m.width-minPromptText-aroundLabel, 0), "…")
	if p.err != "" && lipgloss.Width(p.label)+aroundLabel+textW+hintW > m.width {
		name = "" // the reason to fix the text says enough
	}
	var label string
	if lipgloss.Width(name) >= minPromptLabel {
		label = badge.Render(name) + bar.Render(" ")
	}
	room := m.width - lipgloss.Width(label)

	// The hint gives way to long text, but a reason to fix it leaves the text
	// only a third. Text that does not fit shows its end, or where the typing is.
	textRoom := room
	switch {
	case p.err != "":
		textRoom = max(room-hintW, room/3)
	case textW+hintW > room:
		hint = ""
		for _, h := range options[1:] {
			if textW+lipgloss.Width(h) <= room {
				hint = h
				break
			}
		}
	}
	column := lipgloss.Width(string(p.text[:p.at]))
	if over := textW - textRoom; over > 0 {
		if column <= over { // the "…" would cover it
			over = max(column-textRoom/2, 0)
		}
		if over > 0 {
			text = ansi.TruncateLeft(text, over+1, "…")
			column -= over
		}
		text = ansi.Truncate(text, max(textRoom-1, 0), "…")
	}
	end := min(lipgloss.Width(label+text), m.width-1)
	cursor := min(lipgloss.Width(label)+column, end)
	hint = ansi.Truncate(hint, m.width-end-1, "…")
	var example string
	if len(p.text) == 0 && 1+lipgloss.Width(label+p.example+hint)+1 < m.width {
		example = p.example // after the cursor, so as not to seem typed
	}

	gap := strings.Repeat(" ", max(m.width-lipgloss.Width(label+text+hint+example)-1, 0))
	line := label + bar.Render(text+" ") + bar.Foreground(t.BarDim).Render(example) + bar.Render(gap) + hintStyle.Render(hint)
	row := m.statusBarRow()
	uv.NewStyledString(line).Draw(scr, uv.Rect(0, row, m.width, statusBarHeight))
	if p.suggested != nil {
		p.suggested.draw(m, scr)
	}
	return tea.NewCursor(cursor, row), true
}
