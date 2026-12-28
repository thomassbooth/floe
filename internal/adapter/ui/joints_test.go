package ui

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// tiled shows four windows that share the borders between them, as tidying
// leaves them: 1 and 2 above 3 and 4. Window 1 has focus and is on top.
func tiled(t *testing.T, edit func(ws map[domain.WindowID]*domain.WindowView)) *client {
	t.Helper()
	c := newClient(t)
	c.change(func(s *domain.Snapshot) {
		area := s.Area
		frames := domain.Tile(4, area)
		ws := map[domain.WindowID]*domain.WindowView{}
		for i, f := range frames {
			id := domain.WindowID(i + 1)
			ws[id] = &domain.WindowView{ID: id, Pane: domain.PaneID(id), Title: "sh", Frame: f, Content: f.Inset(domain.FrameInset)}
		}
		ws[1].Focused = true
		if edit != nil {
			edit(ws)
		}
		s.Windows = []domain.WindowView{*ws[4], *ws[3], *ws[2], *ws[1]}
	})
	return c
}

// shared is the column and the row of the borders that the four share.
func shared(area domain.Rect) (x, y int) {
	first := domain.Tile(4, area)[0]
	return first.Right() - 1, first.Bottom() - 1
}

func TestWindowsThatShareABorderGetOneLine(t *testing.T) {
	t.Parallel()
	c := tiled(t, nil)
	scr := c.screen()
	area := c.m.snap.Area
	midX, midY := shared(area)
	for _, tt := range []struct {
		name string
		x, y int
		want string
	}{
		{"the corner of the screen", 0, 0, "╭"},
		{"where the top windows part", midX, 0, "┬"},
		{"where the left windows part", 0, midY, "├"},
		{"where all four meet", midX, midY, "┼"},
		{"where the right windows part", area.W - 1, midY, "┤"},
		{"where the bottom windows part", midX, area.H - 1, "┴"},
		{"between the top windows", midX, 3, "│"},
	} {
		if got := scr.CellAt(tt.x, tt.y).Content; got != tt.want {
			t.Errorf("%s is %q, want %q\n%s", tt.name, got, tt.want, row(scr, tt.y))
		}
	}
	if got := strings.Count(row(scr, midY), " sh "); got != 2 {
		t.Errorf("the windows below should keep their titles on the border they share: %q", row(scr, midY))
	}
}

func TestASharedBorderHasTheColorOfFocusWhereEitherWindowHasIt(t *testing.T) {
	t.Parallel()
	c := tiled(t, nil)
	scr := c.screen()
	area := c.m.snap.Area
	midX, midY := shared(area)
	accent, plain := c.m.theme.Accent, c.m.theme.Border
	for _, tt := range []struct {
		name string
		x, y int
		want any
	}{
		{"beside the focused window", midX, 3, accent},
		{"below the focused window", midX - 3, midY, accent},
		{"where all four meet", midX, midY, accent},
		{"between the windows below", midX, midY + 3, plain},
		{"below the window beside it", midX + 20, midY, plain},
	} {
		if got := scr.CellAt(tt.x, tt.y).Style.Fg; got != tt.want {
			t.Errorf("%s the border is %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestAWindowOverASharedBorderHidesWhereItBranched(t *testing.T) {
	t.Parallel()
	c := tiled(t, func(ws map[domain.WindowID]*domain.WindowView) {
		// Maximized, window 1 covers the others and every border between them.
		ws[1].Frame = domain.Rect{W: 100, H: 29}
		ws[1].Content = ws[1].Frame.Inset(domain.FrameInset)
	})
	scr := c.screen()
	for _, y := range []int{0, 28} {
		if got := row(scr, y); strings.ContainsAny(got, "┬┴┼├┤") {
			t.Errorf("row %d shows a border that is under the window: %q", y, got)
		}
	}
	if got := scr.CellAt(0, 14).Content; got != "│" {
		t.Errorf("the left border is %q where the windows under it part", got)
	}
}

func TestBordersThatOnlyCrossDoNotJoin(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	withOtherWindow(c, domain.Agent{})
	c.change(func(s *domain.Snapshot) {
		// Window 2 is under window 1, whose left border goes across its top one.
		s.Windows[1].Frame = domain.Rect{X: testWindow.X - 5, Y: testWindow.Y + 3, W: 30, H: 8}
		s.Windows[0], s.Windows[1] = s.Windows[1], s.Windows[0]
	})
	scr := c.screen()
	if got := scr.CellAt(testWindow.X, testWindow.Y+3).Content; got != "│" {
		t.Errorf("where the borders cross is %q, want the border of the window on top", got)
	}
}

func TestAnAgentThatAsksSaysSoInItsTitleAloneOverASharedBorder(t *testing.T) {
	t.Parallel()
	c := tiled(t, func(ws map[domain.WindowID]*domain.WindowView) {
		ws[2].Agent, ws[4].Agent = blocked, blocked
	})
	scr := c.screen()
	area := c.m.snap.Area
	_, midY := shared(area)
	if got := row(scr, midY); strings.Contains(got, "waiting") {
		t.Errorf("the border shared with the window below says %q", got)
	}
	if got := row(scr, 0); !strings.Contains(got, "? ") {
		t.Errorf("the title should say that the agent asks: %q", got)
	}
	if got := row(scr, area.H-1); !strings.Contains(got, "waiting") {
		t.Errorf("a border of its own should still say that the agent waits: %q", got)
	}
}

func TestATitleOnASharedBorderIsItsWindowsToClick(t *testing.T) {
	t.Parallel()
	c := tiled(t, nil)
	area := c.m.snap.Area
	_, midY := shared(area)
	if got, ok := c.m.targetAt(4, midY); !ok || got.window.ID != 3 || got.part != partTitle {
		t.Errorf("the title of window 3 is window %d, part %d", got.window.ID, got.part)
	}
	if got, ok := c.m.targetAt(30, midY); !ok || got.window.ID != 1 || got.part != partEdge {
		t.Errorf("the line beside the title is window %d, part %d, want the edge of window 1", got.window.ID, got.part)
	}
}
