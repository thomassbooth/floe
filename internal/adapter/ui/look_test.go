package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

func TestOnlyTheFocusedWindowHasButtons(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	withOtherWindow(c, domain.Agent{})
	scr := c.screen()
	line := row(scr, otherWindow.Y)
	if got := strings.Count(line, "− □ ×"); got != 1 {
		t.Errorf("%d windows have buttons: %q", got, line)
	}
	// Where they would be, a click only focuses the window.
	for x := otherWindow.X + 1; x < otherWindow.Right()-1; x++ {
		if got, ok := c.m.targetAt(x, otherWindow.Y); !ok || got.part != partTitle {
			t.Fatalf("column %d is part %d, want the title", x, got.part)
		}
	}
	c.press(otherWindow.Right()-4, otherWindow.Y, 0)
	if len(sent[domain.CloseWindow](c.backend)) != 0 || len(sent[domain.FocusWindow](c.backend)) != 1 {
		t.Errorf("sent %v", c.backend.applied)
	}
}

func TestOnlyTheNextAgentSaysWhichKeyAnswersIt(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c.m.now = func() time.Time { return now }
	waits := blocked
	waits.Since = now.Add(-time.Minute)
	longer := waits
	longer.Since = now.Add(-time.Hour)
	withOtherWindow(c, waits)
	c.m.agents = []domain.WindowInfo{agentIn(1, "work", 2, 2, waits), agentIn(2, "other", 5, 5, longer)}
	if got := row(c.screen(), otherWindow.Bottom()-1); !strings.Contains(got, " waiting 1m ") || strings.Contains(got, "answer") {
		t.Errorf("the key goes to another agent first: %q", got)
	}
}

func TestAnAgentThatJustAskedIsWaitingForYou(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c.m.now = func() time.Time { return now }
	waits := blocked
	waits.Since = now.Add(-10 * time.Second)
	withOtherWindow(c, waits)
	if got := row(c.screen(), otherWindow.Bottom()-1); !strings.Contains(got, " waiting for you ") || strings.Contains(got, "now") {
		t.Errorf("in its first minute the border says %q", got)
	}
}

func TestAWaitingWindowsAgeTicksWithoutTheSidebar(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c.m.now = func() time.Time { return now }
	busy, waits := working, blocked
	busy.Since, waits.Since = now, now
	c.m.sessionX = 0 // no sidebar
	withOtherWindow(c, busy)
	c.m.sidebarDue = time.Time{}
	if c.m.tickSidebar() != nil {
		t.Error("no age shows, so nothing has to tick")
	}
	c.change(func(s *domain.Snapshot) { s.Windows[1].Agent = waits })
	if c.m.tickSidebar(); !c.m.sidebarDue.Equal(now.Add(time.Minute)) {
		t.Errorf("the age on the border goes on at %v", c.m.sidebarDue)
	}
}

func TestAClickOnATabFocusesItsWindow(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	withOtherWindow(c, domain.Agent{})
	y := c.m.statusBarRow()
	x := cellOf(t, c.screen(), y, " 1  2  ")
	c.press(x+4, y, 0)
	if got := sent[domain.FocusWindow](c.backend); len(got) != 1 || got[0].ID != 2 {
		t.Errorf("sent %v", c.backend.applied)
	}
}

func TestEveryKeyShowsInAnEightyColumnTerminal(t *testing.T) {
	t.Parallel()
	c := openClient(t, Config{Keymap: input.DefaultKeymap()}, 80, 24)
	c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
	scr := c.screen()
	var lines []string
	for y := range c.m.statusBarRow() {
		lines = append(lines, row(scr, y))
	}
	text := strings.Join(lines, "\n")
	for _, g := range c.m.whichKeyGroups() {
		for _, e := range g.entries {
			if !strings.Contains(text, joinKeys(e.keys)) || !strings.Contains(text, e.help) {
				t.Errorf("%s %s does not show:\n%s", joinKeys(e.keys), e.help, text)
			}
		}
	}
}

func TestTheListOfKeysIsCutOffOnlyWhereItHasTo(t *testing.T) {
	t.Parallel()
	for _, w := range []int{60, 80, 100, 120, 160} {
		c := openClient(t, Config{Keymap: input.DefaultKeymap()}, w, 40)
		c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
		scr := c.screen()
		for y := range c.m.statusBarRow() {
			if line := row(scr, y); strings.Contains(line, "…") {
				t.Errorf("%d columns, row %d: %q", w, y, line)
			}
		}
	}
}

func TestATabIsCutOffWithOneMark(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	withOtherWindow(c, blocked)
	c.change(func(s *domain.Snapshot) { s.Windows[0].Name = "Rework the scrollback reset after a resize" })
	c.m.agents = []domain.WindowInfo{agentIn(1, "work", 2, 2, blocked)}
	for w := 24; w < 100; w++ {
		if line, _ := c.m.statusBar(w); strings.Contains(ansi.Strip(line), "……") {
			t.Errorf("%d columns: %q", w, ansi.Strip(line))
		}
	}
}
