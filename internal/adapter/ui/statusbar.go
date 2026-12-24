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

func (m Model) statusBar(width int) (line string, spots barSpots) {
	t := m.theme
	bar := lipgloss.NewStyle().Background(t.BarBg).Foreground(t.BarFg)
	dim := bar.Foreground(t.BarDim)
	badge := m.badgeStyle()

	machine := m.machineLabel(width)
	machineW := lipgloss.Width(machine)
	least := 0
	if machineW > 0 {
		least = machineW + 1 // with what marks the rest as cut off
	}
	var left strings.Builder
	left.WriteString(machine)
	left.WriteString(badge.Render(m.sessionLabel()))
	left.WriteString(bar.Render(" "))
	tabs := m.statusTabs()
	for _, tab := range tabs {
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
			// The accent can be faint on the focused tab's background.
			if tab.window.Focused && tab.marker.color == t.Accent {
				mark = style
			}
			left.WriteString(mark.Render(tab.marker.marker))
		}
		left.WriteString(style.Render(" "))
	}

	// It covers every connected machine, as the sidebar does.
	// The agent count leads the right side so it stays when the rest is cut.
	agents := countAgents(infos(m.allAgents()), 0).render(bar, t, false)
	var lead string
	if agents != "" {
		lead = agents + bar.Render("  ")
	}
	var right, toggle string
	// A message outranks the count, which outranks the rest of the right.
	// Plain is the bar outside any mode, whose toggle and prefix hint may
	// go to make room for the count.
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
	// The agent count, covering every session, outranks tabs that do not
	// fit. A message or a mode badge may take up to half the bar from them.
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
		// Which machine this is, and that it is gone, outrank the rest.
		l = ansi.Truncate(l, max(width-need, least), dim.Render("…"))
	}
	spots.machine = newSpan(0, machineW, lipgloss.Width(l))
	spots.badge = newSpan(machineW, m.badgeWidth(), lipgloss.Width(l))
	for _, tab := range tabs {
		// Only as much of the tab as was not cut off.
		if tab.span = newSpan(tab.x0, tab.x1-tab.x0, lipgloss.Width(l)); tab.span != (span{}) {
			spots.tabs = append(spots.tabs, tab)
		}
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

// barSpots are what can be clicked in the status bar, where it shows.
type barSpots struct {
	machine, badge, toggle, agents span
	tabs                           []statusTab
}

// span is a run of columns in the status bar, [x0, x1).
type span struct {
	x0, x1 int
}

func newSpan(x0, width, barWidth int) span {
	if width <= 0 || x0 >= barWidth {
		return span{}
	}
	return span{x0: x0, x1: min(x0+width, barWidth)}
}

func (s span) has(x int) bool { return x >= s.x0 && x < s.x1 }

type statusTab struct {
	span
	window domain.WindowView
	label  string
	marker agentLook
}

const (
	busyMarker = "•"
	bellMarker = "!"
)

// tabMarker picks the most urgent marker. An agent that is blocked, or that
// failed unseen, outranks the bell since it cannot go on without someone, while a
// bell only says something happened.
func (m Model) tabMarker(w domain.WindowView) agentLook {
	t := m.theme
	agent, hasAgent := titleMarker(w.Agent, t)
	switch {
	case hasAgent && agentRank(w.Agent) <= rankFailed:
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

// maxTabLabel keeps one long title from crowding out the other tabs.
const maxTabLabel = 24

// statusTabs gives every tab its place, including those the bar has no room
// for. Clicks go by barSpots.
func (m Model) statusTabs() []statusTab {
	windows := slices.Clone(m.snap.Windows)
	slices.SortFunc(windows, func(a, b domain.WindowView) int { return cmp.Compare(a.ID, b.ID) })

	x := lipgloss.Width(m.machineLabel(m.width)) + m.badgeWidth() + 1
	tabs := make([]statusTab, len(windows))
	for i, w := range windows {
		label := ansi.Truncate(" "+windowLabel(w), maxTabLabel, "…")
		marker := m.tabMarker(w)
		width := lipgloss.Width(label) + 1 // and the space after
		if marker.marker != "" {
			width += 1 + lipgloss.Width(marker.marker) // a space, then the marker
		}
		tabs[i] = statusTab{window: w, label: label, marker: marker, span: span{x0: x, x1: x + width}}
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

func (m Model) badgeWidth() int {
	return lipgloss.Width(m.badgeStyle().Render(m.sessionLabel()))
}

func (m Model) badgeStyle() lipgloss.Style {
	return lipgloss.NewStyle().Background(m.theme.Accent).Foreground(m.theme.BadgeFg).Bold(true).Padding(0, 1)
}

type hint struct {
	keys  []domain.Key
	help  string
	group string
}

// hintList folds bindings with the same purpose, like the four directions
// of focus, into one entry each.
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

func hints(bindings []input.Binding, key, dim lipgloss.Style, repeatOnly bool) string {
	list := hintList(bindings, repeatOnly)
	parts := make([]string, len(list))
	for i, h := range list {
		parts[i] = key.Bold(true).Render(joinKeys(h.keys)) + dim.Render(" "+h.help)
	}
	return strings.Join(parts, dim.Render(" · ")) + dim.Render(" ")
}

// joinKeys writes single-character keys together, like "hjkl", and others
// separated by slashes.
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
