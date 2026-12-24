package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// busyDay has agents in every state in two sessions here, one on workbox that
// asks, and no connection to studio.
func busyDay(t *testing.T, h int) *fleet {
	t.Helper()
	agent := func(session int, name string, window int, label, branch string, state domain.AgentState, d time.Duration) domain.WindowInfo {
		w := agentIn(domain.SessionID(session), name, domain.WindowID(window), domain.PaneID(session*10+window),
			ago(domain.Agent{Kind: "claude", State: state, Branch: branch}, d))
		w.Label = label
		return w
	}
	here := []domain.WindowInfo{
		agent(1, "floe", 1, "fix scroll", "fix/scroll-offset-fullscreen", domain.AgentWorking, 8*time.Minute),
		agent(1, "floe", 2, "sidebar ages", "ui/sidebar-ages", domain.AgentBlocked, 3*time.Minute),
		agent(1, "floe", 3, "pane sizes", "main", domain.AgentIdle, 40*time.Minute),
		agent(1, "floe", 4, "claude", "main", domain.AgentIdle, 26*time.Hour),
		agent(2, "website", 1, "hero copy", "copy/hero", domain.AgentIdle, 12*time.Minute),
		agent(2, "website", 2, "image sizes", "perf/images", domain.AgentWorking, time.Minute),
		agent(2, "website", 3, "checkout", "fix/checkout", domain.AgentIdle, 5*time.Minute),
	}
	here[0].Agent.Tasks = []domain.Task{
		{ID: "a", Description: "Explore how scrolling keeps its place", State: domain.AgentWorking},
		{ID: "b", Description: "Explore how scrolling resets on redraw", State: domain.AgentWorking},
		{ID: "c", Description: "find callers", State: domain.AgentIdle},
		{ID: "d", Description: "read the tests", State: domain.AgentIdle},
	}
	here[1].Agent.Message = "Run go test ./internal/adapter/ui -count=20?"
	here[4].Agent.Unseen = true
	here[6].Agent.Failed, here[6].Agent.Unseen, here[6].Agent.Message = true, true, "API error 529"

	f := sized(t, 120, h, "workbox", "studio")
	s := session("floe", "claude")
	first := s.Windows[0]
	s.Windows = nil
	for i, w := range here[:4] {
		v := first
		v.ID, v.Pane, v.Name, v.Agent, v.Focused = w.Window, w.Pane, w.Label, w.Agent, i == 0
		s.Windows = append(s.Windows, v)
	}
	f.show(s)
	f.from(f.backend, sessionsNamed("floe", "website"))
	f.from(f.backend, domain.AgentsChanged{Agents: here})
	b := f.connect("workbox")
	f.from(b, sessionsNamed("api"))
	asks := agent(1, "api", 1, "rate limits", "api/rate-limits", domain.AgentBlocked, 22*time.Minute)
	asks.Agent.Message = "Which limit first?"
	f.from(b, domain.AgentsChanged{Agents: []domain.WindowInfo{asks}})
	f.set("studio", MachineAway, nil)
	f.settleArea()
	return f
}

