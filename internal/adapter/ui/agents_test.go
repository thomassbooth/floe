package ui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// otherWindow sits beside testWindow without focus.
var otherWindow = domain.Rect{X: 55, Y: 5, W: 40, H: 12}

// withOtherWindow adds window 2, in pane 2, beside the focused window 1,
// with agent in it.
func withOtherWindow(c *client, agent domain.Agent) {
	c.m.snap.Windows = append(c.m.snap.Windows, domain.WindowView{
		ID: 2, Pane: 2, Title: "claude", Frame: otherWindow, Content: otherWindow.Inset(1), Agent: agent,
	})
}

// screen paints the client's screen into cells.
func (c *client) screen() *lipgloss.Canvas {
	canvas, _ := c.m.paint()
	return canvas
}

// row returns the text of screen row y.
func row(canvas *lipgloss.Canvas, y int) string {
	var b strings.Builder
	for x := 0; x < canvas.Width(); {
		cell := canvas.CellAt(x, y)
		if cell == nil || cell.Content == "" {
			b.WriteByte(' ')
			x++
			continue
		}
		b.WriteString(cell.Content)
		x += max(cell.Width, 1)
	}
	return b.String()
}

// fgAt returns the color of the text at x, y.
func fgAt(canvas *lipgloss.Canvas, x, y int) color.Color {
	if cell := canvas.CellAt(x, y); cell != nil {
		return cell.Style.Fg
	}
	return nil
}

// cellOf finds text on row y and returns the column it starts at.
func cellOf(t *testing.T, canvas *lipgloss.Canvas, y int, text string) int {
	t.Helper()
	line := row(canvas, y)
	i := strings.Index(line, text)
	if i < 0 {
		t.Fatalf("%q is not on row %d: %q", text, y, line)
	}
	return len([]rune(line[:i]))
}

func agentIn(session domain.SessionID, name string, window domain.WindowID, pane domain.PaneID, a domain.Agent) domain.WindowInfo {
	return domain.WindowInfo{Session: session, SessionName: name, Window: window, Pane: pane, Label: a.Kind, Agent: a}
}

var (
	blocked = domain.Agent{Kind: "claude", State: domain.AgentBlocked, Message: "Allow rm -rf build?"}
	done    = domain.Agent{Kind: "codex", State: domain.AgentIdle, Unseen: true}
	working = domain.Agent{Kind: "claude", State: domain.AgentWorking}
	idle    = domain.Agent{Kind: "claude", State: domain.AgentIdle}
)

func TestABlockedWindowStandsOutUntilItHasFocus(t *testing.T) {
	c := newClient(t)
	withOtherWindow(c, blocked)
	scr := c.screen()
	th := c.m.theme
	top, bottom := otherWindow.Y, otherWindow.Bottom()-1

	if got := fgAt(scr, otherWindow.X, top+3); got != th.Warn {
		t.Errorf("the border of a blocked window without focus is %v, want the warning color %v", got, th.Warn)
	}
	x := cellOf(t, scr, top, " 2 claude ? ")
	if got := fgAt(scr, x+len(" 2 claude "), top); got != th.Warn {
		t.Errorf("the marker is %v, want the warning color", got)
	}
	if !strings.Contains(row(scr, bottom), "─ Allow rm -rf build? ─") {
		t.Errorf("the question should be on the bottom border: %q", row(scr, bottom))
	}

	// With focus, the frame says so as any other does.
	c.m.snap.Windows[0].Focused, c.m.snap.Windows[1].Focused = false, true
	scr = c.screen()
	if got := fgAt(scr, otherWindow.X, top+3); got != th.Accent {
		t.Errorf("the border of a focused blocked window is %v, want the accent", got)
	}
	if got := fgAt(scr, testWindow.X, testWindow.Y+3); got != th.Border {
		t.Errorf("the other window's border is %v, want the plain border", got)
	}
}

