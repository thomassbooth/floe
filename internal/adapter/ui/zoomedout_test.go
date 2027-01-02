package ui

import (
	"fmt"
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

func named(name string, w domain.WindowInfo) domain.WindowInfo {
	w.Label = heard.Outside(name)
	return w
}

// zoomFleet has this machine with two sessions, workbox with one whose names are
// long, and buildbox without a connection.
func zoomFleet(t *testing.T, w, h int) (*fleet, *fakeBackend) {
	t.Helper()
	f := sized(t, w, h, "workbox", "buildbox")
	fix := ago(working, 8*time.Minute)
	fix.Branch, fix.About = heard.Outside("fix/scroll"), heard.Outside("Keeping the scroll position when a window is resized")
	fix.Subagents = []domain.Subagent{
		{ID: "a", Description: heard.Outside("find the reset"), State: domain.AgentWorking, Since: sidebarNow.Add(-2 * time.Minute)},
		{ID: "b", Description: heard.Outside("check other panes"), State: domain.AgentBlocked, Message: heard.Outside("Allow go test ./...?"), Since: sidebarNow.Add(-time.Minute)},
		{ID: "c", Description: heard.Outside("read the docs"), State: domain.AgentIdle, Failed: true, Message: heard.Outside("Out of tokens")},
		{ID: "d", Description: heard.Outside("list the callers"), State: domain.AgentIdle, Since: sidebarNow.Add(-10 * time.Second)},
	}
	asks := ago(blocked, 22*time.Minute)
	asks.Branch, asks.About = heard.Outside("ui/sidebar-ages"), heard.Outside("Hidden behind the question")
	asks.Question = heard.Outside(&domain.Question{ID: "q", Kind: domain.QuestionPermission, Items: []domain.QuestionItem{{
		Header: "Bash command", Text: "make bench BASE=origin/main\nCompare the speed with main",
		Options: []domain.QuestionOption{{Label: "Yes"}, {Label: "No"}},
	}}})
	rest := ago(idle, 3*time.Hour)
	rest.Dir, rest.About = heard.Outside("notes"), heard.Outside("Sorting the notes")

	s := session("floe", "claude")
	s.Windows[0].Name, s.Windows[0].Agent = "fix scroll", fix
	second := s.Windows[0]
	second.ID, second.Pane, second.Name, second.Focused, second.Agent = 2, 2, "sidebar ages", false, asks
	s.Windows = append([]domain.WindowView{second}, s.Windows...)
	f.show(s)
	f.from(f.backend, sessionsNamed("floe", "home"))
	f.from(f.backend, domain.AgentsChanged{Agents: []domain.WindowInfo{
		named("fix scroll", agentIn(1, "floe", 1, 1, fix)),
		named("sidebar ages", agentIn(1, "floe", 2, 2, asks)),
		named("notes", agentIn(2, "home", 3, 3, rest)),
	}})

	limits := ago(blocked, 3*time.Minute)
	limits.Message = heard.Outside("Which limit should come first when a caller is over both of them, the one per key or the one per address, and should the answer say which of the two it was?")
	limits.Branch = heard.Outside("api/rate-limits-for-callers-without-a-key-of-their-own")
	down := ago(failed, 5*time.Minute)
	down.Message, down.Branch = heard.Outside("API error 529, overloaded."), heard.Outside("fix/checkout")
	b := f.connect("workbox")
	f.from(b, sessionsNamed("api"))
	f.from(b, domain.AgentsChanged{Agents: []domain.WindowInfo{
		named("rate limits for callers without a key of their own", agentIn(1, "api", 1, 1, limits)),
		named("checkout", agentIn(1, "api", 2, 2, down)),
		named("hero copy", agentIn(1, "api", 3, 3, ago(done, 12*time.Minute))),
	}})
	f.set("buildbox", MachineAway, nil)
	f.settleArea()
	return f, b
}

// zoomCrowd has n agents, ten to a session, of which every seventh asks something.
func zoomCrowd(t *testing.T, w, h, n int) *client {
	t.Helper()
	c := newClient(t)
	c.m.now = func() time.Time { return sidebarNow }
	c.send(tea.WindowSizeMsg{Width: w, Height: h})
	for i := range n {
		a := ago(working, time.Duration(i)*time.Minute)
		if i%7 == 6 {
			a = ago(blocked, time.Duration(i)*time.Minute)
		}
		a.Branch = heard.Outside(fmt.Sprintf("feature/%d", i))
		if i%2 == 0 {
			a.About = heard.Outside("Working through a list of things that is far too long to say on one line of a narrow terminal")
		}
		if i%5 == 0 {
			a.Subagents = []domain.Subagent{{Description: heard.Outside("look around"), State: domain.AgentWorking, Since: sidebarNow}, {Description: heard.Outside("write it down"), State: domain.AgentIdle}}
		}
		s := i/10 + 2
		c.m.agents = append(c.m.agents, named(fmt.Sprintf("agent-%02d", i), agentIn(domain.SessionID(s), fmt.Sprint("session-", s), domain.WindowID(i+1), domain.PaneID(i+10), a)))
	}
	c.m.agentsKnown = true
	return c
}

func (c *client) zoomOut() *zoomedOut {
	c.t.Helper()
	c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
	c.key(tea.Key{Code: 'o', Text: "o"})
	o, ok := c.m.overlay.(*zoomedOut)
	if !ok {
		c.t.Fatalf("ctrl+b o opened %T", c.m.overlay)
	}
	return o
}

func TestZoomedOutShowsEveryAgentAndItsSubagents(t *testing.T) {
	t.Parallel()
	f, _ := zoomFleet(t, 160, 45)
	f.zoomOut()
	want := `
  floe
▌ • fix scroll                8m    Keeping the scroll position when a window is resized                      ⎇ fix/scroll
      find the reset
    ? check other panes       1m    Allow go test ./...?
    ✗ read the docs                 Out of tokens
    ✓ list the callers

  ? sidebar ages             22m    Bash command                                                              ⎇ ui/sidebar-ages
                                    make bench BASE=origin/main …

  home
  ○ notes                     3h    Sorting the notes                                                         notes/

  api                 on workbox
  ? rate limits …of their own 3m    Which limit should come first when a caller is over both of them, the     ⎇ api/rate-limits-for-c…thout-a-key-of-their-own
                                    one per key or the one per address, and should the answer say which o…

  ✗ checkout                  5m    API error 529, overloaded.                                                ⎇ fix/checkout

  ✓ hero copy                12m
`
	got := f.client.text()
	if !strings.HasPrefix(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if end := "\n\n  buildbox is not connected\n\n  jk choose   enter open   esc back to fix scroll"; !strings.HasSuffix(got, end) {
		t.Errorf("the end is not %q:\n%s", end, got)
	}
}

func TestZoomedOutFitsNarrowScreens(t *testing.T) {
	t.Parallel()
	f, _ := zoomFleet(t, 40, 20)
	f.zoomOut()
	want := `
  floe
▌ • fix scroll                       8m
▌   Keeping the scroll position when a…
▌   ⎇ fix/scroll
      find the reset
    ? check other panes              1m
      Allow go test ./...?
    ✗ read the docs
      Out of tokens
    ✓ list the callers
  ? sidebar ages                    22m
    Bash command
    make bench BASE=origin/main …
    ⎇ ui/sidebar-ages
  ↓ 4 more  2 need you

  buildbox is not connected

  jk choose   enter open   esc back`
	if got := f.client.text(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func bgAt(canvas *lipgloss.Canvas, x, y int) color.Color { return canvas.CellAt(x, y).Style.Bg }

func TestZoomedOutColors(t *testing.T) {
	f, _ := zoomFleet(t, 160, 45)
	f.zoomOut()
	scr, th := f.screen(), f.m.theme
	for _, tt := range []struct {
		y    int
		text string
		want color.Color
	}{
		{2, "fix scroll", th.BarFg},
		{3, "find the reset", th.BarDim},
		{4, "check other panes", th.Warn},
		{5, "Out of tokens", th.Error},
		{6, "list the callers", th.BarDim},
		{8, "sidebar ages", th.Warn},
		{2, "Keeping the scroll", th.BarFg},
		{12, "notes", th.BarDim},
		{12, "Sorting", th.BarDim},
		{18, "API error", th.Error},
	} {
		if got := fgAt(scr, cellOf(t, scr, tt.y, tt.text), tt.y); got != tt.want {
			t.Errorf("%s is %v, want %v", tt.text, got, tt.want)
		}
	}
	// The chosen agent stands out across the screen, its subagents do not.
	for _, x := range []int{0, 60, 159} {
		if bgAt(scr, x, 2) != th.ActiveTabBg || bgAt(scr, x, 3) == th.ActiveTabBg {
			t.Errorf("column %d: %v, and under it %v", x, bgAt(scr, x, 2), bgAt(scr, x, 3))
		}
	}
}

func TestZoomedOutAlwaysShowsTheChosenAgentAndCountsTheRest(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, 1, 40} {
		for _, w := range []int{minOverlayWidth, 13, 40, 71, 72, 110, 300} {
			for _, h := range []int{1, 2, 3, 4, 9, 10, 20, 45, 90} {
				c := zoomCrowd(t, w, h, n)
				o := c.zoomOut()
				for i := 0; i < max(n, 1); i += 7 {
					v := o.layout(c.m)
					if len(v.lines) != h {
						t.Fatalf("%d agents on %dx%d: %d lines", n, w, h, len(v.lines))
					}
					shown := map[int]bool{}
					for _, i := range v.rows {
						shown[i] = true
					}
					for y, l := range v.lines {
						if got := ansi.StringWidth(l); got != w {
							t.Fatalf("%d agents on %dx%d: line %d is %d wide: %q", n, w, h, y, got, ansi.Strip(l))
						}
					}
					text := ansi.Strip(strings.Join(v.lines, "\n"))
					if n > 0 && !shown[o.index(v.agents)] {
						t.Fatalf("%d agents on %dx%d: %v is not there:\n%s", n, w, h, o.selected, text)
					}
					counted := 0
					for _, l := range strings.Split(text, "\n") {
						var some int
						for _, arrow := range []string{"  ↑ ", "  ↓ ", "  "} {
							if _, err := fmt.Sscanf(l, arrow+"%d more", &some); err == nil && !strings.Contains(l, "subagents") {
								counted += some
								break
							}
						}
					}
					if w >= 40 && h >= zoomHelped && len(shown)+counted != n {
						t.Fatalf("%d agents on %dx%d: %d show and %d are counted:\n%s", n, w, h, len(shown), counted, text)
					}
					c.typed("jjjjjjj")
				}
			}
		}
	}
}

func TestZoomedOutCountsSubagentsWithoutRoom(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	busy := working
	for i := range 8 {
		busy.Subagents = append(busy.Subagents, domain.Subagent{ID: fmt.Sprint(i), Description: heard.Outside(fmt.Sprintf("part %d", i)), State: domain.AgentWorking})
	}
	c.m.agents = []domain.WindowInfo{agentIn(2, "other", 2, 2, busy), agentIn(3, "third", 3, 3, idle)}
	c.send(tea.WindowSizeMsg{Width: 60, Height: 10})
	c.zoomOut()
	// Room for the session, the agent and five more.
	if text := c.text(); !strings.Contains(text, "      part 3") || strings.Contains(text, "part 4") ||
		!strings.Contains(text, "      4 more subagents") || !strings.Contains(text, "↓ 1 more") {
		t.Errorf("got:\n%s", text)
	}
}

func TestZoomingOutAndBackChangesNothing(t *testing.T) {
	t.Parallel()
	f, b := zoomFleet(t, 120, 30)
	before := f.client.text()
	f.backend.applied, b.applied = nil, nil
	o := f.zoomOut()
	if o.selected != (paneAt{on: f.m.view, pane: 1}) {
		t.Errorf("it opens on %+v, not on the window in front", o.selected)
	}
	f.typed("jjjk")
	f.send(tea.PasteMsg{Content: "nothing"})
	f.send(tea.MouseWheelMsg{X: 5, Y: 5, Button: tea.MouseWheelDown})
	f.press(60, 27, 0)
	if f.m.overlay == nil {
		t.Fatal("a click on nothing closed it")
	}
	f.key(tea.Key{Code: tea.KeyEscape})
	if f.m.overlay != nil || f.client.text() != before {
		t.Errorf("before:\n%s\nafter:\n%s", before, f.client.text())
	}
	if len(f.backend.applied)+len(b.applied) != 0 {
		t.Errorf("sent %v and %v", f.backend.applied, b.applied)
	}
}

func TestAClickWhileZoomedOut(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		text string
		here bool
		want domain.ShowWindow
	}{
		{"Compare", true, domain.ShowWindow{}},
		{"sidebar ages", true, domain.ShowWindow{Session: 1, Window: 2}},
		{"find the reset", true, domain.ShowWindow{Session: 1, Window: 1}},
		{"checkout", false, domain.ShowWindow{Session: 1, Window: 2}},
		{"esc back", true, domain.ShowWindow{}},
	} {
		f, b := zoomFleet(t, 120, 30)
		f.backend.applied, b.applied = nil, nil
		f.zoomOut()
		text := strings.Split(f.client.text(), "\n")
		for y, l := range text {
			if i := strings.Index(l, tt.text); i >= 0 {
				f.press(ansi.StringWidth(l[:i]), y, 0)
				if f.m.overlay != nil {
					t.Errorf("%s: it is still open", tt.text)
				}
				break
			}
		}
		to := f.backend
		if !tt.here {
			to = b
		}
		got := sent[domain.ShowWindow](to)
		if tt.want == (domain.ShowWindow{}) && len(got) != 0 || tt.want != (domain.ShowWindow{}) && (len(got) != 1 || got[0] != tt.want) {
			t.Errorf("%s: sent %v, want %v", tt.text, got, tt.want)
		}
	}
}

func TestTheChosenAgentStaysChosenWhileZoomedOut(t *testing.T) {
	t.Parallel()
	c := zoomCrowd(t, 100, 30, 5)
	o := c.zoomOut()
	c.typed("kkkkkjj")
	list := c.m.agents
	// One before it goes, and then the agent itself.
	c.send(eventMsg{event: domain.AgentsChanged{Agents: list[1:]}})
	if v := o.layout(c.m); v.agents[o.at].Label.ForUser() != "agent-02" {
		t.Errorf("%s is chosen", v.agents[o.at].Label)
	}
	c.send(eventMsg{event: domain.AgentsChanged{Agents: append(list[1:2:2], list[3:]...)}})
	if v := o.layout(c.m); v.agents[o.at].Label.ForUser() != "agent-03" {
		t.Errorf("%s is chosen, not the one that came after", v.agents[o.at].Label)
	}
	c.send(eventMsg{event: domain.AgentsChanged{}})
	if text := c.text(); !strings.Contains(text, agentListEmpty) || strings.Contains(text, "enter") {
		t.Errorf("without agents:\n%s", text)
	}
}

func TestZoomedOutFollowsMachinesThatAreNotOnTheScreen(t *testing.T) {
	t.Parallel()
	f, b := zoomFleet(t, 120, 30)
	f.m.sidebar = false
	changed := domain.AgentsChanged{Agents: []domain.WindowInfo{named("renamed", agentIn(1, "api", 1, 1, ago(working, time.Minute)))}}
	workbox := f.m.views["workbox"]
	f.from(b, domain.AgentsChanged{Agents: []domain.WindowInfo{named("old", agentIn(1, "api", 1, 1, ago(working, time.Minute)))}})
	if !f.m.changesNothing(workbox, b, changed) {
		t.Error("a name elsewhere should cost nothing while it cannot show")
	}
	f.zoomOut()
	if f.m.changesNothing(workbox, b, changed) {
		t.Error("the name shows")
	}
}

func TestZoomedOutNamesTheMachinesThatAreAway(t *testing.T) {
	t.Parallel()
	names := []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta"}
	f := sized(t, 100, 45, names...)
	f.set("beta", MachineNeedsLogin, nil)
	f.set("gamma", MachineStuck, nil)
	for _, name := range []string{"alpha", "delta", "epsilon", "zeta"} {
		f.set(name, MachineAway, nil)
	}
	f.zoomOut()
	for _, want := range []string{"beta is not connected: needs login", "gamma is not connected: no floe", "delta is not connected\n", "zeta is not connected\n"} {
		if text := f.client.text(); !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
	f.send(tea.WindowSizeMsg{Width: 42, Height: 20})
	if text := f.client.text(); !strings.Contains(text, "Not connected: alpha, beta and 4 more") {
		t.Errorf("got:\n%s", text)
	}
}
