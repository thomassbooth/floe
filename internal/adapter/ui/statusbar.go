package ui

import (
	"cmp"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// statusBar draws the bottom line and says where the things in it that
// can be clicked are.
func (m Model) statusBar(width int) (line string, spots barSpots) {
	t := m.theme
	bar := lipgloss.NewStyle().Background(t.BarBg).Foreground(t.BarFg)
	dim := bar.Foreground(t.BarDim)
	badge := m.badgeStyle()

	var left strings.Builder
	left.WriteString(badge.Render(m.sessionLabel()))
	left.WriteString(bar.Render(" "))
	for _, tab := range m.statusTabs() {
		style := dim
		switch {
		case tab.window.Focused:
			style = bar.Background(t.ActiveTabBg).Bold(true)
		case tab.window.Minimized:
			style = dim.Italic(true)
		}
		left.WriteString(style.Render(tab.label))
		if tab.marker.marker != "" {
			left.WriteString(style.Render(" "))
			mark := style.Foreground(tab.marker.color).Bold(tab.marker.bold)
			// The accent can be faint on the focused tab's background, so
			// there a working dot takes the label's color.
			if tab.window.Focused && tab.marker.color == t.Accent {
				mark = style
			}
			left.WriteString(mark.Render(tab.marker.marker))
		}
		left.WriteString(style.Render(" "))
	}

	// The count of agents comes first on the right, where it stays when
	// the rest is cut short.
	agents := countAgents(m.agents, 0).render(bar, t, false)
	var lead string
	if agents != "" {
		lead = agents + bar.Render("  ")
	}
	var right, toggle string
	// A message is news, so it outranks the count, which outranks the
	// rest of the right of the bar. Plain is set for the bar outside any
	// mode, whose toggle and prefix hint may go to make room for the count.
	message, plain := true, false
	switch {
	case m.notice != "":
		right = bar.Foreground(t.Error).Render("✗ " + m.notice + " ")
	case m.info != "":
		right = bar.Foreground(t.Accent).Render("✓ " + m.info + " ")
	case m.alert != nil:
		look := m.alert.look
		right = bar.Foreground(look.color).Bold(true).Render(look.marker) + bar.Foreground(look.color).Render(" "+m.alert.text+" ")
	default:
		message = false
	}
	switch {
	case message:
	case m.keys.Mode() == input.Prefix:
		// The full list is in the which-key popup.
		right = badge.Render("PREFIX") + dim.Render(" esc cancel ")
	case m.keys.Mode() == input.Repeat:
		right = badge.Render("REPEAT") + bar.Render(" ") + hints(m.keys.Keymap().Bindings, bar, dim, true) + dim.Render("· any other key exits ")
	case m.keys.Mode() == input.Arrange:
		// The badge doubles as the button that leaves arrange mode.
		toggle = badge.Render("ARRANGE")
		right = toggle + bar.Render(" ") + hints(m.keys.Keymap().Arrange, bar, dim, false)
	default:
		plain = true
		toggle = bar.Background(t.ActiveTabBg).Render(" arrange ")
		right = toggle + bar.Render("  ") + bar.Bold(true).Render(m.keys.Keymap().Prefix.String()) + dim.Render(" prefix ")
	}

	l := left.String()
	// The count of agents outranks the tabs that do not fit: it covers
	// every session, while each tab is one window of this one. A message,
	// or a mode with its badge, may take up to half the bar from them too.
	need := 0
	switch {
	case message:
		need = min(lipgloss.Width(right), width/2) + 1
	case !plain:
		need = lipgloss.Width(lead) + min(lipgloss.Width(right), width/2) + 1
	case agents != "":
		need = lipgloss.Width(agents) + 2
	}
	if need > 0 && lipgloss.Width(l)+need > width {
		l = ansi.Truncate(l, max(width-need, 0), dim.Render("…"))
	}
	room := width - lipgloss.Width(l) - 1
	switch {
	case lead == "" || lipgloss.Width(lead+right) <= room:
	case message:
		lead = ""
	case plain && lipgloss.Width(agents) < room:
		// Rather the count alone than the rest cut off mid-word.
		lead, right, toggle = agents+bar.Render(" "), "", ""
	}
	right = lead + right
	if lipgloss.Width(right) > room {
		right = ansi.Truncate(right, max(room, 0), "…")
	}
	gap := max(width-lipgloss.Width(l)-lipgloss.Width(right), 0)
	x0 := lipgloss.Width(l) + gap
	spots.agents = newSpan(x0, lipgloss.Width(agents), width)
	if toggle != "" {
		spots.toggle = newSpan(x0+lipgloss.Width(lead), lipgloss.Width(toggle), width)
	}
	return ansi.Truncate(l+bar.Render(strings.Repeat(" ", gap))+right, width, ""), spots
}

// barSpots says where the status bar's buttons are: the arrange toggle
// and the count of agents.
type barSpots struct {
	toggle, agents span
}

// span is a run of columns in the status bar, [x0, x1).
type span struct {
	x0, x1 int
}

// newSpan returns the span of width columns from x0, cut at the bar's
// width.
func newSpan(x0, width, barWidth int) span {
	if width <= 0 || x0 >= barWidth {
		return span{}
	}
	return span{x0: x0, x1: min(x0+width, barWidth)}
}

// has reports whether column x is in the span.
func (s span) has(x int) bool { return x >= s.x0 && x < s.x1 }

// statusTab is a window's tab in the status bar, covering columns
// [x0, x1): its label, a marker for what wants attention in it if
// anything does, and a space.
type statusTab struct {
	window domain.WindowView
	label  string
	marker agentLook
	x0, x1 int
}

// Markers after a tab's label for a window whose program is busy printing,
// or that rang the bell while another had focus.
const (
	busyMarker = "•"
	bellMarker = "!"
)

// tabMarker picks the one marker a window's tab has room for, the most
// urgent first: an agent waiting for an answer, then a bell, then an agent
// that is done, then one working or a program busy printing. An agent
// that is blocked outranks the bell since it cannot go on without
// someone, while a bell only says something happened.
func (m Model) tabMarker(w domain.WindowView) agentLook {
	t := m.theme
	agent, hasAgent := titleMarker(w.Agent, t)
	switch {
	case hasAgent && agent.marker == blockedMarker:
		return agent
	case w.Bell:
		return agentLook{marker: bellMarker, color: t.Error, bold: true}
	case hasAgent:
		return agent
	case w.Busy:
		return agentLook{marker: busyMarker, color: t.Accent}
	}
	return agentLook{}
}

// maxTabLabel is the most columns a tab's label takes, so one long name or
// title leaves room for the other tabs and the right of the bar.
const maxTabLabel = 24

// statusTabs lays out the window tabs that follow the session badge, in
// window order. Drawing and mouse clicks both use it, so a click always
// lands on the tab drawn there.
func (m Model) statusTabs() []statusTab {
	windows := slices.Clone(m.snap.Windows)
	slices.SortFunc(windows, func(a, b domain.WindowView) int { return cmp.Compare(a.ID, b.ID) })

	x := m.badgeWidth() + 1
	tabs := make([]statusTab, len(windows))
	for i, w := range windows {
		label := ansi.Truncate(" "+windowLabel(w), maxTabLabel, "…")
		marker := m.tabMarker(w)
		width := lipgloss.Width(label) + 1 // and the space after
		if marker.marker != "" {
			width += 1 + lipgloss.Width(marker.marker) // a space, then the marker
		}
		tabs[i] = statusTab{window: w, label: label, marker: marker, x0: x, x1: x + width}
		x += width
	}
	return tabs
}

func (m Model) sessionLabel() string {
	if m.snap.Name == "" {
		return "floe"
	}
	return m.snap.Name
}

// badgeWidth is how many columns the session badge takes.
func (m Model) badgeWidth() int {
	return lipgloss.Width(m.badgeStyle().Render(m.sessionLabel()))
}

func (m Model) badgeStyle() lipgloss.Style {
	return lipgloss.NewStyle().Background(m.theme.Accent).Foreground(m.theme.BadgeFg).Bold(true).Padding(0, 1)
}

// hint is one line of help: the keys for a command and what it does.
type hint struct {
	keys  []domain.Key
	help  string
	group string
}

// hintList describes bindings compactly, folding bindings with the same
// purpose, like the four directions of focus, into one entry each.
func hintList(bindings []input.Binding, repeatOnly bool) []hint {
	var list []hint
	index := map[string]int{}
	for _, b := range bindings {
		if len(b.Keys) == 0 || repeatOnly && !b.Repeat {
			continue
		}
		name := b.Help
		switch b.Command.(type) {
		case domain.FocusDirection:
			name = "focus"
		case domain.ResizeWindow:
			name = "resize"
		case domain.CycleSession:
			name = "prev/next"
		}
		if i, ok := index[name]; ok {
			list[i].keys = append(list[i].keys, b.Keys[0])
			continue
		}
		index[name] = len(list)
		list = append(list, hint{keys: []domain.Key{b.Keys[0]}, help: name, group: b.Group})
	}
	return list
}

// hints renders hintList on one line for the status bar.
func hints(bindings []input.Binding, key, dim lipgloss.Style, repeatOnly bool) string {
	list := hintList(bindings, repeatOnly)
	parts := make([]string, len(list))
	for i, h := range list {
		parts[i] = key.Bold(true).Render(joinKeys(h.keys)) + dim.Render(" "+h.help)
	}
	return strings.Join(parts, dim.Render(" · ")) + dim.Render(" ")
}

// joinKeys writes single-character keys together, like "hjkl", and anything
// else separated by slashes.
func joinKeys(keys []domain.Key) string {
	names := make([]string, len(keys))
	short := true
	for i, k := range keys {
		names[i] = k.String()
		short = short && len([]rune(names[i])) == 1
	}
	if short {
		return strings.Join(names, "")
	}
	return strings.Join(names, "/")
}
