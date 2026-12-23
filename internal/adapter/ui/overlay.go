package ui

import (
	"fmt"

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

// listWindow returns which of n rows to show in room rows, [from, to), moving
// from top only as far as the selected row needs. The help line gains the
// number left out.
func listWindow(top, selected, n, room int, help string) (from, to int, helpLine string) {
	from = max(min(top, selected, n-room), selected-room+1, 0)
	to = min(from+room, n)
	if hidden := n - (to - from); hidden > 0 {
		help = fmt.Sprintf("%d more · %s", hidden, help)
	}
	return from, to, help
}

// awaiter is an overlay that hears how its commands went, such as a prompt
// that stays open to show why a name was refused.
type awaiter interface {
	overlay
	// result reports whether the overlay is done.
	result(m *Model, r domain.Result) (done bool)
}

type resultMsg struct {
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
	reply := m.backend.Request(cmd)
	return func() tea.Msg { return resultMsg{from: a, result: <-reply} }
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