func TestTheSidebarGivesUpItsLeastUsefulLinesFirst(t *testing.T) {
	for _, h := range []int{45, 35, 23} {
		busyDay(t, h).shows(
			"",
			"  floe",
			" ▌1 • fix scroll            8m",
			"    ├ • Explore ho…s its place",
			"    ├ • Explore ho…s on redraw",
			"    ├ ✓ find callers",
			"    └ ✓ read the tests",
			"  2 ? sidebar ages          3m",
			"  3   pane sizes           40m",
			"  4   claude                1d",
			"",
			"  website",
			"  1 ✓ hero copy            12m",
			"  2 • image sizes           1m",
			"  3 ✗ checkout              5m",
			"      API error 529",
			"",
			"  api               on workbox",
			"  1 ? rate limits          22m",
			"",
			"  studio          disconnected",
		)
	}
	// Agents at rest go first, then finished subagents.
	busyDay(t, 21).shows(
		"",
		"  floe",
		" ▌1 • fix scroll            8m",
		"    ├ • Explore ho…s its place",
		"    ├ • Explore ho…s on redraw",
		"    ├ ✓ find callers",
		"    └ ✓ read the tests",
		"  2 ? sidebar ages          3m",
		"      2 idle",
		"",
		"  website",
		"  1 ✓ hero copy            12m",
		"  2 • image sizes           1m",
		"  3 ✗ checkout              5m",
		"      API error 529",
		"",
		"  api               on workbox",
		"  1 ? rate limits          22m",
		"",
		"  studio          disconnected",
	)
	// Then blank lines, and the subagents of the focused agent.
	busyDay(t, 15).shows(
		"",
		"  floe",
		" ▌1 • fix scroll            8m",
		"    └ • 2 working · 2 done",
		"  2 ? sidebar ages          3m",
		"      2 idle",
		"  website",
		"  1 ✓ hero copy            12m",
		"  2 • image sizes           1m",
		"  3 ✗ checkout              5m",
		"      API error 529",
		"  api               on workbox",
		"  1 ? rate limits          22m",
		"  studio          disconnected",
	)
	// The reason of one that failed stays longer than what another started.
	busyDay(t, 14).shows(
		"",
		"  floe",
		" ▌1 • fix scroll            8m",
		"  2 ? sidebar ages          3m",
		"      2 idle",
		"  website",
		"  1 ✓ hero copy            12m",
		"  2 • image sizes           1m",
		"  3 ✗ checkout              5m",
		"      API error 529",
		"  api               on workbox",
		"  1 ? rate limits          22m",
		"  studio          disconnected",
	)
}

func TestManyFinishedSubagentsAreCounted(t *testing.T) {
	c := sidebarClient(t, 120, 30)
	c.change(func(s *domain.Snapshot) {
		w := &s.Windows[slices.IndexFunc(s.Windows, func(w domain.WindowView) bool { return w.ID == 2 })]
		w.Agent.Tasks = []domain.Task{{Description: "still at it", State: domain.AgentWorking, Since: sidebarNow.Add(-2 * time.Minute)}}
		for i := range sidebarDone + 1 {
			w.Agent.Tasks = append(w.Agent.Tasks, domain.Task{Description: fmt.Sprint("part ", i), State: domain.AgentIdle})
		}
	})
	if got, want := c.sidebarText()[3:5], []string{"    ├ • still at it         2m", "    └ ✓ 4 done"}; !slices.Equal(got, want) {
		t.Errorf("subagents %q, want %q", got, want)
	}
}

func TestNumbersLineUpPastNine(t *testing.T) {
	c := sidebarlessClient(t, 120, 30)
	c.relayout(agentlessSession)
	c.send(eventMsg{event: domain.AgentsChanged{Agents: []domain.WindowInfo{
		agentIn(2, "play", 9, 5, ago(working, time.Minute)), agentIn(2, "play", 10, 6, ago(blocked, time.Hour)),
	}}})
	c.relayout(agentlessSession)
	if got, want := c.sidebarText()[1:4], []string{"  play", "   9 • claude               1m", "  10 ? claude               1h"}; !slices.Equal(got, want) {
		t.Errorf("sidebar %q, want %q", got, want)
	}
}

func TestTheSidebarHoldsAtEveryHeight(t *testing.T) {
	names := []string{"fix scroll", "sidebar ages", "pane sizes", "4   claude", "hero copy", "image sizes", "checkout", "rate limits"}
	last := 0
	for h := 2; h <= 60; h++ {
		f := busyDay(t, h)
		got := f.sidebarText()
		text := strings.Join(got, "\n")
		if len(got) != h-statusBarHeight {
			t.Fatalf("%d rows on a screen of %d", len(got), h)
		}
		shown := 0
		for _, n := range names {
			if strings.Contains(text, n) {
				shown++
			}
		}
		if strings.Contains(text, "2 idle") {
			shown += 2
		}
		more := 0
		if foot := strings.TrimSpace(got[len(got)-1]); strings.HasPrefix(foot, "+") {
			fmt.Sscanf(foot, "+%d more", &more)
		}
		if h > 3 && shown+more != len(names) {
			t.Errorf("height %d shows %d agents and says that %d are left out:\n%s", h, shown, more, text)
		}
		if shown < last {
			t.Errorf("height %d shows fewer agents, %d, than one row less, %d:\n%s", h, shown, last, text)
		}
		last = shown
		if h >= 14 && shown != len(names) {
			t.Errorf("height %d leaves agents out:\n%s", h, text)
		}
		if h >= 8 && (!strings.Contains(text, "? sidebar ages") || !strings.Contains(text, "? rate limits")) {
			t.Errorf("height %d leaves out one that asks:\n%s", h, text)
		}
	}
}

