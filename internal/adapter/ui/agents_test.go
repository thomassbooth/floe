package ui

import (
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

var otherWindow = domain.Rect{X: 55, Y: 5, W: 40, H: 12}

// withOtherWindow adds window 2, in pane 2, beside the focused window 1.
func withOtherWindow(c *client, agent domain.Agent) {
	c.change(func(s *domain.Snapshot) {
		s.Windows = append(s.Windows, domain.WindowView{
			ID: 2, Pane: 2, Title: "claude", Frame: otherWindow, Content: otherWindow.Inset(1), Agent: agent,
		})
	})
}

func (c *client) screen() *lipgloss.Canvas {
	canvas, _ := c.m.paint()
	return canvas
}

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

func fgAt(canvas *lipgloss.Canvas, x, y int) color.Color {
	if cell := canvas.CellAt(x, y); cell != nil {
		return cell.Style.Fg
	}
	return nil
}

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
	failed  = domain.Agent{Kind: "claude", State: domain.AgentIdle, Failed: true, Unseen: true, Message: "API overloaded"}
	working = domain.Agent{Kind: "claude", State: domain.AgentWorking}
	idle    = domain.Agent{Kind: "claude", State: domain.AgentIdle}
)

func TestABlockedWindowStandsOutUntilItHasFocus(t *testing.T) {
	c := newClient(t)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c.m.now = func() time.Time { return now }
	waits := blocked
	waits.Since = now.Add(-3 * time.Minute)
	withOtherWindow(c, waits)
	c.m.agents = []domain.WindowInfo{agentIn(1, "work", 2, 2, waits)}
	scr := c.screen()
	th := c.m.theme
	top, bottom := otherWindow.Y, otherWindow.Bottom()-1

	// Only focus colors a frame, so that it is never in doubt. The title and
	// the note on the border say who is waiting.
	if got := fgAt(scr, otherWindow.X, top+3); got != th.Border {
		t.Errorf("the border of a blocked window without focus is %v, want the plain border %v", got, th.Border)
	}
	x := cellOf(t, scr, top, " ? claude ")
	for _, at := range []int{x + 1, x + 3} {
		if got := fgAt(scr, at, top); got != th.Warn {
			t.Errorf("the marker and name are %v, want the warning color", got)
		}
	}
	if got := row(scr, bottom); !strings.Contains(got, "─ waiting 3m ─") || !strings.Contains(got, " ctrl+b g answer ") {
		t.Errorf("the bottom border should say how long it waits and how to get there: %q", got)
	}

	// With focus, the frame says so as any other does.
	c.change(func(s *domain.Snapshot) {
		s.Windows[0].Focused, s.Windows[1].Focused, s.Focused = false, true, 2
	})
	scr = c.screen()
	if got := fgAt(scr, otherWindow.X, top+3); got != th.Accent {
		t.Errorf("the border of a focused blocked window is %v, want the accent", got)
	}
	if got := fgAt(scr, testWindow.X, testWindow.Y+3); got != th.Border {
		t.Errorf("the other window's border is %v, want the plain border", got)
	}
}

func seen(a domain.Agent) domain.Agent {
	a.Unseen = false
	return a
}

func TestAFailedWindowSaysWhyOnItsBorder(t *testing.T) {
	c := newClient(t)
	withOtherWindow(c, failed)
	scr := c.screen()
	bottom := otherWindow.Bottom() - 1
	x := cellOf(t, scr, bottom, "─ API overloaded ─")
	if got := fgAt(scr, x+2, bottom); got != c.m.theme.Error {
		t.Errorf("the reason is %v, want the error color", got)
	}
	withOtherWindow(c, working)
	if strings.Contains(row(c.screen(), bottom), "overloaded") {
		t.Error("the reason should go with the next turn")
	}
}

