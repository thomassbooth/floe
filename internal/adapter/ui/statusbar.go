package ui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

func (m Model) statusBar(width int) (line string, spots barSpots) {
	t := m.theme
	bar := m.barStyle()
	dim := bar.Foreground(t.BarDim)
	mode := lipgloss.NewStyle().Background(t.Accent).Foreground(t.BadgeFg).Bold(true).Padding(0, 1)

	machine := m.machineLabel(width)
	machineW := lipgloss.Width(machine)
	least := 0
	if machineW > 0 {
		least = machineW + 1 // with what marks the rest as cut off
	}
	// It covers every connected machine, as the sidebar does.
	// The agent count leads the right side so it stays when the rest is cut.
	var agents string
	if n := countAgents(infos(m.allAgents()), 0).needYou(); n > 0 {
		agents = bar.Foreground(t.Warn).Bold(true).Render(needYou(n))
	}
	if n := m.stuckTasks(); n > 0 {
		if agents != "" {
			agents += bar.Render("  ")
		}
		agents += bar.Foreground(t.Error).Bold(true).Render(fmt.Sprintf("%d stuck", n))
	}
	if n := m.failedChecks(); n > 0 {
		if agents != "" {
			agents += bar.Render("  ")
		}
		failed := "1 check failed"
		if n > 1 {
			failed = fmt.Sprintf("%d checks failed", n)
		}
		agents += bar.Foreground(t.Error).Bold(true).Render(failed)
	}
	var lead, answer string
	if agents != "" {
		lead = agents + bar.Render("   ")
		if key := m.bindingKey("answer"); key != "" && len(m.asking()) > 0 {
			answer = bar.Bold(true).Render(key) + dim.Render(" answer")
		}
	}
	var right, toggle, missed string
	// A message outranks the count, which outranks the rest of the right.
	// Plain is the bar outside any mode, whose toggle and prefix hint may
	// go to make room for the count.
	message, plain := true, false
	// idle is the right outside any mode, and idleKeys all but its toggle.
	idleKeys := bar.Render(" ") + bar.Bold(true).Render(m.keys.Keymap().Prefix.String()) + dim.Render(" keys  ")
	idle := dim.Render(" arrange ") + bar.Render(" ") + idleKeys
	// badge is what of the right has to stay on a narrow bar.
	badge := 0
	// copying is what copyHints, of which only those that fit show, come after.
	var copying string
	var copyHints []hint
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
	case message && m.keys.Mode() == input.Copy:
		// A message must not hide where the next key goes.
		toggle = mode.Render("COPY")
		right = toggle + bar.Render("  ") + right
	case message:
	case m.keys.Mode() == input.Prefix:
		// The full list is in the which-key popup.
		right = bar.Foreground(t.Accent).Bold(true).Render(m.keys.Keymap().Prefix.String()) + dim.Render(" then a key") +
			bar.Render(helpGap) + bar.Bold(true).Render("esc") + dim.Render(" cancel  ")
	case m.keys.Mode() == input.Repeat:
		right = mode.Render("REPEAT") + bar.Render(" ") + hints(m.keys.Keymap().Bindings, bar, dim, true) + dim.Render("· any other key exits ")
	case m.keys.Mode() == input.Arrange:
		// The badge doubles as the button that leaves arrange mode.
		toggle = mode.Render("ARRANGE")
		right = toggle + bar.Render(" ") + hints(m.keys.Keymap().Arrange, bar, dim, false)
	case m.keys.Mode() == input.Copy:
		toggle = mode.Render("COPY")
		copying = toggle + bar.Render(" ")
		if count := m.copyMode.matchCount(m); count != "" {
			copying += bar.Bold(true).Render(count) + bar.Render(helpGap)
			badge = lipgloss.Width(copying)
		}
		copyHints = m.copyHints()
		right = copying + renderHints(copyHints, bar, dim)
	default:
		plain = true
		toggle, right = dim.Render(" arrange "), idle
		if c := m.missedCounts(); c != (agentCounts{}) {
			if key := m.bindingKey("earlier"); key != "" {
				missed = dim.Render("while away ") + c.render(bar, t) + bar.Bold(true).Render("  "+key) + bar.Render(helpGap)
			}
		}
	}

	named := machine + m.badge()
	// Beside the sidebar, the numbers start under the windows.
	x := max(lipgloss.Width(named), m.sessionX+1) + 1
	beside := func(right string) int { return width - x - 2 - lipgloss.Width(right) }
	// They are fitted beside the idle right first, whatever is there now, so that
	// they stay as they are when the prefix key is pressed.
	pages, fits := m.fitPages(beside(lead+idle), barSteps...)
	if !fits {
		lone := ""
		if agents != "" {
			lone = agents + bar.Render(" ")
		}
		leadLeft, rightLeft := lead, idleKeys
		if pages, fits = m.fitPages(beside(lead+idleKeys), numbersOnly); !fits {
			leadLeft, rightLeft = lone, ""
			pages, _ = m.fitPages(beside(lone), append([]barStep{numbersOnly}, tightest...)...)
		}
		if plain {
			lead, right, toggle, answer = leadLeft, rightLeft, "", ""
		}
	}
	if m.keys.Mode() == input.Prefix && !message && lipgloss.Width(lead+right) > beside("")-pages.width {
		right = bar.Foreground(t.Accent).Bold(true).Render(m.keys.Keymap().Prefix.String()) + dim.Render(" then a key ")
	}
	// The agent count, covering every session, outranks windows that do not
	// fit. A message or a mode badge may take up to half the bar from them.
	need := 0
	switch {
	case message:
		need = min(lipgloss.Width(right), width/2) + 1
	case !plain:
		need = lipgloss.Width(lead) + max(min(lipgloss.Width(right), width/2), badge) + 1
	case agents != "":
		need = lipgloss.Width(agents) + 2
	}
	if room := width - x - 1 - need; pages.width > room {
		pages, _ = m.fitPages(room, append(slices.Clone(barSteps), tightest...)...)
	}
	l := named
	if len(pages.parts) > 0 {
		l += bar.Render(strings.Repeat(" ", x-lipgloss.Width(named))) + pages.render()
		if lipgloss.Width(l)+need < width {
			l += bar.Render(" ")
		}
	}
	if lipgloss.Width(l)+need > width {
		// Which machine this is, and that it is gone, outrank the rest.
		room := max(width-need, least)
		mark := dim.Render("…")
		if strings.HasSuffix(ansi.Strip(ansi.Truncate(l, room-1, "")), "…") {
			mark = "" // a long name is cut off right there
		}
		l = ansi.Truncate(l, room, mark)
	}
	spots.machine = newSpan(0, machineW, lipgloss.Width(l))
	spots.badge = newSpan(machineW, m.badgeWidth(), lipgloss.Width(l))
	// Only as much as was not cut off can be clicked.
	onBar := func(s span) span { return newSpan(x+s.x0, s.x1-s.x0, lipgloss.Width(l)) }
	for _, tab := range pages.tabs {
		if tab.span = onBar(tab.span); tab.span != (span{}) {
			spots.tabs = append(spots.tabs, tab)
		}
	}
	for _, page := range pages.pages {
		if page.span = onBar(page.span); page.span != (span{}) {
			spots.pages = append(spots.pages, page)
		}
	}
	room := width - lipgloss.Width(l) - 1
	for len(copyHints) > 0 && lipgloss.Width(lead+right) > room {
		// The last one, which is the way out, goes last.
		at := max(len(copyHints)-2, 0)
		copyHints = slices.Delete(copyHints, at, at+1)
		right = copying + renderHints(copyHints, bar, dim)
	}
	if !plain || lipgloss.Width(lead+answer+helpGap+right) > room {
		answer = ""
	}
	if answer != "" {
		answer += bar.Render(helpGap)
	}
	if lipgloss.Width(missed+lead+answer+right) > room {
		missed = ""
	}
	if answer != "" {
		// The question gets what is left.
		if asks := m.nextAsks(room - lipgloss.Width(missed+lead+answer+right)); asks != "" {
			answer = asks + bar.Render(helpGap) + answer
		}
		lead += answer
	}
	switch {
	case lead == "" || lipgloss.Width(lead+right) <= room:
	case message:
		lead = ""
	}
	right = missed + lead + right
	if lipgloss.Width(right) > room {
		right = ansi.Truncate(right, max(room, 0), "…")
	}
	gap := max(width-lipgloss.Width(l)-lipgloss.Width(right), 0)
	spots.missed = newSpan(lipgloss.Width(l)+gap, max(lipgloss.Width(missed)-len(helpGap), 0), width)
	x0 := lipgloss.Width(l) + gap + lipgloss.Width(missed)
	if lead != "" {
		spots.agents = newSpan(x0, lipgloss.Width(agents), width)
	}
	if answer != "" {
		spots.answer = newSpan(x0+lipgloss.Width(agents)+len(helpGap), lipgloss.Width(answer)-len(helpGap), width)
	}
	if toggle != "" {
		spots.toggle = newSpan(x0+lipgloss.Width(lead), lipgloss.Width(toggle), width)
	}
	return ansi.Truncate(l+bar.Render(strings.Repeat(" ", gap))+right, width, ""), spots
}

