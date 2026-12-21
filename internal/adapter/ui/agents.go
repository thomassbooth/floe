package ui

import (
	"cmp"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/theme"
)

// This file is what the client shows of the coding agents in windows: the
// look of each state, the counts in the status bar and the session
// switcher, and the alerts when an agent starts waiting for someone.

// Markers for an agent's state, after a window's title and on its tab, and
// in the counts and the list of agents. Idle agents get one only in the
// list, so that a window with an agent at rest looks like any other.
const (
	blockedMarker = "?"
	doneMarker    = "✓"
	workingMarker = "•"
	idleMarker    = "○"
)

// agentLook is how an agent's state is drawn: its marker, its color and
// whether it is bold.
type agentLook struct {
	marker string
	color  color.Color
	bold   bool
}

// lookOf returns how to draw an agent in theme t, and false for no agent.
func lookOf(a domain.Agent, t theme.Theme) (agentLook, bool) {
	switch {
	case !a.Active():
		return agentLook{}, false
	case a.State == domain.AgentBlocked:
		return agentLook{marker: blockedMarker, color: t.Warn, bold: true}, true
	case a.Done():
		return agentLook{marker: doneMarker, color: t.Success, bold: true}, true
	case a.State == domain.AgentWorking:
		return agentLook{marker: workingMarker, color: t.Accent}, true
	}
	return agentLook{marker: idleMarker, color: t.BarDim}, true
}

// titleMarker is the marker drawn after a window's title for its agent:
// none for an idle one.
func titleMarker(a domain.Agent, t theme.Theme) (agentLook, bool) {
	look, ok := lookOf(a, t)
	if !ok || look.marker == idleMarker {
		return agentLook{}, false
	}
	return look, true
}

// agentRank orders agents by how much they want someone: blocked, then
// done, then working, then idle.
func agentRank(a domain.Agent) int {
	switch {
	case a.State == domain.AgentBlocked:
		return 0
	case a.Done():
		return 1
	case a.State == domain.AgentWorking:
		return 2
	}
	return 3
}

// sortAgents orders agents for the list: those wanting someone first, each
// group longest waiting first.
func sortAgents(list []domain.WindowInfo) []domain.WindowInfo {
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b domain.WindowInfo) int {
		return cmp.Or(
			cmp.Compare(agentRank(a.Agent), agentRank(b.Agent)),
			a.Agent.Since.Compare(b.Agent.Since),
			cmp.Compare(a.SessionName, b.SessionName),
			cmp.Compare(a.Window, b.Window),
		)
	})
	return list
}

// agentCounts is how many agents are blocked, done and working.
type agentCounts struct {
	blocked, done, working int
}

// countAgents counts the agents in list, or only those in session when it
// is not zero.
func countAgents(list []domain.WindowInfo, session domain.SessionID) agentCounts {
	var c agentCounts
	for _, w := range list {
		if session != 0 && w.Session != session {
			continue
		}
		switch agentRank(w.Agent) {
		case 0:
			c.blocked++
		case 1:
			c.done++
		case 2:
			c.working++
		}
	}
	return c
}

// render writes the counts compactly, such as "?1 ✓2 •3", on background
// style base, leaving out those that are zero. It is empty when all are.
// With plain set it uses base alone, for text on a highlight.
func (c agentCounts) render(base lipgloss.Style, t theme.Theme, plain bool) string {
	var parts []string
	add := func(n int, marker string, fg color.Color, bold bool) {
		if n == 0 {
			return
		}
		s := base
		if !plain {
			s = s.Foreground(fg).Bold(bold)
		}
		parts = append(parts, s.Render(fmt.Sprintf("%s%d", marker, n)))
	}
	add(c.blocked, blockedMarker, t.Warn, true)
	add(c.done, doneMarker, t.Success, true)
	add(c.working, workingMarker, t.Accent, false)
	return strings.Join(parts, base.Render(" "))
}

// agentAge says how long an agent has been in its state, compactly, such
// as "40s", "3m", "2h" or "5d".
func agentAge(since, now time.Time) string {
	if since.IsZero() {
		return ""
	}
	d := max(now.Sub(since), 0)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
}

// agentName is how alerts name an agent: its kind, or "an agent".
func agentName(w domain.WindowInfo) string {
	if w.Agent.Kind == "" {
		return "agent"
	}
	return w.Agent.Kind
}

// agentAlert is a passing message in the status bar about an agent that
// started waiting for someone.
type agentAlert struct {
	text string
	look agentLook
}

