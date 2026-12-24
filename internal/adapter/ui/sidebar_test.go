package ui

import (
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/theme"
)

var sidebarNow = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// sidebarSession has four windows, in draw order: a plain shell, a focused
// agent with subagents, a blocked agent and a minimized one that is done.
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
		Branch: "refactor/parser",
		Tasks: []domain.Task{
			{Kind: "Explore", Description: "find callers of Lex", State: domain.AgentIdle},
			{Kind: "Explore", Description: "read the grammar tests", State: domain.AgentBlocked, Message: "Allow go test ./...?"},
			{Kind: "general-purpose", State: domain.AgentWorking},
		},
	}
	asks := view(3, "claude", 0)
	asks.Agent = domain.Agent{Kind: "claude", State: domain.AgentBlocked, Message: "Allow rm -rf build?", Branch: "main", Since: sidebarNow.Add(-40 * time.Second)}
	hidden := view(4, "codex", 0)
	hidden.Minimized = true
	hidden.Agent = domain.Agent{Kind: "codex", State: domain.AgentIdle, Unseen: true, Since: sidebarNow.Add(-2 * time.Hour)}
	return domain.Snapshot{
		Session: 1, Name: "work", Area: domain.Rect{W: w, H: h}, Focused: 2,
		Windows: []domain.WindowView{hidden, asks, shell, coder},
	}
}

// sidebarClient shows sidebarSession beside the sidebar.
func sidebarClient(t *testing.T, w, h int) *client {
	t.Helper()
	c := sidebarlessClient(t, w, h)
	c.relayout(sidebarSession)
	// The sidebar takes room, so the server lays the windows out again.
	c.relayout(sidebarSession)
	return c
}

// relayout gives the client the server's layout for the area it last sent.
func (c *client) relayout(session func(w, h int) domain.Snapshot) {
	c.t.Helper()
	c.show(session(c.area().W, c.area().H))
}

func (c *client) focus(id domain.WindowID) {
	c.t.Helper()
	c.change(func(s *domain.Snapshot) {
		s.Focused = id
		for i := range s.Windows {
			s.Windows[i].Focused = s.Windows[i].ID == id
		}
	})
}

func agentlessSession(w, h int) domain.Snapshot {
	return withoutAgents(sidebarSession(w, h))
}

// sidebarlessClient has had no layout from the server yet.
func sidebarlessClient(t *testing.T, w, h int) *client {
	t.Helper()
	c := openClient(t, Config{Keymap: input.DefaultKeymap(), Sidebar: true}, w, h)
	c.m.now = func() time.Time { return sidebarNow }
	return c
}

func (c *client) area() domain.Size {
	c.t.Helper()
	areas := sent[domain.SetArea](c.backend)
	if len(areas) == 0 {
		c.t.Fatal("no area sent")
	}
	return areas[len(areas)-1].Size
}

func withoutAgents(s domain.Snapshot) domain.Snapshot {
	s.Windows = slices.Clone(s.Windows)
	for i := range s.Windows {
		s.Windows[i].Agent = domain.Agent{}
	}
	return s
}

// sidebarText leaves out the arrows of open headings, which nearly all are.
func (c *client) sidebarText() []string {
	var out []string
	for _, l := range c.sidebarWithArrows() {
		out = append(out, strings.TrimRight(strings.Replace(l, openArrow, " ", 1), " "))
	}
	return out
}

func (c *client) sidebarWithArrows() []string {
	canvas := c.screen()
	var out []string
	for y := range c.m.statusBarRow() {
		line := []rune(row(canvas, y))
		out = append(out, strings.TrimRight(string(line[:sidebarWidth]), " "))
	}
	return out
}