func TestTitleMarkersForEachState(t *testing.T) {
	for _, tt := range []struct {
		agent domain.Agent
		title string
	}{
		{blocked, " 2 claude ? "},
		{done, " 2 claude ✓ "},
		{working, " 2 claude • "},
		{idle, " 2 claude ─"},
		{domain.Agent{}, " 2 claude ─"},
	} {
		c := newClient(t)
		withOtherWindow(c, tt.agent)
		if line := row(c.screen(), otherWindow.Y); !strings.Contains(line, tt.title) {
			t.Errorf("%s: title row %q, want %q", tt.agent.Status(), line, tt.title)
		}
	}
}

func TestANarrowWindowKeepsItsMarker(t *testing.T) {
	c := newClient(t)
	withOtherWindow(c, blocked)
	c.m.snap.Windows[1].Name = "a window with a very long name indeed"
	c.m.snap.Windows[1].Frame.W = 20
	line := string([]rune(row(c.screen(), otherWindow.Y))[otherWindow.X : otherWindow.X+20])
	if !strings.Contains(line, "… ? ") {
		t.Errorf("the name should give way to the marker: %q", line)
	}
}

func TestTabMarkersPutTheMostUrgentFirst(t *testing.T) {
	for _, tt := range []struct {
		name       string
		agent      domain.Agent
		bell, busy bool
		want       string
	}{
		{"blocked beats the bell", blocked, true, true, blockedMarker},
		{"the bell beats done", done, true, false, bellMarker},
		{"done beats busy", done, false, true, doneMarker},
		{"working", working, false, false, workingMarker},
		{"busy", domain.Agent{}, false, true, busyMarker},
		{"idle is quiet", idle, false, false, ""},
	} {
		c := newClient(t)
		withOtherWindow(c, tt.agent)
		c.m.snap.Windows[1].Bell, c.m.snap.Windows[1].Busy = tt.bell, tt.busy
		if got := c.m.statusTabs()[1].marker.marker; got != tt.want {
			t.Errorf("%s: marker %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestStatusBarCountsAgentsInEverySession(t *testing.T) {
	c := newClient(t)
	bar := func() string { line, _ := c.m.statusBar(c.m.width); return ansi.Strip(line) }
	if s := bar(); strings.Contains(s, "?") || strings.Contains(s, "✓") {
		t.Fatalf("no agents, no counts: %q", s)
	}
	c.m.agents = []domain.WindowInfo{
		agentIn(1, "work", 1, 1, blocked),
		agentIn(2, "play", 1, 5, blocked),
		agentIn(2, "play", 2, 6, done),
		agentIn(1, "work", 3, 3, working),
		agentIn(1, "work", 4, 4, idle),
	}
	if s := bar(); !strings.Contains(s, "?2 ✓1 •1   arrange ") {
		t.Fatalf("status bar %q, want the counts before the toggle", s)
	}

	// A click on the counts lists the agents, and the tabs still work.
	_, spots := c.m.statusBar(c.m.width)
	c.press(spots.agents.x0, c.m.statusBarRow(), 0)
	if _, ok := c.m.overlay.(*agentList); !ok {
		t.Fatalf("a click on the counts should list the agents, overlay is %T", c.m.overlay)
	}
	c.key(tea.Key{Code: tea.KeyEscape})
	c.press(c.m.statusTabs()[0].x0, c.m.statusBarRow(), 0)
	if got := sent[domain.FocusWindow](c.backend); len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("a click on a tab should focus its window, sent %v", c.backend.applied)
	}
}

func TestTheAgentCountOutranksTabsThatDoNotFit(t *testing.T) {
	c := newClient(t)
	c.m.width = 40
	for i := 2; i <= 8; i++ {
		c.m.snap.Windows = append(c.m.snap.Windows, domain.WindowView{ID: domain.WindowID(i), Pane: domain.PaneID(i), Title: "a long title"})
	}
	c.m.agents = []domain.WindowInfo{agentIn(1, "work", 2, 2, blocked)}
	line, spots := c.m.statusBar(c.m.width)
	text := ansi.Strip(line)
	if !strings.HasSuffix(text, "… ?1 ") || lipgloss.Width(line) != c.m.width {
		t.Fatalf("the tabs should give way to the count, without the rest cut short: %q", text)
	}
	if spots.toggle != (span{}) {
		t.Fatal("a toggle that is not drawn cannot be clicked")
	}

	// Arrange mode keeps its badge, which is also its way out.
	c.m.keys.ToggleArrange()
	if text := ansi.Strip(func() string { l, _ := c.m.statusBar(c.m.width); return l }()); !strings.Contains(text, "?1   ARRANGE") {
		t.Fatalf("arrange mode should keep its badge: %q", text)
	}
	c.m.keys.ToggleArrange()

	// A message takes room from the tabs too.
	c.m.notice = "no agent is waiting for you"
	if text := ansi.Strip(func() string { l, _ := c.m.statusBar(c.m.width); return l }()); !strings.Contains(text, "✗ no agent is wait") {
		t.Fatalf("the notice should show: %q", text)
	}
}

func TestNextAgentKey(t *testing.T) {
	c := newClient(t)
	c.prefix('g')
	if got := sent[domain.FocusAgent](c.backend); len(got) != 1 {
		t.Fatalf("prefix g should ask for the next agent, sent %v", c.backend.applied)
	}
}

func TestAgentListShowsTheMostUrgentFirstAndSwitches(t *testing.T) {
	c := newClient(t)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c.m.now = func() time.Time { return now }
	at := func(a domain.Agent, ago time.Duration) domain.Agent { a.Since = now.Add(-ago); return a }
	c.m.agents = []domain.WindowInfo{
		agentIn(1, "work", 1, 1, at(idle, time.Hour)),
		agentIn(1, "work", 2, 2, at(working, 40*time.Second)),
		agentIn(2, "play", 1, 5, at(done, 3*time.Minute)),
		agentIn(2, "play", 2, 6, at(blocked, 2*time.Hour)),
	}
	c.prefix('w')
	o, ok := c.m.overlay.(*agentList)
	if !ok {
		t.Fatalf("prefix w should list the agents, overlay is %T", c.m.overlay)
	}
	v := o.layout(c.m)
	var order []string
	for _, w := range v.items {
		order = append(order, w.Target())
	}
	if got := strings.Join(order, " "); got != "play:2 play:1 work:2 work:1" {
		t.Fatalf("order %q, want blocked, done, working, idle", got)
	}
	text := ansi.Strip(strings.Join(v.lines, "\n"))
	for _, want := range []string{"Agents · 4", "? blocked  play:2", "Allow rm -rf build?", "✓ done     play:1", "codex", "3m", "40s", "○ idle", "1h", "2h"} {
		if !strings.Contains(text, want) {
			t.Errorf("the list should show %q:\n%s", want, text)
		}
	}

	c.key(tea.Key{Code: 'j'})
	c.key(tea.Key{Code: tea.KeyDown})
	c.key(tea.Key{Code: tea.KeyUp})
	c.key(tea.Key{Code: tea.KeyEnter})
	if c.m.overlay != nil {
		t.Fatal("enter should close the list")
	}
	want := domain.ShowWindow{Session: 2, Window: 1}
	if got := sent[domain.ShowWindow](c.backend); len(got) != 1 || got[0] != want {
		t.Fatalf("enter on the second agent sent %v, want %v", got, want)
	}
}

func TestAClickOnAnAgentShowsIt(t *testing.T) {
	c := newClient(t)
	c.m.agents = []domain.WindowInfo{agentIn(1, "work", 1, 1, working), agentIn(2, "play", 3, 7, blocked)}
	c.m.runAction(input.ActionAgents)
	v := c.m.overlay.(*agentList).layout(c.m)
	for y, i := range v.rows {
		if v.items[i].Pane != 1 {
			continue
		}
		c.press(v.box.X+5, y, 0)
		break
	}
	want := domain.ShowWindow{Session: 1, Window: 1}
	if got := sent[domain.ShowWindow](c.backend); len(got) != 1 || got[0] != want || c.m.overlay != nil {
		t.Fatalf("a click on an agent sent %v, want %v and the list closed", got, want)
	}

	c.m.runAction(input.ActionAgents)
	c.press(0, 0, 0)
	if c.m.overlay != nil || len(sent[domain.ShowWindow](c.backend)) != 1 {
		t.Fatal("a click outside the list should only close it")
	}
}

func TestAgentListWhenThereAreNone(t *testing.T) {
	c := newClient(t)
	c.m.runAction(input.ActionAgents)
	if text := ansi.Strip(strings.Join(c.m.overlay.(*agentList).layout(c.m).lines, "\n")); !strings.Contains(text, agentListEmpty) {
		t.Fatalf("the empty list should say so:\n%s", text)
	}
	c.key(tea.Key{Code: tea.KeyEnter})
	if len(sent[domain.ShowWindow](c.backend)) != 0 {
		t.Fatal("enter on an empty list shows nothing")
	}
	c.key(tea.Key{Code: 'q'})
	if c.m.overlay != nil {
		t.Fatal("q should close the list")
	}
}

func TestALongAgentListKeepsThePickInView(t *testing.T) {
	c := newClient(t)
	c.m.height, c.m.snap.Area.H = 14, 13
	for i := range 20 {
		c.m.agents = append(c.m.agents, agentIn(1, "work", domain.WindowID(i+1), domain.PaneID(i+1), working))
	}
	c.m.runAction(input.ActionAgents)
	o := c.m.overlay.(*agentList)
	for range 15 {
		c.key(tea.Key{Code: 'j'})
	}
	v := o.layout(c.m)
	if v.box.H > c.m.snap.Area.H {
		t.Fatalf("the list is %d rows high, more than the %d there are", v.box.H, c.m.snap.Area.H)
	}
	picked := false
	for _, i := range v.rows {
		picked = picked || v.items[i].Pane == 16
	}
	if !picked {
		t.Fatal("the agent picked should be in view")
	}
	if text := ansi.Strip(strings.Join(v.lines, "\n")); !strings.Contains(text, "more · ") {
		t.Fatalf("the list should say how many it leaves out:\n%s", text)
	}
}

func TestSwitcherCountsEachSessionsAgents(t *testing.T) {
	c := newClient(t)
	c.m.sessions = domain.SessionsChanged{Current: 1, Sessions: []domain.SessionInfo{
		{ID: 1, Name: "work", Windows: 2}, {ID: 2, Name: "play", Windows: 1},
	}}
	c.m.agents = []domain.WindowInfo{agentIn(2, "play", 1, 5, blocked), agentIn(2, "play", 2, 6, working)}
	c.m.runAction(input.ActionSessionSwitcher)
	scr := c.screen()
	var play string
	for y := range c.m.height {
		if strings.Contains(row(scr, y), " play ") {
			play = row(scr, y)
		}
	}
	if !strings.Contains(play, "1 window   ?1 •1") {
		t.Fatalf("the session's row should count its agents: %q", play)
	}
}

// raws runs cmd and returns what it writes to the terminal directly.
func raws(cmd tea.Cmd) []string {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case tea.RawMsg:
		return []string{msg.Msg.(string)}
	case tea.BatchMsg:
		var out []string
		for _, c := range msg {
			out = append(out, raws(c)...)
		}
		return out
	}
	return nil
}

func TestAnAgentThatStartsWaitingAlertsOnce(t *testing.T) {
	c := newClient(t)
	c.m.notify = true
	first := []domain.WindowInfo{agentIn(1, "work", 2, 2, working)}
	if out := raws(c.m.agentsChanged(first)); len(out) > 0 || c.m.alert != nil {
		t.Fatal("the agents there when the client connects raise nothing")
	}
	c.m.agentsKnown = true

	waiting := []domain.WindowInfo{agentIn(1, "work", 2, 2, blocked)}
	out := raws(c.m.agentsChanged(waiting))
	if want := "\x1b]9;floe: claude in work:2 needs you: Allow rm -rf build?\a"; len(out) != 1 || out[0] != want {
		t.Fatalf("notifications %q, want %q", out, want)
	}
	if c.m.alert == nil || c.m.alert.text != "claude in work:2 needs you · ctrl+b g" {
		t.Fatalf("alert %+v", c.m.alert)
	}

	// Still blocked, with another question: nothing new.
	c.m.alert = nil
	again := []domain.WindowInfo{agentIn(1, "work", 2, 2, domain.Agent{Kind: "claude", State: domain.AgentBlocked, Message: "And this?"})}
	if out := raws(c.m.agentsChanged(again)); len(out) > 0 || c.m.alert != nil {
		t.Fatal("an agent that stays blocked raises nothing more")
	}

	finished := []domain.WindowInfo{agentIn(1, "work", 2, 2, done)}
	out = raws(c.m.agentsChanged(finished))
	if len(out) != 1 || !strings.Contains(out[0], "codex in work:2 is done") || c.m.alert == nil {
		t.Fatalf("done should notify, got %q and alert %+v", out, c.m.alert)
	}
	if line, _ := c.m.statusBar(c.m.width); !strings.Contains(ansi.Strip(line), "✓ codex in work:2 is done") {
		t.Fatalf("the status bar should show the alert: %q", ansi.Strip(line))
	}
	c.key(tea.Key{Code: 'x', Text: "x"})
	if c.m.alert != nil {
		t.Fatal("a key should clear the alert")
	}
}

func TestNoAlertForTheWindowOnScreen(t *testing.T) {
	c := newClient(t)
	c.m.notify, c.m.agentsKnown = true, true
	c.m.agentsChanged([]domain.WindowInfo{agentIn(1, "work", 1, 1, working)})
	if out := raws(c.m.agentsChanged([]domain.WindowInfo{agentIn(1, "work", 1, 1, blocked)})); len(out) > 0 || c.m.alert != nil {
		t.Fatalf("the focused window's agent is in view: got %q, %+v", out, c.m.alert)
	}

	// Unless the terminal is in the background: then the desktop hears.
	c.send(tea.BlurMsg{})
	c.m.agentsChanged([]domain.WindowInfo{agentIn(1, "work", 1, 1, working)})
	if out := raws(c.m.agentsChanged([]domain.WindowInfo{agentIn(1, "work", 1, 1, blocked)})); len(out) != 1 || c.m.alert != nil {
		t.Fatalf("with the terminal in the background: got %q, %+v", out, c.m.alert)
	}
	c.send(tea.FocusMsg{})
	if c.m.blurred {
		t.Fatal("focus should come back")
	}

	// The same window in another session is not on screen.
	c.m.agentsChanged(nil)
	if out := raws(c.m.agentsChanged([]domain.WindowInfo{agentIn(2, "play", 1, 9, blocked)})); len(out) != 1 || c.m.alert == nil {
		t.Fatalf("an agent in another session: got %q, %+v", out, c.m.alert)
	}
}

func TestNotifyOffKeepsTheAlertButNotTheNotification(t *testing.T) {
	c := newClient(t)
	c.m.agentsKnown = true
	if out := raws(c.m.agentsChanged([]domain.WindowInfo{agentIn(1, "work", 2, 2, blocked), agentIn(1, "work", 3, 3, done)})); len(out) > 0 {
		t.Fatalf("notify is off, yet %q", out)
	}
	if c.m.alert == nil || c.m.alert.text != "claude in work:2 needs you · 1 more · ctrl+b g" {
		t.Fatalf("alert %+v", c.m.alert)
	}
}

func TestDesktopNotificationCannotBreakOut(t *testing.T) {
	got := desktopNotification("a\x1b]0;evil\x07b\u009cc\nd\xff")
	if want := "\x1b]9;floe: a]0;evilbcd\uFFFD\a"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if long := desktopNotification(strings.Repeat("x", 500)); len([]rune(long)) > maxNotification+5 {
		t.Fatalf("a long notification should be cut, got %d runes", len([]rune(long)))
	}
}

func TestAgentAge(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		ago  time.Duration
		want string
	}{
		{0, "0s"}, {59 * time.Second, "59s"}, {time.Minute, "1m"}, {59 * time.Minute, "59m"},
		{2 * time.Hour, "2h"}, {49 * time.Hour, "2d"}, {-time.Second, "0s"},
	} {
		if got := agentAge(now.Add(-tt.ago), now); got != tt.want {
			t.Errorf("%v ago: %q, want %q", tt.ago, got, tt.want)
		}
	}
	if agentAge(time.Time{}, now) != "" {
		t.Error("no time, no age")
	}
}
