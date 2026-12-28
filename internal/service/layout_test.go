package service

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestServiceSplitResizesExistingPanes(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()

	c.apply(domain.SplitWindow{Dir: domain.Right})
	snap := c.layoutUntil(windows(2))
	if snap.Focused != 2 {
		t.Fatalf("unexpected snapshot %+v", snap)
	}
	if got := h.host.size(1); got != (domain.Size{W: 39, H: 22}) {
		t.Fatalf("pane 1 resized to %+v", got)
	}
	if got := h.host.size(2); got != (domain.Size{W: 38, H: 22}) {
		t.Fatalf("pane 2 spawned at %+v", got)
	}

	c.apply(domain.SetArea{Size: domain.Size{W: 100, H: 30}})
	c.layoutUntil(func(s domain.Snapshot) bool { return s.Area.W == 100 })
	if got := h.host.size(2); got != (domain.Size{W: 48, H: 28}) {
		t.Fatalf("pane 2 resized to %+v", got)
	}
}

func TestServiceKeyboardResizeShrinksFocusedWindow(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.SplitWindow{Dir: domain.Right})
	c.layoutUntil(windows(2))

	c.apply(domain.ResizeWindow{Dir: domain.Left, Amount: 10})
	snap := c.layout()
	if w := snap.Windows[1].Frame.W; w != 30 {
		t.Fatalf("window 2 width = %d, want 30", w)
	}
	if got := h.host.size(2); got != (domain.Size{W: 28, H: 22}) {
		t.Fatalf("pane 2 resized to %+v", got)
	}
}

func TestServicePlacesAndResizesWindowsByEdge(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()

	c.apply(domain.PlaceWindow{ID: 1, Frame: domain.Rect{X: 10, Y: 2, W: 40, H: 12}})
	if snap := c.layout(); snap.Windows[0].Frame != (domain.Rect{X: 10, Y: 2, W: 40, H: 12}) {
		t.Fatalf("frame = %+v", snap.Windows[0].Frame)
	}
	if got := h.host.size(1); got != (domain.Size{W: 38, H: 10}) {
		t.Fatalf("pane resized to %+v", got)
	}

	c.apply(domain.ResizeWindowEdge{ID: 1, Edge: domain.Right, Position: 70})
	if snap := c.layout(); snap.Windows[0].Frame.W != 60 {
		t.Fatalf("frame = %+v", snap.Windows[0].Frame)
	}
	if got := h.host.size(1); got != (domain.Size{W: 58, H: 10}) {
		t.Fatalf("pane resized to %+v", got)
	}
}

func TestServiceTogglesMaximize(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.SplitWindow{Dir: domain.Right})
	c.layoutUntil(windows(2))

	c.apply(domain.ToggleMaximize{})
	snap := c.layout()
	if w := snap.Windows[1]; !w.Maximized || w.Frame.W != 80 {
		t.Fatalf("window = %+v", w)
	}
	if got := h.host.size(2); got != (domain.Size{W: 78, H: 22}) {
		t.Fatalf("pane resized to %+v", got)
	}

	c.apply(domain.ToggleMaximize{ID: 2})
	if w := c.layout().Windows[1]; w.Maximized || w.Frame.W != 40 {
		t.Fatalf("window = %+v", w)
	}
}

func TestServiceSnapsAndTidies(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.NewWindow{Frame: domain.Rect{X: 20, Y: 6, W: 40, H: 12}})
	c.layoutUntil(windows(2))

	c.apply(domain.SnapWindow{ID: 2, Zone: domain.ZoneRight})
	snap := c.layout()
	if w := snap.Windows[1]; w.Frame != (domain.Rect{X: 40, W: 40, H: 24}) || w.Restore.W != 40 {
		t.Fatalf("snapped window = %+v", w)
	}
	if got := h.host.size(2); got != (domain.Size{W: 38, H: 22}) {
		t.Fatalf("pane resized to %+v", got)
	}

	c.apply(domain.Tidy{})
	snap = c.layout()
	if snap.Windows[0].Frame != (domain.Rect{W: 41, H: 24}) {
		t.Fatalf("window 1 should take the left half, got %+v", snap.Windows[0].Frame)
	}
	if got := h.host.size(1); got != (domain.Size{W: 39, H: 22}) {
		t.Fatalf("pane 1 resized to %+v", got)
	}
}

func TestServiceMovesAndCyclesWindows(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.NewWindow{Frame: domain.Rect{X: 20, Y: 6, W: 40, H: 12}})
	c.layoutUntil(windows(2))

	c.apply(domain.MoveWindow{Dir: domain.Right, Amount: 2})
	if w := c.layout().Windows[1]; w.Frame.X != 22 {
		t.Fatalf("window 2 = %+v", w.Frame)
	}
	c.apply(domain.CycleFocus{Delta: 1})
	if snap := c.layout(); snap.Focused != 1 {
		t.Fatalf("focus = %d, want 1", snap.Focused)
	}
}

func TestServiceResizesMovesAndPinsAGivenWindow(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.NewWindow{Frame: domain.Rect{X: 20, Y: 6, W: 40, H: 12}})
	c.layoutUntil(windows(2))

	// Window 2 has focus throughout; every command is for window 1.
	win := func(s domain.Snapshot, id domain.WindowID) domain.WindowView {
		for _, w := range s.Windows {
			if w.ID == id {
				return w
			}
		}
		t.Fatalf("no window %d in %+v", id, s)
		return domain.WindowView{}
	}
	c.apply(domain.ResizeWindow{ID: 1, Dir: domain.Left, Amount: 10})
	if w := win(c.layout(), 1); w.Frame.W != 70 {
		t.Fatalf("window 1 = %+v, want 70 wide", w.Frame)
	}
	c.apply(domain.MoveWindow{ID: 1, Dir: domain.Right, Amount: 4})
	if w := win(c.layout(), 1); w.Frame.X != 4 {
		t.Fatalf("window 1 = %+v, want moved to x 4", w.Frame)
	}
	c.apply(domain.TogglePin{ID: 1})
	snap := c.layout()
	if !win(snap, 1).Pinned || win(snap, 2).Pinned {
		t.Fatalf("only window 1 should be pinned: %+v", snap.Windows)
	}
	if snap.Focused != 2 {
		t.Fatalf("focus = %d, want it left on window 2", snap.Focused)
	}
}