func TestTitleMarkersForEachState(t *testing.T) {
	for _, tt := range []struct {
		agent domain.Agent
		title string
	}{
		{blocked, "─ ? claude "},
		{done, "─ ✓ claude "},
		{failed, "─ ✗ claude "},
		{seen(failed), "─ ✗ claude "},
		{working, "─ claude "},
		{idle, "─ claude "},
		{domain.Agent{Kind: "mystery", State: domain.AgentQuiet, Unseen: true}, "─ ~ claude "},
		{domain.Agent{Kind: "mystery", State: domain.AgentQuiet}, "─ claude "},
		{domain.Agent{}, "─ claude "},
	} {
		c := newClient(t)
		withOtherWindow(c, tt.agent)
		if line := row(c.screen(), otherWindow.Y); !strings.Contains(line, tt.title) {
			t.Errorf("%s: title row %q, want %q", tt.agent.Status(), line, tt.title)
		}
	}
}

func TestAQuietAgentIsNotSaidToBeDone(t *testing.T) {
	quiet := agentIn(1, "work", 2, 2, domain.Agent{Kind: "mystery", State: domain.AgentQuiet, Unseen: true})
	if got, want := alertText(quiet, "", true), "mystery in work:2 went quiet: it is done, or waiting for an answer"; got != want {
		t.Errorf("alert %q, want %q", got, want)
	}
	if c := countAgents([]domain.WindowInfo{quiet}, 0); c != (agentCounts{quiet: 1}) {
		t.Errorf("counts %+v", c)
	}
}

func TestTheUserIsToldWhatTheyAreCalledFor(t *testing.T) {
	for want, c := range map[string]domain.Call{
		"codex in work:2 on box asks you something":                               {Reason: domain.CallAsks},
		`the job "csv" is done (codex in work:2 on box)`:                          {Reason: domain.CallJobDone, Job: "csv", Tasks: 2},
		"the job of codex in work:2 on box is done":                               {Reason: domain.CallJobDone, Led: true, Tasks: 1, Task: "api"},
		`the task "api" is done (codex in work:2 on box)`:                         {Reason: domain.CallJobDone, Tasks: 1, Task: "api"},
		"the job of 3 tasks is done (codex in work:2 on box)":                     {Reason: domain.CallJobDone, Tasks: 3},
		`the job "csv" does not go on (codex in work:2 on box)`:                   {Reason: domain.CallJobHalted, Job: "csv", Led: true},
		`the check of the job "csv" failed (codex in work:2 on box): with code 1`: {Reason: domain.CallCheckFailed, Job: "csv", Why: "with code 1"},
		`the task "api" is stuck (codex in work:2 on box): which name?`:           {Reason: domain.CallTaskStuck, Task: "api", Why: "which name?"},
		`the task "api" stopped (codex in work:2 on box): it was interrupted`:     {Reason: domain.CallTaskStopped, Task: "api", Why: "it was interrupted"},
	} {
		w := agentIn(1, "work", 2, 2, domain.Agent{Kind: "codex", State: domain.AgentIdle, Call: c})
		if got := alertText(w, "box", true); got != want {
			t.Errorf("told %q, want %q", got, want)
		}
		if short := alertText(w, "box", false); c.Why != "" && strings.Contains(short, c.Why) {
			t.Errorf("the status bar has %q", short)
		}
	}
}

func TestAHushedAgentKeepsItsMarkAndRaisesNoAlert(t *testing.T) {
	c := newClient(t)
	list := func(a domain.Agent) []domain.WindowInfo {
		a.Kind = "claude"
		return []domain.WindowInfo{agentIn(1, "work", 2, 7, a)}
	}
	c.m.agentsChanged(c.m.view, list(domain.Agent{State: domain.AgentWorking}))
	hushed := list(domain.Agent{State: domain.AgentIdle, Unseen: true, Hushed: true})
	if c.m.agentsChanged(c.m.view, hushed); c.m.alert != nil {
		t.Errorf("it raised %+v", c.m.alert)
	}
	if got := countAgents(hushed, 0); got != (agentCounts{done: 1}) {
		t.Errorf("counts %+v", got)
	}
}