func TestAClickLandsOnTheAgentDrawnThereAtEveryHeight(t *testing.T) {
	for h := 8; h <= 50; h++ {
		f := busyDay(t, h)
		v := f.m.sidebarLayout()
		for y, line := range f.sidebarText() {
			to, ok := v.rows[y]
			switch {
			case strings.Contains(line, "2 idle") && !to.idle:
				t.Errorf("height %d: several agents on one line lead to %v", h, to)
			case strings.Contains(line, "rate limits") && (!ok || to.on != f.m.views["workbox"] || to.window != 1):
				t.Errorf("height %d: rate limits leads to %v", h, to)
			case strings.Contains(line, "checkout  ") && (to.session != 2 || to.window != 3):
				t.Errorf("height %d: checkout leads to %v", h, to)
			}
		}
	}
}

func TestAClickOnIdleAgentsLeadsNowhere(t *testing.T) {
	f := busyDay(t, 18)
	n := len(f.backend.applied)
	y := f.rowOf("2 idle")
	f.press(8, y, 0)
	f.release(8, y, 0)
	if got := f.backend.applied[n:]; len(got) > 0 {
		t.Errorf("it did %v", got)
	}
}

func TestOneThatWentQuietIsNotCountedAsIdle(t *testing.T) {
	c := sidebarlessClient(t, 120, 6)
	c.relayout(agentlessSession)
	went := domain.Agent{Kind: "claude", State: domain.AgentQuiet}
	c.send(eventMsg{event: domain.AgentsChanged{Agents: []domain.WindowInfo{
		agentIn(2, "play", 1, 5, ago(idle, time.Hour)), agentIn(2, "play", 2, 6, ago(went, time.Hour)), agentIn(2, "play", 3, 7, ago(idle, time.Hour)),
		agentIn(2, "play", 4, 8, ago(working, time.Hour)),
	}}})
	c.relayout(agentlessSession)
	if got, want := c.sidebarText()[1:], []string{"  play", "  2 ~ claude                1h", "  4 • claude                1h", "      2 idle"}; !slices.Equal(got, want) {
		t.Errorf("sidebar %q, want %q", got, want)
	}
}

func TestAnAgentAtRestThatIsFocusedKeepsItsLine(t *testing.T) {
	f := busyDay(t, 14)
	f.focus(3)
	got := f.sidebarText()
	// The only other one at rest has a line as good as a count.
	if !slices.Contains(got, " ▌3   pane sizes           40m") || !slices.Contains(got, "  4   claude                1d") {
		t.Errorf("sidebar:\n%s", strings.Join(got, "\n"))
	}
}

func TestSubagentsThatNeedSomeoneAreCountedFirst(t *testing.T) {
	c := sidebarClient(t, 120, 7)
	if got := c.sidebarText(); !slices.Contains(got, "    └ ? 1 asking · 1 working …") {
		t.Errorf("sidebar:\n%s", strings.Join(got, "\n"))
	}
}

func TestTabsLeaveTheStateOfAgentsToTheSidebar(t *testing.T) {
	c := sidebarClient(t, 120, 20)
	if bar := row(c.screen(), 19); !strings.Contains(bar, "3 claude ") || strings.Contains(bar, "?") || strings.Contains(bar, "•") {
		t.Errorf("beside the sidebar: %q", bar)
	}
	c.m.sidebar = false
	c.send(tea.WindowSizeMsg{Width: 120, Height: 20})
	c.m.moveArea(0)
	c.m.placed()
	if bar := row(c.screen(), 19); !strings.Contains(bar, "3 claude ?") {
		t.Errorf("without the sidebar: %q", bar)
	}
}
