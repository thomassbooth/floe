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
	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/theme"
)

// Markers for an agent's state. Idle agents, and quiet ones that someone has
// looked at since, get one only in the agent list and the sidebar, so a window with an agent at rest looks like any other.
const (
	blockedMarker = "?"
	failedMarker  = "✗"
	doneMarker    = "✓"
	workingMarker = "•"
	quietMarker   = "~"
	idleMarker    = "○"
)

type agentLook struct {
	marker string
	color  color.Color
	bold   bool
}

func lookOf(a domain.Agent, t theme.Theme) (agentLook, bool) {
	a = a.ForUser()
	switch {
	case !a.Active():
		return agentLook{}, false
	case a.State == domain.AgentBlocked:
		return agentLook{marker: blockedMarker, color: t.Warn, bold: true}, true
	case a.Failed:
		// Until its next turn, but quieter once someone has seen it.
		return agentLook{marker: failedMarker, color: t.Error, bold: a.Unseen}, true
	case a.Done():
		return agentLook{marker: doneMarker, color: t.Success, bold: true}, true
	case a.State == domain.AgentWorking:
		return agentLook{marker: workingMarker, color: t.Accent}, true
	case a.State == domain.AgentQuiet && a.Unseen:
		return agentLook{marker: quietMarker, color: t.Warn}, true
	case a.State == domain.AgentQuiet:
		return agentLook{marker: quietMarker, color: t.BarDim}, true
	}
	return agentLook{marker: idleMarker, color: t.BarDim}, true
}

func titleMarker(a domain.Agent, t theme.Theme) (agentLook, bool) {
	look, ok := lookOf(a, t)
	if !ok || look.marker == idleMarker || a.State == domain.AgentQuiet && !a.Unseen {
		return agentLook{}, false
	}
	return look, true
}

// These order agents by how much they want someone.
const (
	rankBlocked = iota
	rankFailed
	rankQuiet
	rankDone
	rankWorking
	// rankFailedSeen is left alone by someone who knows.
	rankFailedSeen
	rankIdle
)

func agentRank(a domain.Agent) int {
	a = a.ForUser()
	switch {
	case a.State == domain.AgentBlocked:
		return rankBlocked
	case a.Failed && a.Unseen:
		return rankFailed
	case a.State == domain.AgentQuiet && a.Unseen:
		return rankQuiet
	case a.Done():
		return rankDone
	case a.State == domain.AgentWorking:
		return rankWorking
	case a.Failed:
		return rankFailedSeen
	}
	return rankIdle
}

// sortAgents puts those wanting someone first, each group longest waiting
// first.
func sortAgents(list []agentAt) []agentAt {
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b agentAt) int {
		return cmp.Or(
			cmp.Compare(agentRank(a.Agent), agentRank(b.Agent)),
			a.since().Compare(b.since()),
			cmp.Compare(a.SessionName, b.SessionName),
			cmp.Compare(a.Window, b.Window),
		)
	})
	return list
}

type agentCounts struct {
	blocked, failed, quiet, done, working int
}

// countAgents counts only those in session when it is not zero.
func countAgents(list []domain.WindowInfo, session domain.SessionID) agentCounts {
	var c agentCounts
	for _, w := range list {
		if session != 0 && w.Session != session {
			continue
		}
		switch agentRank(w.Agent) {
		case rankBlocked:
			c.blocked++
		case rankFailed:
			c.failed++
		case rankQuiet:
			c.quiet++
		case rankDone:
			c.done++
		case rankWorking:
			c.working++
		}
	}
	return c
}

// needYou counts those that cannot go on without someone, or may not be able
// to.
func (c agentCounts) needYou() int { return c.blocked + c.failed + c.quiet }

func needYou(n int) string {
	if n == 1 {
		return "1 needs you"
	}
	return fmt.Sprintf("%d need you", n)
}