func TestANarrowWindowKeepsItsMarker(t *testing.T) {
	c := newClient(t)
	withOtherWindow(c, blocked)
	c.change(func(s *domain.Snapshot) {
		s.Windows[1].Name = "a window with a very long name indeed"
		s.Windows[1].Frame.W = 20
	})
	line := string([]rune(row(c.screen(), otherWindow.Y))[otherWindow.X : otherWindow.X+20])
	if !strings.Contains(line, "─ ? a w") || !strings.Contains(line, "…") {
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
		{"failed beats the bell", failed, true, true, failedMarker},
		{"the bell beats a failure someone saw", seen(failed), true, false, bellMarker},
		{"the bell beats done", done, true, false, bellMarker},
		{"done beats busy", done, false, true, doneMarker},
		{"working", working, false, false, workingMarker},
		{"busy", domain.Agent{}, false, true, busyMarker},
		{"idle is quiet", idle, false, false, ""},
	} {
		c := newClient(t)
		withOtherWindow(c, tt.agent)
		c.change(func(s *domain.Snapshot) { s.Windows[1].Bell, s.Windows[1].Busy = tt.bell, tt.busy })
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
		agentIn(1, "work", 5, 7, failed),
		agentIn(1, "work", 6, 8, seen(failed)),
	}
	if s := bar(); !strings.Contains(s, "  3 need you   claude  Allow rm -rf build?   ctrl+b a answer    arrange ") {
		t.Fatalf("status bar %q, want who needs the user before the toggle", s)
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
	c.send(tea.WindowSizeMsg{Width: 40, Height: 30})
	c.change(func(s *domain.Snapshot) {
		s.Area.W = 40
		for i := 2; i <= 8; i++ {
			s.Windows = append(s.Windows, domain.WindowView{ID: domain.WindowID(i), Pane: domain.PaneID(i), Title: "a long title"})
		}
	})
	c.m.agents = []domain.WindowInfo{agentIn(1, "work", 2, 2, blocked)}
	line, spots := c.m.statusBar(c.m.width)
	text := ansi.Strip(line)
	if !strings.HasSuffix(text, "… 1 needs you ") || lipgloss.Width(line) != c.m.width {
		t.Fatalf("the tabs should give way to the count, without the rest cut short: %q", text)
	}
	if spots.toggle != (span{}) {
		t.Fatal("a toggle that is not drawn cannot be clicked")
	}

	// Arrange mode keeps its badge, which is also its way out.
	c.m.keys.ToggleArrange()
	if text := ansi.Strip(func() string { l, _ := c.m.statusBar(c.m.width); return l }()); !strings.Contains(text, "1 needs you    ARRANGE") {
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
	c.send(tea.WindowSizeMsg{Width: 80, Height: 40}) // no room for a preview
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c.m.now = func() time.Time { return now }
	at := func(a domain.Agent, ago time.Duration) domain.Agent { a.Since = now.Add(-ago); return a }
	c.m.agents = []domain.WindowInfo{
		agentIn(1, "work", 1, 1, at(idle, time.Hour)),
		agentIn(1, "work", 2, 2, at(working, 40*time.Second)),
		agentIn(2, "play", 1, 5, at(done, 3*time.Minute)),
		agentIn(2, "play", 2, 6, at(blocked, 2*time.Hour)),
		agentIn(2, "play", 3, 7, at(failed, time.Minute)),
		agentIn(2, "play", 4, 8, at(seen(failed), time.Minute)),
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
	if got := strings.Join(order, " "); got != "play:2 play:3 play:1 work:2 play:4 work:1" {
		t.Fatalf("order %q, want blocked, failed, done, working, failed but seen, idle", got)
	}
	text := ansi.Strip(strings.Join(v.lines, "\n"))
	for _, want := range []string{"Agents  6", "? claude ", "play:2", "Allow rm -rf build?", "✗ claude ", "API overloaded", "✓ codex ", "3m", "now", "○ claude ", "1h", "2h"} {
		if !strings.Contains(text, want) {
			t.Errorf("the list should show %q:\n%s", want, text)
		}
	}

	c.key(tea.Key{Code: 'j'})
	c.key(tea.Key{Code: tea.KeyDown})
	c.key(tea.Key{Code: tea.KeyDown})
	c.key(tea.Key{Code: tea.KeyUp})
	c.key(tea.Key{Code: tea.KeyEnter})
	if c.m.overlay != nil {
		t.Fatal("enter should close the list")
	}
	want := domain.ShowWindow{Session: 2, Window: 1}
	if got := sent[domain.ShowWindow](c.backend); len(got) != 1 || got[0] != want {
		t.Fatalf("enter on the third agent sent %v, want %v", got, want)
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
	c.send(tea.WindowSizeMsg{Width: 100, Height: 14})
	c.change(func(s *domain.Snapshot) { s.Area.H = 13 })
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
	if text := ansi.Strip(strings.Join(v.lines, "\n")); !strings.Contains(text, " more   ") {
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
	if !strings.Contains(play, "1 window   ? 1  • 1") {
		t.Fatalf("the session's row should count its agents: %q", play)
	}
}

// raws returns what cmd writes to the terminal directly.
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
	first := []domain.WindowInfo{agentIn(1, "work", 2, 2, working)}
	if c.m.agentsChanged(c.m.view, first); c.m.alert != nil {
		t.Fatal("the agents there when the client connects raise nothing")
	}

	c.m.agentsChanged(c.m.view, []domain.WindowInfo{agentIn(1, "work", 2, 2, blocked)})
	if c.m.alert == nil || c.m.alert.text != "claude in work:2 needs you · ctrl+b g" {
		t.Fatalf("alert %+v", c.m.alert)
	}

	// Still blocked, with another question: nothing new.
	c.m.alert = nil
	c.m.agentsChanged(c.m.view, []domain.WindowInfo{agentIn(1, "work", 2, 2, domain.Agent{Kind: "claude", State: domain.AgentBlocked, Message: "And this?"})})
	if c.m.alert != nil {
		t.Fatal("an agent that stays blocked raises nothing more")
	}

	c.m.agentsChanged(c.m.view, []domain.WindowInfo{agentIn(1, "work", 2, 2, done)})
	if c.m.alert == nil {
		t.Fatal("done should raise an alert")
	}
	if line, _ := c.m.statusBar(c.m.width); !strings.Contains(ansi.Strip(line), "✓ codex in work:2 is done") {
		t.Fatalf("the status bar should show the alert: %q", ansi.Strip(line))
	}
	c.key(tea.Key{Code: 'x', Text: "x"})
	if c.m.alert != nil {
		t.Fatal("a key should clear the alert")
	}
}

func TestAnAlertOfAFailureSaysWhyAndKeepsItsKey(t *testing.T) {
	c := newClient(t)
	long := failed
	long.Message = strings.Repeat("overloaded ", 10)
	for _, tt := range []struct {
		agent domain.Agent
		want  string
	}{
		{failed, "claude in work:2 failed: API overloaded · ctrl+b g"},
		{long, "claude in work:2 failed: " + long.Message[:39] + "… · ctrl+b g"},
		{domain.Agent{Kind: "claude", State: domain.AgentIdle, Failed: true, Unseen: true}, "claude in work:2 failed · ctrl+b g"},
	} {
		c.m.agentsChanged(c.m.view, []domain.WindowInfo{agentIn(1, "work", 2, 2, working)})
		c.m.agentsChanged(c.m.view, []domain.WindowInfo{agentIn(1, "work", 2, 2, tt.agent)})
		if c.m.alert == nil || c.m.alert.text != tt.want {
			t.Errorf("alert %+v, want %q", c.m.alert, tt.want)
		}
	}
	if got := alertText(agentIn(1, "work", 2, 2, long), "", true); !strings.HasSuffix(got, long.Message) {
		t.Errorf("the desktop hears it in full: %q", got)
	}
}

func TestAnAlertGoesOnceItsAgentMovesOn(t *testing.T) {
	c := newClient(t)
	other := func(state domain.AgentState) []domain.WindowInfo {
		return []domain.WindowInfo{agentIn(1, "work", 2, 7, domain.Agent{Kind: "claude", State: state})}
	}
	c.m.agentsChanged(c.m.view, other(domain.AgentWorking))
	c.m.agentsChanged(c.m.view, other(domain.AgentBlocked))
	c.m.agentsChanged(c.m.view, other(domain.AgentBlocked))
	if c.m.alert == nil {
		t.Fatal("it still waits")
	}
	if c.m.agentsChanged(c.m.view, other(domain.AgentWorking)); c.m.alert != nil {
		t.Fatalf("it was answered: %+v", c.m.alert)
	}
	c.m.agentsChanged(c.m.view, other(domain.AgentBlocked))
	if c.m.agentsChanged(c.m.view, nil); c.m.alert != nil {
		t.Fatalf("it is gone: %+v", c.m.alert)
	}
}

func TestNoAlertForTheWindowOnScreen(t *testing.T) {
	c := newClient(t)
	c.m.agentsKnown = true
	c.m.agentsChanged(c.m.view, []domain.WindowInfo{agentIn(1, "work", 1, 1, working)})
	if c.m.agentsChanged(c.m.view, []domain.WindowInfo{agentIn(1, "work", 1, 1, blocked)}); c.m.alert != nil {
		t.Fatalf("the focused window's agent is in view: %+v", c.m.alert)
	}

	// The same window in another session is not on screen.
	c.m.agentsChanged(c.m.view, nil)
	if c.m.agentsChanged(c.m.view, []domain.WindowInfo{agentIn(2, "play", 1, 9, blocked)}); c.m.alert == nil {
		t.Fatal("an agent in another session should raise an alert")
	}
}

func TestTheServerHearsWhenTheTerminalGoesToTheBackground(t *testing.T) {
	c := newClient(t)
	c.send(tea.BlurMsg{})
	c.send(tea.FocusMsg{})
	want := []domain.Command{domain.TerminalFocus{Focused: false}, domain.TerminalFocus{Focused: true}}
	if !slices.Equal(c.backend.applied, want) {
		t.Fatalf("sent %v, want %v", c.backend.applied, want)
	}
}

func TestTheDesktopHearsWhatTheServerAsks(t *testing.T) {
	c := newClient(t)
	c.m.notify = true
	out := raws(c.m.notifyDesktop(c.m.view, agentIn(1, "work", 2, 2, blocked)))
	if want := "\x1b]9;floe: claude in work:2 needs you: Allow rm -rf build?\a"; len(out) != 1 || out[0] != want {
		t.Fatalf("notifications %q, want %q", out, want)
	}
	if out := raws(c.m.notifyDesktop(c.m.view, agentIn(1, "work", 2, 2, done))); len(out) != 1 || !strings.Contains(out[0], "codex in work:2 is done") {
		t.Fatalf("done should notify, got %q", out)
	}
}

func TestNotifyOffKeepsTheAlertButNotTheNotification(t *testing.T) {
	c := newClient(t)
	c.m.agentsKnown = true
	if out := raws(c.m.notifyDesktop(c.m.view, agentIn(1, "work", 2, 2, blocked))); len(out) > 0 {
		t.Fatalf("notify is off, yet %q", out)
	}
	c.m.agentsChanged(c.m.view, []domain.WindowInfo{agentIn(1, "work", 2, 2, blocked), agentIn(1, "work", 3, 3, done)})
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
		{0, "now"}, {59 * time.Second, "now"}, {time.Minute, "1m"}, {59 * time.Minute, "59m"},
		{2 * time.Hour, "2h"}, {49 * time.Hour, "2d"}, {-time.Second, "now"},
	} {
		if got := agentAge(now.Add(-tt.ago), now); got != tt.want {
			t.Errorf("%v ago: %q, want %q", tt.ago, got, tt.want)
		}
	}
	if agentAge(time.Time{}, now) != "" {
		t.Error("no time, no age")
	}
}
