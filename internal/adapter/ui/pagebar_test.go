package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// fourteen has two windows on screen and four minimized, a page with six, and a
// third with two.
func fourteen() domain.Snapshot {
	s := domain.Snapshot{Session: 1, Name: "shop", Page: 1, Focused: 1, Area: domain.Rect{W: 160, H: 29}}
	names := []string{"csv export", "fix login", "parser", "writer", "api", "cli", "tests", "docs",
		"make watch", "release notes", "changelog", "review", "api client", "scratch notes"}
	for i, name := range names {
		id := i + 1
		w := domain.WindowView{ID: domain.WindowID(id), Pane: domain.PaneID(id), Title: "sh", Name: name, Page: 1, Focused: id == 1}
		switch id {
		case 3, 4, 5, 6, 7, 8:
			w.Page = 2
		case 11, 12:
			w.Page = 3
		case 9, 10, 13, 14:
			w.Minimized = true
		}
		s.Windows = append(s.Windows, w)
	}
	return s
}

func barClient(t *testing.T, s domain.Snapshot, width int) *client {
	t.Helper()
	c := openClient(t, Config{Keymap: input.DefaultKeymap()}, width, 30)
	c.show(s)
	return c
}

func TestTheBarGivesWayInStepsAsItNarrows(t *testing.T) {
	t.Parallel()
	const right = " arrange   ctrl+b keys  "
	asks := fourteen()
	asks.Windows[10].Agent = blocked
	for _, tc := range []struct {
		snap  domain.Snapshot
		width int
		want  string
		right string
	}{
		{fourteen(), 160, "1  2  9 make watch  10 release notes  13 api client  14 scratch notes  │  3 4 5 6 7 8  │  11 12", right},
		{fourteen(), 150, "1  2  9 make watch  10 release notes  13 api client  14 scratch notes  │  ······  │  ··", right},
		{fourteen(), 140, "1  2  9 make wa…  10 release…  13 api cli…  14 scratch…  │  ······  │  ··", right},
		{fourteen(), 120, "1  2  9  10  13  14  │  ······  │  ··", right},
		{asks, 120, "1  2  9  10  13  14  │  ······  │  •·", " 1 needs you   " + right},
	} {
		c := barClient(t, tc.snap, tc.width)
		c.m.sessionX = sidebarSpace
		if tc.snap.Windows[10].Agent.Active() {
			c.m.agents = []domain.WindowInfo{agentIn(1, "shop", 11, 11, blocked)}
		}
		line, _ := c.m.statusBar(tc.width)
		got := ansi.Strip(line)
		if lipgloss.Width(line) != tc.width {
			t.Errorf("%d columns: the bar takes %d", tc.width, lipgloss.Width(line))
		}
		pages := strings.TrimRight(strings.TrimSuffix(got, tc.right), " ")
		if want := "  shop" + strings.Repeat(" ", sidebarSpace+2-len("  shop")) + tc.want; pages != want {
			t.Errorf("%d columns:\n%q, want\n%q", tc.width, got, want)
		}
	}
}

func TestTheBarIsNeverCutOff(t *testing.T) {
	t.Parallel()
	for _, asks := range []bool{false, true} {
		s := fourteen()
		if asks {
			s.Windows[10].Agent = blocked
		}
		c := barClient(t, s, 200)
		if asks {
			c.m.agents = []domain.WindowInfo{agentIn(1, "shop", 11, 11, blocked)}
		}
		for w := 200; w >= 45; w-- {
			c.m.width = w
			line, spots := c.m.statusBar(w)
			text := ansi.Strip(line)
			if lipgloss.Width(line) != w {
				t.Fatalf("%d columns: the bar takes %d: %q", w, lipgloss.Width(line), text)
			}
			if w < 100 && strings.Contains(text, "…") {
				t.Errorf("%d columns: cut off: %q", w, text)
			}
			if len(spots.pages) != 2 {
				t.Errorf("%d columns: %d other pages can be clicked: %q", w, len(spots.pages), text)
			}
			here := slices.DeleteFunc(slices.Clone(spots.tabs), func(tab barTab) bool { return tab.window.Page != 1 })
			if len(here) != 6 {
				t.Errorf("%d columns: %d windows of the page can be clicked: %q", w, len(here), text)
			}
			if asks && !strings.Contains(text, "1 needs you") {
				t.Errorf("%d columns: no count: %q", w, text)
			}
		}
	}
}

func TestTheNumbersStayWhereTheyAreWhenThePrefixIsPressed(t *testing.T) {
	t.Parallel()
	for w := 200; w >= 72; w-- {
		c := barClient(t, fourteen(), w)
		_, before := c.m.statusBar(w)
		c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
		line, after := c.m.statusBar(w)
		if !slices.EqualFunc(before.tabs, after.tabs, func(a, b barTab) bool { return a.span == b.span }) {
			t.Fatalf("%d columns: %q", w, ansi.Strip(line))
		}
		if !strings.Contains(ansi.Strip(line), "ctrl+b then a key") {
			t.Fatalf("%d columns: %q", w, ansi.Strip(line))
		}
	}
}

func TestThePageOnScreenComesFirstInTheBar(t *testing.T) {
	t.Parallel()
	s := fourteen()
	s.Page, s.Focused = 2, 3
	s.Windows[0].Focused, s.Windows[2].Focused = false, true
	c := barClient(t, s, 160)
	if got := c.bar(); !strings.HasPrefix(got, "  shop   3  4  5  6  7  8  │  1 2 9 10 13 14  │  11 12  ") {
		t.Errorf("bar %q", got)
	}
}

