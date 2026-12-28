package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestAScrolledViewStaysOnItsLines(t *testing.T) {
	t.Parallel()
	wheel := func(c *client, b tea.MouseButton) {
		c.send(tea.MouseWheelMsg{X: testWindow.X + 2, Y: testWindow.Y + 2, Button: b})
	}
	full := domain.PaneState{Scrollback: 100, Dropped: 50}
	for _, tc := range []struct {
		name string
		// then is the pane's state later on.
		then         domain.PaneState
		top, scrolls int
	}{
		{"more history", domain.PaneState{Scrollback: 110, Dropped: 50}, 147, 13},
		{"a full history", domain.PaneState{Scrollback: 100, Dropped: 60}, 147, 13},
		{"its lines are gone", domain.PaneState{Scrollback: 100, Dropped: 200}, 200, 100},
		{"cleared", domain.PaneState{Dropped: 150}, domain.Live, 0},
		{"a full-screen program", domain.PaneState{Scrollback: 100, Dropped: 50, AltScreen: true}, domain.Live, 0},
		{"another server", domain.PaneState{Scrollback: 3}, domain.Live, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newClient(t)
			c.backend.states[1] = full
			wheel(c, tea.MouseWheelUp)
			if got := c.m.topOf(1); got != 147 {
				t.Fatalf("scrolled to line %d", got)
			}
			c.backend.states[1] = tc.then
			c.m.clampTops()
			if top, scrolls := c.m.topOf(1), c.m.scrolled(1); top != tc.top || scrolls != tc.scrolls {
				t.Errorf("at line %d, %d up, want %d, %d", top, scrolls, tc.top, tc.scrolls)
			}
		})
	}

	c := newClient(t)
	c.backend.states[1] = full
	wheel(c, tea.MouseWheelUp)
	wheel(c, tea.MouseWheelDown)
	if got := c.m.topOf(1); got != domain.Live {
		t.Errorf("back at the bottom, it is held at line %d", got)
	}
}

func TestAViewHeldAtTheBottomStaysThere(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.backend.states[1] = domain.PaneState{Scrollback: 5}
	c.m.setTop(1, 5)
	c.m.clampTops()
	if c.m.topOf(1) != 5 || c.m.scrolled(1) != 0 {
		t.Errorf("at line %d, %d up", c.m.topOf(1), c.m.scrolled(1))
	}
}

// A slow machine still shows line 90 where line 91 was asked for.
func TestASelectionIsDrawnOverItsTextOnALateScreen(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	w := c.m.snap.Windows[0]
	c.m.selection = &selection{window: 1, pane: 1, content: w.Content, top: 91, head: domain.Point{X: 3}}
	canvas := lipgloss.NewCanvas(100, 30)
	drawn := func(y int) bool {
		cell := canvas.CellAt(w.Content.X, w.Content.Y+y)
		return cell != nil && cell.Style.Bg != nil
	}
	for y := range 3 {
		canvas.SetCell(w.Content.X, w.Content.Y+y, &uv.Cell{Content: "x", Width: 1})
	}
	c.m.drawSelection(canvas, w, domain.Grid{Top: 90})
	if drawn(0) || !drawn(1) || drawn(2) {
		t.Errorf("highlighted rows: %v %v %v, want only the second", drawn(0), drawn(1), drawn(2))
	}
}
