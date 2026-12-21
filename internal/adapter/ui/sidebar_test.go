package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// sidebarNow is the time on the clock in the sidebar's tests.
var sidebarNow = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// sidebarSession is a session of four windows, in draw order: a plain
// shell, an agent with subagents that has focus, a blocked agent and a
// minimized one that is done, laid out for an area of w by h.
func sidebarSession(w, h int) domain.Snapshot {
	frame := func(x int) domain.Rect { return domain.Rect{X: x, Y: 0, W: w / 2, H: h} }
	view := func(id domain.WindowID, title string, x int) domain.WindowView {
		f := frame(x)
		return domain.WindowView{ID: id, Pane: domain.PaneID(id), Title: title, Frame: f, Content: f.Inset(1)}
	}
	shell := view(1, "zsh", 0)
	coder := view(2, "claude", w/2)
	coder.Name = "refactor parser"
	coder.Focused = true
	coder.Agent = domain.Agent{
		Kind: "claude", State: domain.AgentWorking, Since: sidebarNow.Add(-3 * time.Minute),
		Doing: "Editing internal/parse/lexer.go",
		Tasks: []domain.Task{
			{Kind: "Explore", Description: "find callers of Lex", State: domain.AgentIdle},
			{Kind: "Explore", Description: "read the grammar tests", State: domain.AgentBlocked, Message: "Allow go test ./...?"},
			{Kind: "general-purpose", State: domain.AgentWorking},
		},
	}
	asks := view(3, "claude", 0)
	asks.Agent = domain.Agent{Kind: "claude", State: domain.AgentBlocked, Message: "Allow rm -rf build?", Since: sidebarNow.Add(-40 * time.Second)}
	hidden := view(4, "codex", 0)
	hidden.Minimized = true
	hidden.Agent = domain.Agent{Kind: "codex", State: domain.AgentIdle, Unseen: true, Since: sidebarNow.Add(-2 * time.Hour)}
	return domain.Snapshot{
		Session: 1, Name: "work", Area: domain.Rect{W: w, H: h}, Focused: 2,
		Windows: []domain.WindowView{hidden, asks, shell, coder},
	}
}

// sidebarClient is a client of a w by h terminal showing the sidebar,
// with the server's answer to its area in place.
func sidebarClient(t *testing.T, w, h int) *client {
	t.Helper()
	b := &fakeBackend{states: map[domain.PaneID]domain.PaneState{}}
	m := New(b, Options{Config: Config{Keymap: input.DefaultKeymap(), Sidebar: true}})
	m.now = func() time.Time { return sidebarNow }
	c := &client{t: t, m: m, backend: b}
	c.send(tea.WindowSizeMsg{Width: w, Height: h})
	area := sent[domain.SetArea](b)
	size := area[len(area)-1].Size
	c.m.setLayout(sidebarSession(size.W, size.H))
	return c
}

// sidebarText returns the text of the sidebar's rows, without trailing
// spaces.
func (c *client) sidebarText() []string {
	canvas := c.screen()
	var out []string
	for y := range c.m.statusBarRow() {
		line := []rune(row(canvas, y))
		out = append(out, strings.TrimRight(string(line[:sidebarWidth]), " "))
	}
	return out
}