// render writes the non-zero counts, such as "? 1  ✓ 2  • 3".
func (c agentCounts) render(base lipgloss.Style, t theme.Theme) string {
	var parts []string
	add := func(n int, marker string, fg color.Color, bold bool) {
		if n > 0 {
			parts = append(parts, base.Foreground(fg).Bold(bold).Render(fmt.Sprintf("%s %d", marker, n)))
		}
	}
	add(c.blocked, blockedMarker, t.Warn, true)
	add(c.failed, failedMarker, t.Error, true)
	add(c.quiet, quietMarker, t.Warn, false)
	add(c.done, doneMarker, t.Success, true)
	add(c.working, workingMarker, t.Accent, false)
	return strings.Join(parts, base.Render("  "))
}

// agentAge is compact, such as "40s", "3m", "2h" or "5d".
func agentAge(since, now time.Time) string {
	if since.IsZero() {
		return ""
	}
	d := max(now.Sub(since), 0)
	if d < time.Minute {
		return justNow
	}
	return took(d)
}

// justNow is the age of what began under a minute ago. Seconds would have every
// list redraw each second, which draws the eye to what matters least.
const justNow = "now"

// took is how long something took, to the second.
func took(d time.Duration) string {
	d = max(d, 0)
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

// agentDoing is what the agent says of its work, or else what it was asked to do,
// marked as such. What it asks or why it failed matters more than either.
func agentDoing(a domain.Agent) string {
	if a.AsksUser() || a.Failed {
		return ""
	}
	if a.About == "" && a.Prompt != "" {
		return "› " + a.Prompt
	}
	return a.About
}

func agentName(w domain.WindowInfo) string {
	if w.Agent.Kind == "" {
		return "agent"
	}
	return w.Agent.Kind
}

// agentAlert is a passing status bar message about an agent that started
// waiting for someone. It goes once that agent has moved on.
type agentAlert struct {
	text   string
	look   agentLook
	on     *view
	pane   domain.PaneID
	status string
}

// agentsChanged raises an alert for each agent that just became blocked,
// failed, quiet or done out of view. The first list is how things already stood, so it
// raises nothing. Desktop notifications are the server's call, since only
// it knows which attached terminal is in front of the user.
func (m *Model) agentsChanged(v *view, list []domain.WindowInfo) {
	prev, known := v.agents, v.agentsKnown
	v.agents, v.agentsKnown = list, true
	if !known || !slices.Contains(m.around(), v) {
		return
	}
	before := make(map[domain.PaneID]domain.Agent, len(prev))
	for _, w := range prev {
		before[w.Pane] = w.Agent
	}
	if a := m.alert; a != nil && a.on == v && !slices.ContainsFunc(list, func(w domain.WindowInfo) bool {
		return w.Pane == a.pane && w.Agent.Status() == a.status
	}) {
		m.alert = nil
	}
	var unseen []domain.WindowInfo
	for _, w := range list {
		if w.Agent.Calls(before[w.Pane]) && !(v == m.view && m.looksAt(w)) {
			unseen = append(unseen, w)
		}
	}
	if len(unseen) == 0 {
		return
	}
	first := sortAgents(on(v, unseen))[0]
	var machine string
	if m.several() {
		machine = m.nameOf(v)
	}
	text := alertText(first.WindowInfo, machine, false)
	if more := len(unseen) - 1; more > 0 {
		text += fmt.Sprintf(" · %d more", more)
	}
	if key := cmp.Or(m.answerKey(v, first.Pane), m.bindingKey("next-agent")); key != "" {
		text += " · " + key
	}
	look, _ := lookOf(first.Agent, m.theme)
	m.alert = &agentAlert{text: text, look: look, on: v, pane: first.Pane, status: first.Agent.Status()}
	m.info = ""
}

func (m Model) notifyDesktop(v *view, w domain.WindowInfo) tea.Cmd {
	if !m.notify {
		return nil
	}
	return tea.Raw(desktopNotification(alertText(w, m.nameOf(m.shownAs(v)), true)))
}

func (m Model) looksAt(w domain.WindowInfo) bool {
	return w.Session == m.snap.Session && w.Window == m.snap.Focused
}

// maxAlertReason leaves room in the status bar for the key that goes there.
const maxAlertReason = 40

// alertText is such as "claude in work:2 needs you". With full set it has all
// that a blocked agent asks, or why one failed, for a notification read away from
// the screen, and names the machine if there is one to name.
func alertText(w domain.WindowInfo, machine string, full bool) string {
	place := w.Target()
	if machine != "" {
		place += " on " + machine
	}
	switch {
	case w.Agent.Call.Reason != domain.CallState:
		return callText(w.Agent.Call, agentName(w)+" in "+place, full)
	case w.Agent.Failed:
		text := fmt.Sprintf("%s in %s failed", agentName(w), place)
		why := w.Agent.Message
		if !full {
			why = ansi.Truncate(why, maxAlertReason, "…")
		}
		if why != "" {
			text += ": " + why
		}
		return text
	case w.Agent.State == domain.AgentQuiet:
		text := fmt.Sprintf("%s in %s went quiet", agentName(w), place)
		if full {
			text += ": it is done, or waiting for an answer"
		}
		return text
	case w.Agent.State != domain.AgentBlocked:
		return fmt.Sprintf("%s in %s is done", agentName(w), place)
	}
	text := fmt.Sprintf("%s in %s needs you", agentName(w), place)
	if full && w.Agent.Message != "" {
		text += ": " + w.Agent.Message
	}
	return text
}

// callText is alertText for what the state of the agent called who does not say.
func callText(c domain.Call, who string, full bool) string {
	job, by := fmt.Sprintf("the job %q", c.Job), " ("+who+")"
	switch {
	case c.Job != "":
	case c.Led:
		job, by = "the job of "+who, ""
	case c.Task != "":
		job = fmt.Sprintf("the task %q", c.Task)
	default:
		job = fmt.Sprintf("the job of %d tasks that you gave", c.Tasks)
	}
	var text string
	switch c.Reason {
	case domain.CallAsks:
		return who + " asks you something"
	case domain.CallJobDone:
		text = job + " is done" + by
	case domain.CallJobHalted:
		text = job + " does not go on" + by
	case domain.CallCheckFailed:
		text = "the check of " + job + " failed" + by
	case domain.CallTaskStuck:
		text = fmt.Sprintf("the task %q is stuck", c.Task) + by
	case domain.CallTaskStopped:
		text = fmt.Sprintf("the task %q stopped", c.Task) + by
	}
	if full && c.Why != "" {
		text += ": " + c.Why
	}
	return text
}

// maxNotification is in runes.
const maxNotification = 200

// desktopNotification uses OSC 9, which iTerm2, Ghostty, kitty and WezTerm
// show and others ignore. Control characters could end the sequence early,
// and the "floe: " prefix stops terminals that read OSC 9 the ConEmu way,
// number first, taking it for one of their commands.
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

// bindingKey is such as "ctrl+b g", or "" when no key runs the binding.
func (m Model) bindingKey(name string) string {
	km := m.keys.Keymap()
	if key := keyOf(km.Bindings, name); key != "" {
		return km.Prefix.String() + " " + key
	}
	return ""
}

func keyOf(bindings []input.Binding, name string) string {
	for _, b := range bindings {
		if b.Name == name && len(b.Keys) > 0 {
			return b.Keys[0].String()
		}
	}
	return ""
}

func (m *Model) openAgentList() tea.Cmd {
	if !m.openOverlay(newAgentList(m)) {
		return nil
	}
	return agentListTick()
}

type agentListTickMsg struct{}

func agentListTick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return agentListTickMsg{} })
}

// agentListTicked stops ticking once the list is closed.
func (m Model) agentListTicked() tea.Cmd {
	if m.agentsOpen() {
		return agentListTick()
	}
	return nil
}

// agentsOpen reports whether what is open shows more of agents than how many
// there are.
func (m Model) agentsOpen() bool {
	switch m.overlay.(type) {
	case *agentList, *jobList, *answerSheet, *zoomedOut:
		return true
	}
	return false
}

// answerKey is the key that opens the answer sheet, or "" unless it opens on this
// agent and it can be answered there.
func (m Model) answerKey(on *view, pane domain.PaneID) string {
	asking := m.asking()
	if len(asking) == 0 || asking[0].paneAt() != (paneAt{on: on, pane: pane}) {
		return ""
	}
	if _, ok := pickable(asking[0].Agent); !ok {
		return ""
	}
	return m.bindingKey("answer")
}
