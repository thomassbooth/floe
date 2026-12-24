package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

func (c *client) clickArrow(text string) {
	c.t.Helper()
	y := slices.IndexFunc(c.sidebarWithArrows(), func(l string) bool {
		return strings.HasPrefix(l, openArrow+text) || strings.HasPrefix(l, foldedArrow+text)
	})
	if y < 0 {
		c.t.Fatalf("no arrow at %q:\n%s", text, strings.Join(c.sidebarWithArrows(), "\n"))
	}
	c.press(foldColumn, y, 0)
	c.release(foldColumn, y, 0)
}

func (c *client) showsArrows(lines ...string) {
	c.t.Helper()
	got := c.sidebarWithArrows()
	for len(got) > 0 && got[len(got)-1] == "" {
		got = got[:len(got)-1]
	}
	if !slices.Equal(got, lines) {
		c.t.Errorf("sidebar:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(lines, "\n"))
	}
}

func TestFoldingASessionLeavesWhoNeedsTheUserAndTheFocus(t *testing.T) {
	c := sidebarClient(t, 120, 40)
	agents := append(elsewhere(), agentIn(4, "rest", 1, 20, ago(working, time.Minute)))
	c.send(eventMsg{event: domain.AgentsChanged{Agents: agents}})
	c.clickArrow("play")
	c.clickArrow("ops")
	c.clickArrow("rest")
	open := []string{
		"",
		"▾work            ? 1  ✓ 1  • 1",
		"",
		"▌• 2 refactor parser        3m",
		"▌  ⎇ refactor/parser   working",
		"▌  ├ ✓ find callers of Lex",
		"▌  ├ ? read the grammar tests",
		"▌  └ • general-purpose",
		"",
		" ? 3 claude                40s",
		"   ⎇ main              blocked",
		"",
		" ✓ 4 codex                  2h",
		"                          done",
	}
	others := []string{
		"",
		"▸play                      • 1",
		"",
		"▸ops                       ? 1",
		"",
		" ? 2 claude                20s",
		"                       blocked",
		"",
		"▸rest                      • 1",
	}
	c.showsArrows(append(slices.Clone(open), others...)...)
	if len(sent[domain.SwitchSession](c.backend)) > 0 {
		t.Error("a click on an arrow switched sessions")
	}

	// Of the session in front the focused agent stays, and those that ask.
	c.focus(2)
	c.change(func(s *domain.Snapshot) {
		for i := range s.Windows {
			if s.Windows[i].ID == 1 {
				s.Windows[i].Agent = ago(working, time.Minute)
			}
		}
	})
	c.clickArrow("work")
	open[1] = "▸work            ? 1  ✓ 1  • 2"
	c.showsArrows(append(slices.Clone(open), others...)...)

	// An agent that starts to ask comes out, and goes back once answered.
	agents[4].Agent = ago(blocked, time.Second)
	c.send(eventMsg{event: domain.AgentsChanged{Agents: slices.Clone(agents)}})
	if got := c.sidebarText(); !strings.HasPrefix(got[slices.Index(got, "▸rest                      ? 1")+2], " ? 1 claude") {
		t.Errorf("who asks stays hidden:\n%s", strings.Join(got, "\n"))
	}

	// Two clicks in a row are not a double-click, which renames.
	c.clickArrow("play")
	c.clickArrow("play")
	c.clickArrow("play")
	if c.m.overlay != nil {
		t.Errorf("overlay %T", c.m.overlay)
	}
	if got := c.sidebarWithArrows(); !slices.Contains(got, "▾play                      • 1") || !slices.Contains(got, " ○ 3 claude                 1h") {
		t.Errorf("it stays folded:\n%s", strings.Join(got, "\n"))
	}
}

func TestFoldedSessionsGoTogether(t *testing.T) {
	c := threeSessions(t, 40)
	c.send(eventMsg{event: domain.AgentsChanged{Agents: []domain.WindowInfo{
		agentIn(1, "docs", 1, 11, working), agentIn(3, "ops", 2, 12, working), agentIn(4, "empty", 1, 13, working),
	}}})
	c.list("docs", "ops", "empty", "work")
	for _, name := range []string{"docs", "ops", "empty"} {
		c.clickArrow(name)
	}
	got := c.sidebarWithArrows()[:6]
	want := []string{
		"",
		"▸docs                      • 1",
		"▸ops                       • 1",
		"▸empty                     • 1",
		"",
		"▾work            ? 1  ✓ 1  • 1",
	}
	if !slices.Equal(got, want) {
		t.Errorf("sidebar:\n%s", strings.Join(got, "\n"))
	}
	// The name still switches, and drags.
	c.clickRow(2)
	if got := sent[domain.SwitchSession](c.backend); !slices.Equal(got, []domain.SwitchSession{{ID: 3}}) {
		t.Errorf("switched to %v", got)
	}
	c.press(3, 3, 0)
	c.move(3, 0, 0)
	c.release(3, 0, 0)
	if got := sent[domain.MoveSession](c.backend); !slices.Equal(got, []domain.MoveSession{{ID: 4, Before: 1}}) {
		t.Errorf("moved %v", got)
	}
}

func TestFoldingAMachine(t *testing.T) {
	f, _ := threeMachines(t, 120, 30)
	here := hereName() + " "
	top := []string{
		"",
		"▾" + here + strings.Repeat("─", 29-len(here)),
		"▾floe                      • 1",
		"▌• 1 claude                 2m",
		"▌                      working",
		"",
	}
	f.clickArrow("workbox")
	f.showsArrows(append(slices.Clone(top),
		"▸workbox ──────────── ? 1  • 1",
		// It is there only for its agent, so it does not fold.
		" work                      ? 1",
		" ? 1 claude                 7h",
		"                       blocked",
		"",
		" buildbox ─────── disconnected",
	)...)
	if f.m.overlay != nil {
		t.Fatalf("a click on the arrow opened %T", f.m.overlay)
	}

	// With no one to show it is a line, like a machine without agents.
	f.from(f.m.views["workbox"].backend, domain.AgentsChanged{Agents: []domain.WindowInfo{
		agentIn(1, "work", 1, 1, ago(working, time.Hour)), agentIn(2, "second", 3, 3, ago(working, time.Hour)),
	}})
	f.showsArrows(append(slices.Clone(top), "▸workbox ───────────────── • 2", " buildbox ─────── disconnected")...)

	// It stays folded while the connection is lost, but that shows instead.
	f.set("workbox", MachineAway, nil)
	f.showsArrows(append(slices.Clone(top), " workbox ──────── disconnected", " buildbox ─────── disconnected")...)
	f.from(f.connect("workbox"), domain.AgentsChanged{Agents: f.m.views["workbox"].agents})
	f.showsArrows(append(slices.Clone(top), "▸workbox ───────────────── • 2", " buildbox ─────── disconnected")...)

	// Without an arrow, the first cell is part of the name.
	f.press(foldColumn, f.rowOf("buildbox"), 0)
	if _, ok := f.m.overlay.(*machineList); !ok {
		t.Errorf("overlay %T", f.m.overlay)
	}
}

// Whatever is folded, each agent shows, is counted by a folded heading that
// shows, or is among those said to be left out.
func TestNoFoldedAgentGoesUncounted(t *testing.T) {
	check := func(name string, c *client, total int, folded map[string]int) {
		t.Helper()
		got := c.sidebarWithArrows()
		n := 0
		for i, l := range got {
			switch {
			case strings.Contains(l, " claude ") || strings.HasSuffix(l, " claude"):
				n++
			case strings.HasPrefix(l, foldedArrow):
				n += folded[strings.Fields(strings.TrimPrefix(l, foldedArrow))[0]]
			case i == len(got)-1 && strings.HasPrefix(l, " +") && strings.Contains(l, " more"):
				more, err := strconv.Atoi(strings.Fields(l)[0][1:])
				if err != nil {
					t.Fatal(err)
				}
				n += more
			}
		}
		if len(got) != c.m.statusBarRow() || n != total {
			t.Errorf("%s: %d of %d agents accounted for in %d rows:\n%s", name, n, total, len(got), strings.Join(got, "\n"))
		}
	}
	for h := 6; h < 40; h++ {
		f, b := threeMachines(t, 100, 45)
		f.from(b, domain.AgentsChanged{Agents: append(crowd(6), agentIn(2, "second", 20, 20, ago(working, time.Minute)))})
		f.clickArrow("second")
		f.send(tea.WindowSizeMsg{Width: 100, Height: h})
		check(fmt.Sprintf("sessions of two machines at %d", h), f.client, 9, map[string]int{"second": 1})

		f, b = threeMachines(t, 100, 45)
		f.from(b, domain.AgentsChanged{Agents: append(crowd(6), agentIn(2, "second", 20, 20, ago(working, time.Minute)))})
		f.clickArrow("workbox")
		f.send(tea.WindowSizeMsg{Width: 100, Height: h})
		check(fmt.Sprintf("a machine at %d", h), f.client, 9, map[string]int{"workbox": 7})

		c := sidebarlessClient(t, 120, 45)
		s := session("front", "")
		s.Session = 9
		c.show(s)
		c.send(eventMsg{event: domain.AgentsChanged{Agents: append(crowd(6),
			agentIn(2, "second", 20, 20, working), agentIn(3, "third", 21, 21, working), agentIn(3, "third", 22, 22, working))}})
		c.send(placeTimeoutMsg{n: c.m.placings})
		c.clickArrow("work")
		c.clickArrow("third")
		c.send(tea.WindowSizeMsg{Width: 120, Height: h})
		check(fmt.Sprintf("one machine at %d", h), c, 10, map[string]int{"work": 6, "third": 2})
	}
}

func TestCountsOfAFoldedMachineKeepToTheSidebar(t *testing.T) {
	f, b := threeMachines(t, 120, 30)
	var agents []domain.WindowInfo
	for i := range 60 {
		a := []domain.Agent{
			blocked, working,
			{Kind: "claude", State: domain.AgentIdle, Unseen: true},
			{Kind: "claude", State: domain.AgentIdle, Unseen: true, Failed: true},
			{Kind: "claude", State: domain.AgentQuiet, Unseen: true},
		}[i%5]
		agents = append(agents, agentIn(1, "work", domain.WindowID(i+1), domain.PaneID(i+1), a))
	}
	f.from(b, domain.AgentsChanged{Agents: agents})
	f.clickArrow("workbox")
	for _, l := range f.sidebarWithArrows() {
		if n := len([]rune(l)); n > sidebarWidth {
			t.Errorf("%d wide: %q", n, l)
		}
	}
	if !f.m.sidebarShown() || f.sidebarWithArrows()[f.rowOf("blocked")] == "" {
		t.Fatal("no sidebar")
	}
}
