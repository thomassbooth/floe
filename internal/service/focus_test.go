package service

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestServiceMovesFocus(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.SplitWindow{Dir: domain.Right})
	c.layoutUntil(windows(2))

	c.apply(domain.FocusDirection{Dir: domain.Left})
	if snap := c.layout(); snap.Focused != 1 {
		t.Fatalf("focus = %d, want 1", snap.Focused)
	}

	c.apply(domain.FocusWindow{ID: 2})
	if snap := c.layout(); snap.Focused != 2 {
		t.Fatalf("focus = %d, want 2", snap.Focused)
	}
}

func TestServiceSkipsLayoutWhenFocusCannotMove(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()

	// Nothing to the left: no new layout. The resize afterwards proves the
	// next layout belongs to it rather than to the focus command.
	c.apply(domain.FocusDirection{Dir: domain.Left})
	c.apply(domain.SetArea{Size: domain.Size{W: 60, H: 20}})
	if snap := c.layout(); snap.Area.W != 60 {
		t.Fatalf("expected only the resize layout, got %+v", snap)
	}
}

func TestServiceMovesFocusFromAGivenWindow(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	c.apply(domain.SplitWindow{Dir: domain.Right})
	c.apply(domain.SplitWindow{Dir: domain.Down})
	c.layoutUntil(windows(3))

	// Window 1 has focus and nothing above it, but window 3 has window 2
	// above it.
	c.apply(domain.FocusWindow{ID: 1})
	c.layoutUntil(func(s domain.Snapshot) bool { return s.Focused == 1 })
	c.apply(domain.FocusDirection{ID: 3, Dir: domain.Up})
	if snap := c.layout(); snap.Focused != 2 {
		t.Fatalf("focus = %d, want 2", snap.Focused)
	}
}
