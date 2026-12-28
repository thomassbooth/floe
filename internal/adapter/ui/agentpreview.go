package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// agentPreview says more about the agent selected in the list. What it asks can
// be answered there (see reading).
type agentPreview struct {
	lines []string
	// answers is how many there are to pick from, if any can be picked.
	answers int
	// complete is set once the end shows, which takes scrolling a long text.
	complete bool
}

const previewMargin = 3

func (o *agentList) preview(m Model, a agentAt, width, height int) agentPreview {
	t := m.theme
	ground := lipgloss.NewStyle().Background(t.BarBg).Foreground(t.BarFg)
	quiet := ground.Foreground(t.BarDim)
	inner := width - 2*previewMargin

	look, _ := lookOf(a.Agent, t)
	state := ground.Foreground(look.color).Bold(true).Render(agentStatus(a.Agent))
	place := shorten(agentPlace(a.Agent), inner-lipgloss.Width(state)-2)
	gap := max(inner-lipgloss.Width(state)-lipgloss.Width(place), 0)
	head := state + ground.Render(strings.Repeat(" ", gap)) + quiet.Render(place)

	s := m.saying(a.Agent, ground, inner)
	// Above and below are the margin, the head and a blank line each.
	said, complete := o.fit(a.paneAt(), s, height-4, ground.Foreground(t.Warn))
	p := agentPreview{answers: s.picks, complete: complete}
	lines := []string{"", head, ""}
	for _, l := range said {
		lines = append(lines, l.text)
	}
	p.lines = previewBox(ground, lines, inner, height)
	return p
}

func previewBox(ground lipgloss.Style, lines []string, inner, height int) []string {
	var out []string
	side := ground.Render(strings.Repeat(" ", previewMargin))
	for i := range height {
		var l string
		if i < len(lines) {
			l = ansi.Truncate(lines[i], inner, "…")
		}
		out = append(out, side+l+ground.Render(strings.Repeat(" ", inner-lipgloss.Width(l)))+side)
	}
	return out
}

// agentStatus is the heading of the preview.
func agentStatus(a domain.Agent) string {
	switch {
	case a.AsksUser():
		return "Waiting for you"
	case a.AsksLeader:
		return "Asks its leader"
	}
	s := a.Status()
	return strings.ToUpper(s[:min(len(s), 1)]) + s[min(len(s), 1):]
}
