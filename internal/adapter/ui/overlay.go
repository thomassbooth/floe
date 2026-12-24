package ui

import (
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/thomassbooth/floe/internal/domain"
)

// overlay is drawn over the windows and takes the keyboard while open. At
// most one is open at a time.
type overlay interface {
	// key returns a command for the session, if any, and whether the overlay
	// should close.
	key(m *Model, k domain.Key) (cmd domain.Command, done bool)
	// press sees a mouse press anywhere on the screen. It reports whether the
	// overlay closes, and whether the press goes on to what is under it.
	press(m *Model, p domain.Point) (closed, through bool)
	// paste takes the text in place of the window under the overlay.
	paste(text string)
	// wheel reports whether the mouse wheel goes on to what is under the
	// overlay. If not, it moves the overlay's selection.
	wheel() (through bool)
	// draw returns ok when it shows a cursor of its own or must hide the
	// window's; the cursor may be nil.
	draw(m Model, scr uv.Screen) (cursor *tea.Cursor, ok bool)
}

// minOverlayWidth is the least that shows which row is selected, or what is
// being typed.
const minOverlayWidth = 8

// overlayFits reports whether an overlay can be drawn. One that cannot must
// not be open, since it would take keys without anyone seeing what they do.
func (m Model) overlayFits() bool {
	return m.width >= minOverlayWidth && m.height >= 1
}

// openOverlay reports whether there was room for o.
func (m *Model) openOverlay(o overlay) bool {
	if !m.overlayFits() {
		m.notice = "the terminal is too small"
		return false
	}
	m.overlay = o
	return true
}

// dropUnseenOverlay cancels the overlay, as escape does, once the terminal is
// too small to draw it.
func (m *Model) dropUnseenOverlay() {
	if m.overlay != nil && !m.overlayFits() {
		m.opening = ""
		m.cancelOverlay()
	}
}

// cancelOverlay has the overlay undo what it only previewed, and closes it.
func (m *Model) cancelOverlay() {
	if m.overlay != nil && !m.onMachines() {
		m.overlay.key(m, domain.Key{Code: domain.KeyEscape})
	}
	m.overlay = nil
}

// overlayArea is where lists go. It follows this terminal rather than the
// session, which may be laid out for a bigger one. With a single row on the
// screen, they cover the status bar.
func (m Model) overlayArea() domain.Rect {
	x := m.sessionX
	if m.width < sidebarMinScreen {
		x = 0 // the windows are about to move there
	}
	return domain.Rect{X: x, W: m.width - x, H: max(m.height-statusBarHeight, 1)}
}

// awaiter is an overlay that hears how its commands went, such as a prompt
// that stays open to show why a name was refused.
type awaiter interface {
	overlay
	// result reports whether the overlay is done.
	result(m *Model, r domain.Result) (done bool)
}

type resultMsg struct {
	view   *view
	from   awaiter
	result domain.Result
}

// keyToOverlay makes an awaiter that stays open wait for its command's
// result.
func (m *Model) keyToOverlay(k domain.Key) tea.Cmd {
	o := m.overlay
	cmd, done := o.key(m, k)
	if done {
		m.overlay = nil
	}
	a, waits := o.(awaiter)
	if cmd == nil || done || !waits {
		m.apply(cmd)
		return nil
	}
	v, reply := m.view, m.backend.Request(cmd)
	return func() tea.Msg { return resultMsg{view: v, from: a, result: <-reply} }
}

// takeResult shows a failure in the status bar once the overlay that asked
// has closed.
func (m *Model) takeResult(msg resultMsg) {
	if m.overlay == overlay(msg.from) {
		if msg.from.result(m, msg.result) {
			m.overlay = nil
		}
		return
	}
	if msg.result.Err != nil {
		m.notice = msg.result.Err.Error()
	}
}

func (m *Model) pressOnOverlay(p domain.Point) bool {
	if m.overlay == nil {
		return true
	}
	closed, through := m.overlay.press(m, p)
	if closed {
		m.overlay = nil
	}
	return through
}
