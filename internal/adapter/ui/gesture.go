package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// gesture is what a mouse press began, which gets the mouse until a button is
// let go: feeding a window's program (capture), selecting text (selecting),
// moving or resizing a window (drag) or reordering the sidebar's sessions
// (sessionDrag).
type gesture interface {
	motion(m *Model, mouse tea.Mouse)
	// release ends the gesture, which the model has already let go of.
	release(m *Model, mouse tea.Mouse) tea.Cmd
	// cancel reports whether escape, or another press, gives the gesture up.
	cancel() bool
}

// begin starts g in place of a gesture whose release never came. A capture
// stays, so that the program told of its press also hears of the release.
func (m *Model) begin(g gesture) {
	_, held := m.gesture.(*capture)
	if _, again := g.(*capture); held && !again {
		return
	}
	m.gesture = g
}

func (m *Model) cancelGesture() bool {
	if m.gesture == nil || !m.gesture.cancel() {
		return false
	}
	m.gesture = nil
	return true
}

func (m *Model) mouseMotion(msg tea.MouseMotionMsg) {
	if m.gesture != nil {
		m.gesture.motion(m, msg.Mouse())
	}
}

func (m *Model) mouseRelease(msg tea.MouseReleaseMsg) tea.Cmd {
	g := m.gesture
	if g == nil {
		return nil
	}
	m.gesture = nil
	return g.release(m, msg.Mouse())
}

func (m Model) windowDrag() (*drag, bool) {
	d, ok := m.gesture.(*drag)
	return d, ok
}

func cellUnder(mouse tea.Mouse) domain.Point {
	return domain.Point{X: mouse.X, Y: mouse.Y}
}

// capture sends a press, its drag and its release to one window's program,
// even if the mouse leaves the window on the way.
type capture struct {
	of      windowRef
	content domain.Rect
	button  domain.MouseButton
}

func (c *capture) motion(m *Model, mouse tea.Mouse) {
	m.forward(c, domain.MouseMove, mouse)
}

func (c *capture) release(m *Model, mouse tea.Mouse) tea.Cmd {
	m.forward(c, domain.MouseRelease, mouse)
	return nil
}

func (c *capture) cancel() bool { return false }

func (c *capture) window() (windowRef, bool) { return c.of, true }