func TestTheColorsOfNumbersInTheBar(t *testing.T) {
	t.Parallel()
	s := fourteen()
	s.Windows[1].Agent, s.Windows[4].Bell, s.Windows[10].Agent = failed, true, blocked
	c := barClient(t, s, 100)
	c.m.agents = []domain.WindowInfo{agentIn(1, "shop", 2, 2, failed), agentIn(1, "shop", 11, 11, blocked)}
	th, y := c.m.theme, c.m.statusBarRow()
	canvas := c.screen()
	at := strings.Index(row(canvas, y), "1  2  9")
	for _, tc := range []struct {
		what  string
		x     int
		want  any
		attrs uint8
	}{
		{"the focused window", 0, th.Accent, uv.AttrBold},
		{"one that failed", 3, th.Warn, uv.AttrBold},
		{"a minimized one", 6, th.BarFg, uv.AttrItalic},
		{"the line", 21, th.Border, 0},
		{"another page", 24, th.BarDim, 0},
		{"a bell on another page", 26, th.Error, uv.AttrBold},
		{"one that asks on another page", 35, th.Warn, uv.AttrBold},
	} {
		cell := canvas.CellAt(at+tc.x, y)
		if cell.Style.Fg != tc.want || cell.Style.Attrs != tc.attrs {
			t.Errorf("%s: %q is %v with %b", tc.what, cell.Content, cell.Style.Fg, cell.Style.Attrs)
		}
	}
}

func TestClicksOnPagesInTheBar(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		width int
		on    string
		skip  int
		want  domain.Command
	}{
		{160, "9 make watch", 4, domain.FocusWindow{Session: 1, ID: 9}},
		{160, "3 4 5", 2, domain.FocusWindow{Session: 1, ID: 4}},
		{160, "3 4 5", 1, domain.CyclePage{Delta: 1}},
		{160, "11 12", -1, domain.CyclePage{Delta: 2}},
		{100, "······", 5, domain.CyclePage{Delta: 1}},
	} {
		c := barClient(t, fourteen(), tc.width)
		c.backend.applied = nil
		x := cellOf(t, c.screen(), c.m.statusBarRow(), tc.on) + tc.skip
		c.press(x, c.m.statusBarRow(), 0)
		if got := c.backend.applied; len(got) != 1 || got[0] != tc.want {
			t.Errorf("%q and %d at %d columns: sent %v, want %v", tc.on, tc.skip, tc.width, got, tc.want)
		}
	}
}

// The first click brings the window back, so that its name goes and what comes after
// it moves under the mouse.
func TestADoubleClickInTheBarIsForOneWindow(t *testing.T) {
	t.Parallel()
	c := barClient(t, fourteen(), 160)
	c.backend.applied = nil
	x, y := cellOf(t, c.screen(), c.m.statusBarRow(), "make watch")+8, c.m.statusBarRow()
	c.press(x, y, 0)
	c.change(func(s *domain.Snapshot) {
		s.Windows[0].Focused, s.Windows[8].Focused, s.Windows[8].Minimized, s.Focused = false, true, false, 9
	})
	c.press(x, y, 0)
	if got := sent[domain.FocusWindow](c.backend); len(got) != 1 || got[0].ID != 9 {
		t.Errorf("sent %v", c.backend.applied)
	}
	p, ok := c.m.overlay.(*prompt)
	if !ok || p.of == nil || p.of.id != 9 {
		t.Fatalf("the second click should name window 9, overlay %+v", c.m.overlay)
	}

	// Nor does the second click on a page go on to another.
	c = barClient(t, fourteen(), 160)
	c.backend.applied = nil
	x = cellOf(t, c.screen(), y, "11 12") - 1
	c.press(x, y, 0)
	c.change(func(s *domain.Snapshot) { s.Page = 3 })
	c.press(x, y, 0)
	if len(c.backend.applied) != 1 || c.m.overlay != nil {
		t.Errorf("sent %v", c.backend.applied)
	}
}

func TestTheNumberOfANarrowWindowIsNeverCutOff(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	w := domain.WindowView{ID: 12, Name: "release notes", Title: "claude"}
	for room, want := range map[int]string{
		3: "", 4: " 12 ", 7: " 12 ", 8: " 12 re… ", 12: " 12 rel…tes ", 18: " 12 release notes ", 25: " 12 release notes claude ",
	} {
		if got := ansi.Strip(c.m.windowTitle(w, room)); got != want {
			t.Errorf("in %d: %q, want %q", room, got, want)
		}
	}
	w.Agent = blocked
	for room, want := range map[int]string{4: " 12 ", 5: " 12 ", 6: " 12 ? ", 9: " 12 ? ", 10: " 12 ? re… "} {
		if got := ansi.Strip(c.m.windowTitle(w, room)); got != want {
			t.Errorf("one that asks, in %d: %q, want %q", room, got, want)
		}
	}
}

func TestThePageKeys(t *testing.T) {
	t.Parallel()
	for key, want := range map[rune]domain.Command{
		'>': domain.CyclePage{Delta: 1},
		'<': domain.CyclePage{Delta: -1},
		'}': domain.MoveToPage{Page: domain.ToPage{Delta: 1}},
		'{': domain.MoveToPage{Page: domain.ToPage{Delta: -1}},
		'!': domain.MoveToPage{Page: domain.ToPage{New: true}},
	} {
		c := barClient(t, fourteen(), 100)
		c.backend.applied = nil
		c.prefix(key)
		if got := c.backend.applied; len(got) != 1 || got[0] != want {
			t.Errorf("%c sent %v, want %v", key, got, want)
		}
	}
}