func TestTheSidebarListsWindowsAndWhatTheirAgentsDo(t *testing.T) {
	c := sidebarClient(t, 120, 20)
	want := []string{
		" work                  ?1 ✓1 •1",
		"",
		"   1 zsh",
		"",
		"▌• 2 refactor parser         3m",
		"▌  Editing internal/parse/lexe…",
		"▌  ├ ✓ find callers of Lex",
		"▌  ├ ? read the grammar tests",
		"▌  │   Allow go test ./...?",
		"▌  └ • general-purpose",
		"",
		" ? 3 claude                 40s",
		"   Allow rm -rf build?",
		"",
		" ✓ 4 codex                   2h",
		"", "", "", "",
	}
	if got := c.sidebarText(); !slices.Equal(got, want) {
		t.Fatalf("sidebar:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// The panel is one solid block, with the focused window's entry, rows
	// 4 to 9, on the background of the focused tab.
	canvas := c.screen()
	for y := range 19 {
		want := c.m.theme.BarBg
		if y >= 4 && y <= 9 {
			want = c.m.theme.ActiveTabBg
		}
		for x := range sidebarWidth {
			if cell := canvas.CellAt(x, y); cell == nil || cell.Style.Bg != want {
				t.Fatalf("cell %d, %d has background %v, want %v", x, y, cell, want)
			}
		}
	}
}

func TestTheSidebarKeepsTheFocusedWindowInView(t *testing.T) {
	c := sidebarClient(t, 120, 10)
	want := []string{
		" work                  ?1 ✓1 •1",
		"",
		"▌• 2 refactor parser         3m",
		"▌  Editing internal/parse/lexe…",
		"▌  ├ ✓ find callers of Lex",
		"▌  ├ ? read the grammar tests",
		"▌  │   Allow go test ./...?",
		"▌  └ • general-purpose",
		" +3 more",
	}
	if got := c.sidebarText(); !slices.Equal(got, want) {
		t.Fatalf("sidebar:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// With focus on the first window, the list starts at the top.
	c.m.layout.Focused = 1
	for i := range c.m.layout.Windows {
		w := &c.m.layout.Windows[i]
		w.Focused = w.ID == 1
	}
	c.m.setLayout(c.m.layout)
	got := c.sidebarText()
	if got[2] != "▌  1 zsh" || got[4] != " • 2 refactor parser         3m" || got[8] != " +2 more" {
		t.Fatalf("sidebar:\n%s", strings.Join(got, "\n"))
	}
}

func TestTheSidebarCutsLongTextShort(t *testing.T) {
	c := sidebarClient(t, 120, 20)
	snap := c.m.layout
	w := &snap.Windows[2] // the plain shell
	w.Name = "a window with a name far too long for the sidebar"
	w.Agent = domain.Agent{
		Kind: "claude", State: domain.AgentWorking, Since: sidebarNow.Add(-5 * time.Second),
		Tasks: []domain.Task{{Kind: "Explore", Description: "look at every single file in the repository", State: domain.AgentWorking}},
	}
	c.m.setLayout(snap)
	got := c.sidebarText()
	if got[2] != " • 1 a window with a name f… 5s" || got[3] != "   └ • look at every single fi…" {
		t.Fatalf("sidebar:\n%s", strings.Join(got, "\n"))
	}
	for y, line := range got {
		if n := len([]rune(line)); n > sidebarWidth {
			t.Errorf("row %d is %d wide: %q", y, n, line)
		}
	}
}

func TestTheSidebarShowsTheKindOfASubagentWhenThereIsRoom(t *testing.T) {
	c := sidebarClient(t, 120, 20)
	snap := c.m.layout
	snap.Windows[2].Agent = domain.Agent{
		Kind: "claude", State: domain.AgentWorking,
		Tasks: []domain.Task{{Kind: "Explore", Description: "find tests", State: domain.AgentWorking}},
	}
	c.m.setLayout(snap)
	if got := c.sidebarText()[3]; got != "   └ • find tests · Explore" {
		t.Fatalf("subagent line %q", got)
	}
}

func TestWindowsSitRightOfTheSidebar(t *testing.T) {
	c := sidebarClient(t, 120, 30)
	if got := sent[domain.SetArea](c.backend); got[len(got)-1].Size != (domain.Size{W: 120 - sidebarWidth, H: 29}) {
		t.Fatalf("area sent %v", got)
	}
	// Window 2 is at column 44 of the server's area, so on screen it is
	// past the sidebar.
	if w, ok := c.m.snap.WindowAt(sidebarWidth+44, 0); !ok || w.ID != 2 {
		t.Fatalf("window at the right of the screen: %v %v", w.ID, ok)
	}
	canvas := c.screen()
	if got := cellOf(t, canvas, 0, "╭─ 1 zsh"); got != sidebarWidth {
		t.Fatalf("window 1 is drawn at column %d, want %d", got, sidebarWidth)
	}

	// The close button of window 2 is where it is drawn.
	right := c.m.snap.Windows[3].Frame
	b, _ := buttons(right)
	c.press(b.close, 0, 0)
	if !slices.Contains(c.backend.applied, domain.Command(domain.CloseWindow{ID: 2})) {
		t.Fatalf("a click on the close button sent %v", c.backend.applied)
	}
}

func TestDragsTellTheServerWhereInItsArea(t *testing.T) {
	c := sidebarClient(t, 120, 30)
	f := c.m.snap.Windows[3].Frame // window 2, at 44 in the server's area
	c.press(f.X+5, f.Y, tea.ModCtrl)
	c.move(f.X+3, f.Y+2, tea.ModCtrl)
	got := sent[domain.PlaceWindow](c.backend)
	if len(got) == 0 || got[len(got)-1].Frame.X != 42 || got[len(got)-1].Frame.Y != 2 {
		t.Fatalf("moved to %v, want x 42 in the server's area", got)
	}
	c.release(f.X+3, f.Y+2, tea.ModCtrl)

	// Resizing by the left edge puts it at the column under the mouse.
	c.press(f.X, f.Y+5, tea.ModCtrl)
	c.move(f.X-4, f.Y+5, tea.ModCtrl)
	edges := sent[domain.ResizeWindowEdge](c.backend)
	if len(edges) == 0 || edges[len(edges)-1] != (domain.ResizeWindowEdge{ID: 2, Edge: domain.Left, Position: 40}) {
		t.Fatalf("resized with %v", edges)
	}
}

func TestAClickOnTheSidebarFocusesThatWindow(t *testing.T) {
	c := sidebarClient(t, 120, 30)
	// Row 14 is the minimized window 4, and row 12 the question of window
	// 3, under its name.
	c.press(10, 14, 0)
	c.press(20, 12, 0)
	got := sent[domain.FocusWindow](c.backend)
	if !slices.Equal(got, []domain.FocusWindow{{ID: 4}, {ID: 3}}) {
		t.Fatalf("focused %v, want windows 4 then 3", got)
	}
	// A blank row of the sidebar does nothing, nor reaches the window
	// that may be under it.
	before := len(c.backend.applied)
	c.press(5, 25, 0)
	if len(c.backend.applied) != before {
		t.Fatalf("a click on a blank row sent %v", c.backend.applied[before:])
	}
}

func TestTheSidebarKeyGivesTheWindowsItsRoom(t *testing.T) {
	c := sidebarClient(t, 120, 30)
	c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
	c.key(tea.Key{Code: 'b', Text: "b"})
	areas := sent[domain.SetArea](c.backend)
	if got := areas[len(areas)-1].Size; got.W != 120 {
		t.Fatalf("hidden sidebar left the windows %d columns", got.W)
	}
	if c.m.sessionX != 0 || c.m.snap.Windows[2].Frame.X != 0 {
		t.Fatalf("the windows should start at the left edge, at %d", c.m.snap.Windows[2].Frame.X)
	}
	if got := c.sidebarText()[0]; strings.Contains(got, "work") {
		t.Fatalf("the sidebar is still drawn: %q", got)
	}
	c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
	c.key(tea.Key{Code: 'b', Text: "b"})
	areas = sent[domain.SetArea](c.backend)
	if got := areas[len(areas)-1].Size; got.W != 120-sidebarWidth {
		t.Fatalf("shown sidebar left the windows %d columns", got.W)
	}
}

func TestANarrowScreenHidesTheSidebar(t *testing.T) {
	c := sidebarClient(t, sidebarMinScreen-1, 30)
	if c.m.sessionX != 0 {
		t.Fatal("the sidebar shows on a narrow screen")
	}
	c.send(tea.WindowSizeMsg{Width: sidebarMinScreen, Height: 30})
	areas := sent[domain.SetArea](c.backend)
	if c.m.sessionX != sidebarWidth || areas[len(areas)-1].Size.W != sidebarMinScreen-sidebarWidth {
		t.Fatalf("a wide enough screen should show it: %v", areas)
	}
}

func TestTheSidebarSettingAppliesWhenTheFileChanges(t *testing.T) {
	c := sidebarClient(t, 120, 30)
	cfg := Config{Keymap: input.DefaultKeymap(), Sidebar: false}
	c.m.configLoaded(configLoadedMsg{config: cfg})
	if c.m.sessionX != 0 {
		t.Fatal("sidebar off in the file should hide it")
	}
	// The key shows it again for this client, and a reload about
	// something else leaves it so.
	c.m.toggleSidebar()
	cfg.DimUnfocused = true
	c.m.configLoaded(configLoadedMsg{config: cfg})
	if c.m.sessionX != sidebarWidth {
		t.Fatal("a reload about something else should keep the key's choice")
	}
}

func TestSidebarAgesTickOnlyWhenTheyChange(t *testing.T) {
	c := sidebarClient(t, 120, 30)
	c.m.sidebarDue = time.Time{}
	if cmd := c.m.tickSidebar(); cmd == nil {
		t.Fatal("ages in seconds need a tick")
	}
	// Window 3 has been blocked for 40s, so its age next changes in a
	// second.
	if want := sidebarNow.Add(time.Second); !c.m.sidebarDue.Equal(want) {
		t.Fatalf("due %v, want %v", c.m.sidebarDue, want)
	}
	if cmd := c.m.tickSidebar(); cmd != nil {
		t.Fatal("a tick already waiting should not be asked for again")
	}

	// Without ages in seconds, the next is a minute boundary away.
	snap := c.m.layout
	snap.Windows = slices.DeleteFunc(slices.Clone(snap.Windows), func(w domain.WindowView) bool { return w.ID == 3 })
	c.m.setLayout(snap)
	c.m.sidebarTicked(sidebarTickMsg{due: c.m.sidebarDue})
	c.m.tickSidebar()
	if want := sidebarNow.Add(time.Minute); !c.m.sidebarDue.Equal(want) {
		t.Fatalf("due %v, want %v", c.m.sidebarDue, want)
	}
}

func TestAgeChange(t *testing.T) {
	for _, tt := range []struct{ ago, next time.Duration }{
		{0, time.Second}, {1500 * time.Millisecond, 500 * time.Millisecond},
		{90 * time.Second, 30 * time.Second}, {2 * time.Hour, time.Hour}, {50 * time.Hour, 22 * time.Hour},
	} {
		since := sidebarNow.Add(-tt.ago)
		if got := ageChange(since, sidebarNow).Sub(sidebarNow); got != tt.next {
			t.Errorf("%v ago: next change in %v, want %v", tt.ago, got, tt.next)
		}
		if agentAge(since, sidebarNow) == agentAge(since, sidebarNow.Add(tt.next)) {
			t.Errorf("%v ago: the age should read differently after %v", tt.ago, tt.next)
		}
	}
}