func TestTheSidebarListsAgentsAndWhatTheyDo(t *testing.T) {
	c := sidebarClient(t, 120, 20)
	// The plain shell in window 1 has no entry: the sidebar is for agents.
	want := []string{
		"",
		" work            ? 1  ✓ 1  • 1",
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
		"", "", "", "", "",
	}
	if got := c.sidebarText(); !slices.Equal(got, want) {
		t.Fatalf("sidebar:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	c.checkSidebarColors(19)
}

// checkSidebarColors checks rows 0 to height-1 are the sidebar color, with
// the focused entry, rows 3 to 7, on its focused color.
func (c *client) checkSidebarColors(height int) {
	c.t.Helper()
	canvas := c.screen()
	for y := range height {
		want := c.m.theme.SidebarBg
		if y >= 3 && y <= 7 {
			want = c.m.theme.SidebarActiveBg
		}
		for x := range sidebarWidth {
			if cell := canvas.CellAt(x, y); cell == nil || cell.Style.Bg != want {
				c.t.Fatalf("cell %d, %d has background %v, want %v", x, y, cell, want)
			}
		}
	}
}

func TestTheSidebarTakesItsThemesSidebarColors(t *testing.T) {
	c := sidebarClient(t, 120, 20)
	th, errs := theme.Parse("midnight", "base tokyo-night\nsidebar-bg #0B0C12\nsidebar-fg #DDDDDD\nsidebar-active-bg #1C1E2A\n")
	if errs != nil {
		t.Fatal(errs)
	}
	c.m.theme = th
	c.checkSidebarColors(19)
	// Row 9 names window 3, whose agent asks something.
	if cell := c.screen().CellAt(3, 9); cell.Content != "3" || cell.Style.Fg != th.SidebarFg {
		t.Fatalf("entry text %q is %v, want the sidebar's", cell.Content, cell.Style.Fg)
	}
	// The status bar keeps the bar's colors.
	if cell := c.screen().CellAt(60, 19); cell.Style.Bg != th.BarBg {
		t.Fatalf("status bar background %v, want %v", cell.Style.Bg, th.BarBg)
	}
}

func TestTheSidebarKeepsTheFocusedWindowInView(t *testing.T) {
	c := sidebarClient(t, 120, 11)
	// With focus on the first entry, the list starts at the top, past
	// the padding.
	want := []string{
		"",
		" work            ? 1  ✓ 1  • 1",
		"",
		"▌• 2 refactor parser        3m",
		"▌  ⎇ refactor/parser   working",
		"▌  ├ ✓ find callers of Lex",
		"▌  ├ ? read the grammar tests",
		"▌  └ • general-purpose",
		"",
		" +2 more",
	}
	if got := c.sidebarText(); !slices.Equal(got, want) {
		t.Fatalf("sidebar:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// Window 3 did not fit, so the list moves down to show it.
	c.focus(3)
	got := c.sidebarText()
	if got[3] != "▌? 3 claude                40s" || got[4] != "▌  ⎇ main              blocked" || got[6] != " ✓ 4 codex                  2h" {
		t.Fatalf("sidebar:\n%s", strings.Join(got, "\n"))
	}
}

func TestTheSidebarLeavesOutAnEntryThatDoesNotFitWhole(t *testing.T) {
	// Window 3's first line would fit but not its branch, so it goes
	// whole, counted with window 4.
	c := sidebarClient(t, 120, 12)
	got := c.sidebarText()
	if slices.Contains(got, " ? 3 claude                40s") || got[len(got)-1] != " +2 more" {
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
	c.show(snap)
	got := c.sidebarText()
	if got[3] != " • 1 a window with a name … 5s" || got[5] != "   └ • look at every single f…" {
		t.Fatalf("sidebar:\n%s", strings.Join(got, "\n"))
	}
	for y, line := range got {
		if n := len([]rune(line)); n > sidebarWidth {
			t.Errorf("row %d is %d wide: %q", y, n, line)
		}
	}
}

func TestTheSidebarLeavesOutTheQuestionAndCutsABranchShort(t *testing.T) {
	c := sidebarClient(t, 120, 20)
	snap := c.m.layout
	snap.Windows[2].Agent = domain.Agent{
		Kind: "claude", State: domain.AgentBlocked, Since: sidebarNow.Add(-5 * time.Second),
		Message: "Claude needs your permission to use Bash",
		Branch:  "feature/a-branch-name-longer-than-the-sidebar",
	}
	c.show(snap)
	got := c.sidebarText()[3:6]
	want := []string{
		" ? 1 zsh                    5s",
		"   ⎇ feature/a-branch… blocked",
		"",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("entry:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestTheSidebarShowsTheDirectoryWithoutABranch(t *testing.T) {
	c := sidebarClient(t, 120, 20)
	snap := c.m.layout
	for _, tc := range []struct{ dir, want string }{
		{"notes", "   notes/                 idle"},
		{"~", "   ~/                     idle"},
		{"/", "   /                      idle"},
		{"a-directory-name-longer-than-the-sidebar", "   a-directory-name-long… idle"},
		{"", "                          idle"},
	} {
		snap.Windows[2].Agent = domain.Agent{Kind: "claude", State: domain.AgentIdle, Dir: tc.dir}
		c.show(snap)
		if got := c.sidebarText()[4]; got != tc.want {
			t.Errorf("dir %q: line %q, want %q", tc.dir, got, tc.want)
		}
	}
}

func TestTheFocusedEntryDrawsWorkingMarkersAlike(t *testing.T) {
	c := sidebarClient(t, 120, 20)
	scr := c.screen()
	// Row 3 is the focused agent at work, and row 7 its working subagent.
	agent, task := scr.CellAt(1, 3), scr.CellAt(5, 7)
	if agent.Content != "•" || task.Content != "•" {
		t.Fatalf("markers %q and %q:\n%s", agent.Content, task.Content, strings.Join(c.sidebarText(), "\n"))
	}
	if task.Style.Fg != agent.Style.Fg {
		t.Fatalf("the subagent's marker is %v, want %v like its agent's", task.Style.Fg, agent.Style.Fg)
	}
}

func TestTheSidebarShowsTheAgentsStateBesideItsBranch(t *testing.T) {
	c := sidebarClient(t, 120, 20)
	th := c.m.theme
	snap := c.m.layout
	w := &snap.Windows[2] // the plain shell, unfocused
	w.Agent = domain.Agent{Kind: "claude", Branch: "main"}
	for _, tc := range []struct {
		state  domain.AgentState
		unseen bool
		failed bool
		want   color.Color
		status string
	}{
		{domain.AgentIdle, false, false, th.BarDim, "idle"},
		{domain.AgentWorking, false, false, th.Accent, "working"},
		{domain.AgentIdle, true, false, th.Success, "done"},
		{domain.AgentIdle, true, true, th.Error, "failed"},
		{domain.AgentIdle, false, true, th.Error, "failed"},
		{domain.AgentBlocked, false, false, th.Warn, "blocked"},
	} {
		w.Agent.State, w.Agent.Unseen, w.Agent.Failed = tc.state, tc.unseen, tc.failed
		c.show(snap)
		// Row 4 is the branch, under the entry's first line.
		if cell := c.screen().CellAt(3, 4); cell.Content != "⎇" || cell.Style.Fg != tc.want {
			t.Errorf("state %v unseen %v: branch %q is %v, want %v", tc.state, tc.unseen, cell.Content, cell.Style.Fg, tc.want)
		}
		if got := c.sidebarText()[4]; !strings.HasPrefix(got, "   ⎇ main ") || !strings.HasSuffix(got, " "+tc.status) {
			t.Errorf("state %v unseen %v: branch line %q, want status %q", tc.state, tc.unseen, got, tc.status)
		}
		if cell := c.screen().CellAt(sidebarWidth-2, 4); cell.Style.Fg != tc.want {
			t.Errorf("state %v unseen %v: status is %v, want %v", tc.state, tc.unseen, cell.Style.Fg, tc.want)
		}
	}
}

func TestTheSidebarTellsASubagentThatFailedFromOneThatFinished(t *testing.T) {
	c := sidebarClient(t, 120, 20)
	snap := c.m.layout
	snap.Windows[2].Agent = domain.Agent{
		Kind: "claude", State: domain.AgentWorking,
		Tasks: []domain.Task{
			{Description: "find tests", State: domain.AgentIdle, Failed: true, Message: "API overloaded"},
			{Description: "run them", State: domain.AgentIdle},
		},
	}
	c.show(snap)
	got := c.sidebarText()
	if got[5] != "   ├ ✗ find tests" || got[6] != "   └ ✓ run them" {
		t.Fatalf("subagents %q", got[5:7])
	}
	if cell := c.screen().CellAt(5, 5); cell.Style.Fg != c.m.theme.BarDim {
		t.Errorf("its marker is %v, but it is for its agent to deal with", cell.Style.Fg)
	}
}

func TestTheSidebarShowsTheKindOfASubagentWhenThereIsRoom(t *testing.T) {
	c := sidebarClient(t, 120, 20)
	snap := c.m.layout
	snap.Windows[2].Agent = domain.Agent{
		Kind: "claude", State: domain.AgentWorking,
		Tasks: []domain.Task{{Kind: "Explore", Description: "find tests", State: domain.AgentWorking}},
	}
	c.show(snap)
	if got := c.sidebarText()[5]; got != "   └ • find tests · Explore" {
		t.Fatalf("subagent line %q", got)
	}
}

func TestWindowsSitRightOfTheSidebar(t *testing.T) {
	c := sidebarClient(t, 120, 30)
	if got := sent[domain.SetArea](c.backend); got[len(got)-1].Size != (domain.Size{W: 120 - sidebarSpace, H: 29}) {
		t.Fatalf("area sent %v", got)
	}
	// Window 2 is at column 44 of the server's area, past the sidebar on screen.
	if w, ok := c.m.snap.WindowAt(sidebarSpace+44, 0); !ok || w.ID != 2 {
		t.Fatalf("window at the right of the screen: %v %v", w.ID, ok)
	}
	canvas := c.screen()
	if got := cellOf(t, canvas, 0, "╭─ 1 zsh"); got != sidebarSpace {
		t.Fatalf("window 1 is drawn at column %d, want %d", got, sidebarSpace)
	}

	// The gap beside the sidebar has neither its color nor a frame, and a
	// click there does nothing.
	for y := range 29 {
		if cell := canvas.CellAt(sidebarWidth, y); cell.Content != " " || cell.Style.Bg != nil {
			t.Fatalf("row %d of the gap has %+v, want a blank cell", y, cell)
		}
	}
	before := len(c.backend.applied)
	c.press(sidebarWidth, 12, 0)
	if len(c.backend.applied) != before {
		t.Fatalf("a click in the gap sent %v", c.backend.applied[before:])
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
	// Row 12 is the minimized window 4, and row 10 window 3's branch.
	c.press(10, 12, 0)
	c.press(20, 10, 0)
	got := sent[domain.FocusWindow](c.backend)
	if !slices.Equal(got, []domain.FocusWindow{{ID: 4}, {ID: 3}}) {
		t.Fatalf("focused %v, want windows 4 then 3", got)
	}
	// A blank row does nothing, nor reaches a window under it.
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
	c.relayout(sidebarSession)
	if c.m.sessionX != 0 || c.m.snap.Windows[2].Frame.X != 0 {
		t.Fatalf("the windows should start at the left edge, at %d", c.m.snap.Windows[2].Frame.X)
	}
	if got := c.sidebarText()[sidebarPadTop]; strings.Contains(got, "work") {
		t.Fatalf("the sidebar is still drawn: %q", got)
	}
	c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
	c.key(tea.Key{Code: 'b', Text: "b"})
	areas = sent[domain.SetArea](c.backend)
	if got := areas[len(areas)-1].Size; got.W != 120-sidebarSpace {
		t.Fatalf("shown sidebar left the windows %d columns", got.W)
	}
}

func TestANarrowScreenHidesTheSidebar(t *testing.T) {
	c := sidebarClient(t, sidebarMinScreen-1, 30)
	if c.m.sessionX != 0 {
		t.Fatal("the sidebar shows on a narrow screen")
	}
	c.send(tea.WindowSizeMsg{Width: sidebarMinScreen, Height: 30})
	c.relayout(sidebarSession)
	areas := sent[domain.SetArea](c.backend)
	if c.m.sessionX != sidebarSpace || areas[len(areas)-1].Size.W != sidebarMinScreen-sidebarSpace {
		t.Fatalf("a wide enough screen should show it: %v", areas)
	}
}

func TestTheSidebarSettingAppliesWhenTheFileChanges(t *testing.T) {
	c := sidebarClient(t, 120, 30)
	cfg := Config{Keymap: input.DefaultKeymap(), Sidebar: false}
	c.m.configLoaded(configLoadedMsg{config: cfg})
	c.relayout(sidebarSession)
	if c.m.sessionX != 0 {
		t.Fatal("sidebar off in the file should hide it")
	}
	if got := c.area(); got.W != 120 {
		t.Fatalf("hiding the sidebar left the windows %d columns", got.W)
	}
	// The key shows it again, and a reload about something else leaves it so.
	c.m.toggleSidebar()
	c.relayout(sidebarSession)
	cfg.DimUnfocused = true
	c.m.configLoaded(configLoadedMsg{config: cfg})
	if c.m.sessionX != sidebarSpace {
		t.Fatal("a reload about something else should keep the key's choice")
	}
	if got := c.area(); got.W != 120-sidebarSpace {
		t.Fatalf("showing the sidebar left the windows %d columns", got.W)
	}
}

func TestSidebarAgesTickOnlyWhenTheyChange(t *testing.T) {
	c := sidebarClient(t, 120, 30)
	c.m.sidebarDue = time.Time{}
	if cmd := c.m.tickSidebar(); cmd == nil {
		t.Fatal("ages in seconds need a tick")
	}
	// Window 3 has been blocked for 40s, so its age changes in a second.
	if want := sidebarNow.Add(time.Second); !c.m.sidebarDue.Equal(want) {
		t.Fatalf("due %v, want %v", c.m.sidebarDue, want)
	}
	if cmd := c.m.tickSidebar(); cmd != nil {
		t.Fatal("a tick already waiting should not be asked for again")
	}

	// Without ages in seconds, the next is a minute boundary away.
	snap := c.m.layout
	snap.Windows = slices.DeleteFunc(slices.Clone(snap.Windows), func(w domain.WindowView) bool { return w.ID == 3 })
	c.show(snap)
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

func TestASessionWithoutAgentsHasNoSidebar(t *testing.T) {
	c := sidebarlessClient(t, 120, 30)
	if got := c.area(); got != (domain.Size{W: 120, H: 29}) {
		t.Fatalf("area sent %v, want the whole screen", got)
	}
	c.show(withoutAgents(sidebarSession(120, 29)))
	if c.m.sessionX != 0 || c.m.snap.Windows[2].Frame.X != 0 {
		t.Fatalf("the windows should start at the left edge, at %d", c.m.snap.Windows[2].Frame.X)
	}
	if n := len(sent[domain.SetArea](c.backend)); n != 1 {
		t.Fatalf("the area should be sent once, not %d times", n)
	}
	if got := cellOf(t, c.screen(), 0, "╭─ 1 zsh"); got != 0 {
		t.Fatalf("window 1 is drawn at column %d, want 0", got)
	}
}

func TestTheSidebarComesWithTheFirstAgentAndGoesWithTheLast(t *testing.T) {
	c := sidebarlessClient(t, 120, 30)
	c.relayout(agentlessSession)

	// An agent starts, so the windows are asked to make room for the sidebar.
	c.relayout(sidebarSession)
	if got := c.area(); got != (domain.Size{W: 120 - sidebarSpace, H: 29}) {
		t.Fatalf("area sent %v, want what the sidebar leaves", got)
	}
	// Until the server lays them out, the windows stay put rather than reach
	// past the right edge.
	if got := c.sidebarText()[sidebarPadTop]; strings.Contains(got, "work") {
		t.Fatalf("the sidebar came out before the windows made room: %q", got)
	}
	if got := cellOf(t, c.screen(), 0, "╭─ 2 refactor parser"); got != 60 {
		t.Fatalf("window 2 is drawn at column %d, want 60 until the server answers", got)
	}
	c.relayout(sidebarSession)
	if got := c.sidebarText()[3]; got != "▌• 2 refactor parser        3m" {
		t.Fatalf("sidebar:\n%s", strings.Join(c.sidebarText(), "\n"))
	}
	if got := cellOf(t, c.screen(), 0, "╭─ 1 zsh"); got != sidebarSpace {
		t.Fatalf("window 1 is drawn at column %d, want %d", got, sidebarSpace)
	}
	if got := cellOf(t, c.screen(), 0, "╭─ 2 refactor parser"); got != sidebarSpace+44 {
		t.Fatalf("window 2 is drawn at column %d, want %d", got, sidebarSpace+44)
	}

	// Agents coming and going while others run leave the area alone.
	areas := len(sent[domain.SetArea](c.backend))
	snap := sidebarSession(c.area().W, c.area().H)
	snap.Windows[0].Agent = domain.Agent{}
	c.show(snap)
	if n := len(sent[domain.SetArea](c.backend)); n != areas || c.m.sessionX != sidebarSpace {
		t.Fatalf("an agent going while others run moved the session to %d and sent %d areas", c.m.sessionX, n-areas)
	}

	// The last agent goes, and so does the sidebar once the windows have the
	// width back.
	c.show(withoutAgents(snap))
	if got := c.area(); got != (domain.Size{W: 120, H: 29}) {
		t.Fatalf("area sent %v, want the whole screen", got)
	}
	if got := cellOf(t, c.screen(), 0, "╭─ 1 zsh"); got != sidebarSpace {
		t.Fatalf("window 1 is drawn at column %d, want %d until the server answers", got, sidebarSpace)
	}
	c.relayout(agentlessSession)
	if got := c.sidebarText()[sidebarPadTop]; strings.Contains(got, "work") {
		t.Fatalf("the sidebar is still drawn: %q", got)
	}
	if got := cellOf(t, c.screen(), 0, "╭─ 1 zsh"); got != 0 {
		t.Fatalf("window 1 is drawn at column %d, want 0", got)
	}
}

func TestTheSidebarComesOutWhenTheServerKeepsAnotherClientsArea(t *testing.T) {
	c := sidebarlessClient(t, 120, 30)
	c.relayout(agentlessSession)
	// The server lays the session out for another, more recent client, so no
	// layout comes for this one's new area.
	c.show(sidebarSession(120, 29))
	stale := c.m.placings
	c.show(withoutAgents(sidebarSession(120, 29)))
	c.show(sidebarSession(120, 29))
	c.send(placeTimeoutMsg{n: stale})
	if c.m.sessionX != 0 {
		t.Fatal("a timeout for an earlier wait moved the windows")
	}
	c.send(placeTimeoutMsg{n: c.m.placings})
	if c.m.sessionX != sidebarSpace {
		t.Fatal("the sidebar should come out once the wait is over")
	}
	if got := c.sidebarText()[3]; got != "▌• 2 refactor parser        3m" {
		t.Fatalf("sidebar:\n%s", strings.Join(c.sidebarText(), "\n"))
	}
}

func TestTheSidebarKeySaysWhenItWillShow(t *testing.T) {
	c := sidebarlessClient(t, 120, 30)
	c.show(withoutAgents(sidebarSession(120, 29)))
	for range 2 {
		c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
		c.key(tea.Key{Code: 'b', Text: "b"})
	}
	if c.m.info != "the sidebar shows while agents run" {
		t.Fatalf("info %q", c.m.info)
	}
	if c.m.sessionX != 0 {
		t.Fatal("the sidebar shows without agents")
	}
}

// elsewhere has agents in sessions 2 and 3, and the agents of session 1,
// which the sidebar already shows from its layout.
func elsewhere() []domain.WindowInfo {
	at := func(a domain.Agent, ago time.Duration) domain.Agent {
		a.Since = sidebarNow.Add(-ago)
		return a
	}
	return []domain.WindowInfo{
		agentIn(1, "work", 2, 2, working),
		agentIn(2, "play", 1, 5, at(domain.Agent{
			Kind: "claude", State: domain.AgentWorking, Branch: "fix/login",
			Tasks: []domain.Task{{Kind: "Explore", Description: "map the auth flow", State: domain.AgentWorking}},
		}, 5*time.Minute)),
		agentIn(2, "play", 3, 7, at(idle, time.Hour)),
		agentIn(3, "ops", 2, 9, at(blocked, 20*time.Second)),
	}
}

func TestTheSidebarListsAgentsInOtherSessions(t *testing.T) {
	c := sidebarClient(t, 120, 30)
	c.send(eventMsg{event: domain.AgentsChanged{Agents: elsewhere()}})
	got := c.sidebarText()
	// After the session's own entries, each other session gets a heading
	// and its agents in the order of their numbers, each in full as in its
	// own session.
	want := []string{
		"",
		" play                      • 1",
		"",
		" • 1 claude                 5m",
		"   ⎇ fix/login         working",
		"   └ • map the auth flow",
		"",
		" ○ 3 claude                 1h",
		"                          idle",
		"",
		" ops                       ? 1",
		"",
		" ? 2 claude                20s",
		"                       blocked",
	}
	at := slices.Index(got, " play                      • 1") - 1
	if at < 0 || !slices.Equal(got[at:at+len(want)], want) {
		t.Fatalf("sidebar:\n%s", strings.Join(got, "\n"))
	}

	// A click on a heading goes to that session, and on an agent to its
	// window.
	c.press(5, at+10, 0)
	c.release(5, at+10, 0)
	c.press(5, at+12, 0)
	c.press(5, at+7, 0)
	if got := sent[domain.SwitchSession](c.backend); !slices.Equal(got, []domain.SwitchSession{{ID: 3}}) {
		t.Fatalf("switched to %v, want session 3", got)
	}
	want2 := []domain.ShowWindow{{Session: 3, Window: 2}, {Session: 2, Window: 3}}
	if got := sent[domain.ShowWindow](c.backend); !slices.Equal(got, want2) {
		t.Fatalf("showed %v, want %v", got, want2)
	}
}

func TestOtherSessionsGiveWayWhenTheSidebarIsFull(t *testing.T) {
	c := sidebarClient(t, 120, 26)
	c.send(eventMsg{event: domain.AgentsChanged{Agents: elsewhere()}})
	got := c.sidebarText()
	// The session's own entries and session 2's fill the rows. Session 3's
	// heading does not fit, so its agent is left out with it rather than
	// shown under session 2's.
	if got[len(got)-4] != " ○ 3 claude                 1h" || got[len(got)-2] != "" || got[len(got)-1] != " +1 more" {
		t.Fatalf("sidebar:\n%s", strings.Join(got, "\n"))
	}
}

func TestAgentsInOtherSessionsBringTheSidebar(t *testing.T) {
	c := sidebarlessClient(t, 120, 30)
	c.relayout(agentlessSession)

	c.send(eventMsg{event: domain.AgentsChanged{Agents: elsewhere()[1:]}})
	if got := c.area(); got != (domain.Size{W: 120 - sidebarSpace, H: 29}) {
		t.Fatalf("area sent %v, want what the sidebar leaves", got)
	}
	c.relayout(agentlessSession)
	// The session in front has no agent, so only session 2 is listed.
	if got := c.sidebarText(); got[1] != " play                      • 1" {
		t.Fatalf("sidebar:\n%s", strings.Join(got, "\n"))
	}
	// Their ages tick too: session 3's agent has asked for 20s.
	c.m.sidebarDue = time.Time{}
	c.m.tickSidebar()
	if want := sidebarNow.Add(time.Second); !c.m.sidebarDue.Equal(want) {
		t.Fatalf("due %v, want %v", c.m.sidebarDue, want)
	}

	c.send(eventMsg{event: domain.AgentsChanged{}})
	if got := c.area(); got != (domain.Size{W: 120, H: 29}) {
		t.Fatalf("area sent %v, want the whole screen once the agents are gone", got)
	}
}

func TestTheSidebarLeavesNoHeadingWithoutItsAgents(t *testing.T) {
	// Session 3's heading would fit on the last row but its agent not.
	c := sidebarClient(t, 120, 17)
	c.send(eventMsg{event: domain.AgentsChanged{Agents: elsewhere()}})
	got := c.sidebarText()
	if slices.Contains(got, " ops                       ? 1") || got[len(got)-1] != " +3 more" {
		t.Fatalf("sidebar:\n%s", strings.Join(got, "\n"))
	}
}

func TestTheSidebarLeavesNoHeadingWithoutItsAgentsAtAnyHeight(t *testing.T) {
	for _, tc := range []struct {
		name   string
		client func(t *testing.T, h int) *client
	}{
		{"with agents in front", func(t *testing.T, h int) *client {
			c := sidebarClient(t, 120, h)
			c.send(eventMsg{event: domain.AgentsChanged{Agents: elsewhere()}})
			return c
		}},
		{"with none in front", func(t *testing.T, h int) *client {
			c := sidebarlessClient(t, 120, h)
			c.relayout(agentlessSession)
			c.send(eventMsg{event: domain.AgentsChanged{Agents: elsewhere()[1:]}})
			c.relayout(agentlessSession)
			return c
		}},
	} {
		for h := 4; h <= 32; h++ {
			c := tc.client(t, h)
			v := c.m.sidebarLayout()
			for y, to := range v.rows {
				if to.window != 0 {
					continue
				}
				// A heading's first agent is past a blank line.
				if under, ok := v.rows[y+2]; !ok || under.session != to.session || under.window == 0 {
					t.Errorf("%s, %d rows: the heading on row %d has no agent under it:\n%s", tc.name, h, y, strings.Join(c.sidebarText(), "\n"))
				}
			}
		}
	}
}

// inSession2 is sidebarSession as session 2, between sessions 1 and 3.
func inSession2(w, h int) domain.Snapshot {
	s := sidebarSession(w, h)
	s.Session = 2
	return s
}

func around() []domain.WindowInfo {
	return []domain.WindowInfo{
		agentIn(1, "docs", 1, 11, working),
		agentIn(3, "ops", 2, 12, blocked),
	}
}

func TestTheSidebarKeepsSessionsInTheOrderOfTheirNumbers(t *testing.T) {
	c := sidebarlessClient(t, 120, 40)
	c.relayout(inSession2)
	c.relayout(inSession2)
	c.send(eventMsg{event: domain.AgentsChanged{Agents: around()}})
	got := c.sidebarText()
	want := []string{
		"",
		" docs                      • 1",
		"",
		" • 1 claude",
		"                       working",
		"",
		" work            ? 1  ✓ 1  • 1",
		"",
		"▌• 2 refactor parser        3m",
	}
	if !slices.Equal(got[:len(want)], want) {
		t.Fatalf("sidebar:\n%s", strings.Join(got, "\n"))
	}
	ops := slices.Index(got, " ops                       ? 1")
	if ops < 0 || got[ops-1] != "" || got[ops+2] != " ? 2 claude" {
		t.Fatalf("session 3 should come last:\n%s", strings.Join(got, "\n"))
	}

	// A click on the session's own heading does nothing.
	c.press(5, 6, 0)
	c.release(5, 6, 0)
	if len(sent[domain.FocusWindow](c.backend)) > 0 || len(sent[domain.SwitchSession](c.backend)) > 0 {
		t.Fatalf("applied %v, want nothing", c.backend.applied)
	}
}

func TestTheSidebarKeepsTheFocusedWindowInViewUnderItsHeading(t *testing.T) {
	c := sidebarlessClient(t, 120, 10)
	c.relayout(inSession2)
	c.relayout(inSession2)
	c.send(eventMsg{event: domain.AgentsChanged{Agents: around()}})
	c.focus(4)
	// Session 1 and the entry at the top of session 2 make way, but the
	// heading of window 4's session stays.
	got := c.sidebarText()
	if got[1] != " work            ? 1  ✓ 1  • 1" || got[3] != " ? 3 claude                40s" || got[6] != "▌✓ 4 codex                  2h" || got[len(got)-1] != " +3 more" {
		t.Fatalf("sidebar:\n%s", strings.Join(got, "\n"))
	}
}