const (
	// minBarAsks tells enough of a question to be worth the room.
	minBarAsks = 24
	maxBarAsks = 72
)

// nextAsks is who the answer key goes to first and what it asks, such as
// "rate limits  Which limit should come first?", if room has enough of that and
// a gap after it.
func (m Model) nextAsks(room int) string {
	room = min(room-len(helpGap), maxBarAsks)
	if room < minBarAsks {
		return ""
	}
	a := m.asking()[0]
	bar := m.barStyle()
	name := shorten(visible(agentListName(a)), room/3)
	return ansi.Truncate(bar.Render(name)+bar.Foreground(m.theme.BarDim).Render("  "+asksOnOneLine(a.Agent)), room, "…")
}

// barSpots are what can be clicked in the status bar, where it shows.
type barSpots struct {
	machine, badge, toggle, agents, missed, answer span
	tabs                                           []barTab
	// pages are looked at after tabs, whose numbers can be on them.
	pages []barPage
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
	// Beside the sidebar, which has the same agents, it would only say so twice.
	hasAgent = hasAgent && m.sessionX == 0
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

func (m Model) sessionLabel() string {
	if m.snap.Name == "" {
		return "floe"
	}
	return m.snap.Name
}

func (m Model) badgeWidth() int { return lipgloss.Width(m.badge()) }

// badge names the session.
func (m Model) badge() string {
	bar := m.barStyle()
	margin := barMargin
	if m.machine.Name != "" {
		margin = 1
	}
	return bar.Render(strings.Repeat(" ", margin)) + bar.Foreground(m.theme.Accent).Bold(true).Render(m.sessionLabel()) + bar.Render("  ")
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
		switch c := b.Command.(type) {
		case domain.FocusDirection:
			name = "window that way"
		case domain.ResizeWindow:
			name = "resize"
		case domain.CycleSession:
			name = "prev, next session"
		case domain.CyclePage:
			name = "prev, next page"
		case domain.MoveToPage:
			if c.Page.Delta != 0 {
				name = "to prev, next page"
			}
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
	return renderHints(hintList(bindings, repeatOnly), key, dim)
}

func renderHints(list []hint, key, dim lipgloss.Style) string {
	if len(list) == 0 {
		return ""
	}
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
