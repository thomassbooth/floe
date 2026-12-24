package ui

import (
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/thomassbooth/floe/internal/domain"
)

// Programs' hyperlinks go to the outer terminal with the text, so it can
// open them itself. Many terminals keep clicks for floe, which asks for the
// mouse, so a click follows a link from here too.

type linkOpenedMsg struct {
	url string
	err error
}

// uvLinks works each link out once per frame. The first entry stands for
// no link, as do those the outer terminal would look for on the wrong machine.
func uvLinks(links []domain.Link, from Machine) []uv.Link {
	out := make([]uv.Link, len(links)+1)
	for i, l := range links {
		if from.Elsewhere && l.IsLocal() {
			continue
		}
		out[i+1].URL = l.URL
		if l.ID != "" {
			out[i+1].Params = "id=" + l.ID
		}
	}
	return out
}

func (m Model) linkAt(w domain.WindowView, p domain.Point) (domain.Link, bool) {
	x, y := p.X-w.Content.X, p.Y-w.Content.Y
	g, ok := m.backend.Grid(w.Pane, m.scroll[w.Pane])
	if !ok {
		return domain.Link{}, false
	}
	c := g.At(x, y)
	if c.Width == 0 && x > 0 { // the second half of a wide character
		c = g.At(x-1, y)
	}
	return g.LinkOf(c)
}

// followLink copies a file link instead of opening it, because opening one
// can run it and a link's text need not say where it goes. A link with no
// way to open, such as over SSH, is copied too.
func (m *Model) followLink(l domain.Link) tea.Cmd {
	if m.machine.Elsewhere && l.IsLocal() {
		cmd := m.copyLink(l.URL)
		m.info = "copied link, to something on " + m.machine.Name + ": " + l.URL
		return cmd
	}
	if l.IsFile() || m.openLink == nil {
		return m.copyLink(l.URL)
	}
	open := m.openLink
	return func() tea.Msg { return linkOpenedMsg{url: l.URL, err: open(l.URL)} }
}

func (m *Model) copyLink(url string) tea.Cmd {
	m.info = "copied link " + url
	return tea.SetClipboard(url)
}

// linkOpened copies a link that could not be opened.
func (m *Model) linkOpened(msg linkOpenedMsg) tea.Cmd {
	if msg.err != nil {
		return m.copyLink(msg.url)
	}
	m.info = "opened " + msg.url
	return nil
}
