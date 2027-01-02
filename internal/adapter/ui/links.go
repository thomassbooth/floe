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

// clickedLink is a link in a window. asks is set if it is a sandbox's.
type clickedLink struct {
	domain.Link
	asks bool
}

// inSandbox reports whether what a window shows can come from a sandbox.
func inSandbox(w domain.WindowView) bool {
	return w.Sandbox == domain.MarkSandboxed || w.Sandbox == domain.MarkGuest
}

// outerLinks are the links of a window that the outer terminal is given. It would open one
// from a sandbox without showing where it goes, so it gets none of those.
func (m Model) outerLinks(w domain.WindowView, links []domain.Link) []uv.Link {
	if inSandbox(w) {
		return nil
	}
	return uvLinks(links, m.machine)
}

func (m *Model) clickLink(l clickedLink) tea.Cmd {
	if l.asks {
		m.openOverlay(&linkQuestion{link: l.Link})
		return nil
	}
	return m.followLink(l.Link)
}

func (m Model) linkAt(w domain.WindowView, p domain.Point) (clickedLink, bool) {
	g, ok := m.backend.Grid(w.Pane, m.topOf(w.Pane))
	if !ok {
		return clickedLink{}, false
	}
	l, ok := g.LinkAt(p.X-w.Content.X, p.Y-w.Content.Y)
	return clickedLink{Link: l, asks: inSandbox(w)}, ok
}

// copiesLink reports whether following a link copies it.
func (m Model) copiesLink(l domain.Link) bool {
	return l.IsFile() || m.openLink == nil || m.machine.Elsewhere && l.IsLocal()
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
	if m.copiesLink(l) {
		return m.copyLink(l.URL)
	}
	open := m.openLink
	return func() tea.Msg { return linkOpenedMsg{url: l.URL, err: open(l.URL)} }
}

func (m *Model) copyLink(url string) tea.Cmd {
	m.info = "copied link " + url
	return m.clipboard.copy(url)
}

// linkOpened copies a link that could not be opened.
func (m *Model) linkOpened(msg linkOpenedMsg) tea.Cmd {
	if msg.err != nil {
		return m.copyLink(msg.url)
	}
	m.info = "opened " + msg.url
	return nil
}