// agentsChanged takes a new list of agents. Each agent that has just
// become blocked or done, while no one here is looking at it, raises an
// alert in the status bar and, when notifications are on, a desktop
// notification. A list that comes before the client knows how things
// stood is how they already were, so it raises nothing.
func (m *Model) agentsChanged(list []domain.WindowInfo) tea.Cmd {
	prev, known := m.agents, m.agentsKnown
	m.agents, m.agentsKnown = list, true
	if !known {
		return nil
	}
	before := make(map[domain.PaneID]string, len(prev))
	for _, w := range prev {
		before[w.Pane] = w.Agent.Status()
	}
	var waiting []domain.WindowInfo
	for _, w := range list {
		if w.Agent.Attention() && before[w.Pane] != w.Agent.Status() {
			waiting = append(waiting, w)
		}
	}
	if len(waiting) == 0 {
		return nil
	}

	var cmds []tea.Cmd
	var unseen []domain.WindowInfo
	for _, w := range waiting {
		looking := m.looksAt(w)
		if !looking {
			unseen = append(unseen, w)
		}
		// Someone may be looking at the window but not at the terminal.
		if m.notify && (!looking || m.blurred) {
			cmds = append(cmds, tea.Raw(desktopNotification(alertText(w, true))))
		}
	}
	if len(unseen) > 0 {
		unseen = sortAgents(unseen)
		first := unseen[0]
		text := alertText(first, false)
		if more := len(unseen) - 1; more > 0 {
			text += fmt.Sprintf(" · %d more", more)
		}
		if key := m.bindingKey("next-agent"); key != "" {
			text += " · " + key
		}
		look, _ := lookOf(first.Agent, m.theme)
		m.alert = &agentAlert{text: text, look: look}
		m.info = ""
	}
	return tea.Batch(cmds...)
}

// looksAt reports whether this client shows w: it is the focused window of
// the session on screen.
func (m Model) looksAt(w domain.WindowInfo) bool {
	return w.Session == m.snap.Session && w.Window == m.snap.Focused
}

// alertText says what an agent wants, such as "claude in work:2 needs
// you". With full set it adds what a blocked agent asks, for a
// notification that is read away from the screen.
func alertText(w domain.WindowInfo, full bool) string {
	if w.Agent.State != domain.AgentBlocked {
		return fmt.Sprintf("%s in %s is done", agentName(w), w.Target())
	}
	text := fmt.Sprintf("%s in %s needs you", agentName(w), w.Target())
	if full && w.Agent.Message != "" {
		text += ": " + w.Agent.Message
	}
	return text
}

// maxNotification is the most runes of a desktop notification's text.
const maxNotification = 200

// desktopNotification is the escape sequence that asks the outer terminal
// to show a desktop notification: OSC 9, which iTerm2, Ghostty, kitty and
// WezTerm show, and other terminals ignore. Control characters are taken
// out, since one could end the sequence early, and the text starts with
// "floe: " so that terminals reading OSC 9 the ConEmu way, where a number
// comes first, never take it for one of their commands.
func desktopNotification(text string) string {
	clean := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return -1
		}
		return r
	}, "floe: "+text)
	if r := []rune(clean); len(r) > maxNotification {
		clean = string(r[:maxNotification-1]) + "…"
	}
	return ansi.Notify(clean)
}

// bindingKey describes the keys that run the named binding, such as
// "ctrl+b g", or "" when no key does.
func (m Model) bindingKey(name string) string {
	km := m.keys.Keymap()
	for _, b := range km.Bindings {
		if b.Name == name && len(b.Keys) > 0 {
			return km.Prefix.String() + " " + b.Keys[0].String()
		}
	}
	return ""
}

// openAgentList opens the list of agents and keeps the times in it going.
func (m *Model) openAgentList() tea.Cmd {
	m.overlay = newAgentList(m)
	return agentListTick()
}

// agentListTickMsg brings the times in the list of agents up to date.
type agentListTickMsg struct{}

// agentListTick asks for the times in the list of agents to move on. They
// show seconds at most, so once a second is enough.
func agentListTick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return agentListTickMsg{} })
}

// agentListTicked redraws the list's times while it is open, and stops
// once it is closed, so there is no ticking at other times.
func (m Model) agentListTicked() tea.Cmd {
	if _, ok := m.overlay.(*agentList); ok {
		return agentListTick()
	}
	return nil
}
