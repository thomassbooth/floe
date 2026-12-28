package ui

import (
	"slices"

	"github.com/thomassbooth/floe/internal/domain"
)

// windowRef is a window as the user pointed at it. A window's number alone
// would mean another window once another session is on the screen, as each
// session numbers its own from one.
type windowRef struct {
	session domain.SessionID
	id      domain.WindowID
	pane    domain.PaneID
}

func (m Model) refTo(w domain.WindowView) windowRef {
	return windowRef{session: m.snap.Session, id: w.ID, pane: w.Pane}
}

func (m Model) shows(r windowRef) bool {
	_, ok := m.windowOf(r)
	return ok
}

func (m Model) windowOf(r windowRef) (domain.WindowView, bool) {
	if m.snap.Session != r.session {
		return domain.WindowView{}, false
	}
	i := slices.IndexFunc(m.snap.Windows, func(w domain.WindowView) bool { return w.ID == r.id && w.Pane == r.pane })
	if i < 0 {
		return domain.WindowView{}, false
	}
	return m.snap.Windows[i], true
}

// forWindow is a gesture or an overlay that may be about one window, and
// then ends when the screen no longer has it.
type forWindow interface {
	window() (r windowRef, ok bool)
}

// dropStale ends what the user was in the middle of with a window that the
// layout now on the screen does not have, because it closed or because the
// server shows this client another session. Going on would act on another
// window, or on none.
func (m *Model) dropStale() {
	m.dropStaleSelection()
	m.dropStaleCopyMode()
	if !m.showsWindowOf(m.gesture) {
		m.gesture = nil
	}
	if !m.showsWindowOf(m.overlay) {
		m.cancelOverlay()
	}
}

func (m Model) showsWindowOf(v any) bool {
	f, ok := v.(forWindow)
	if !ok {
		return true
	}
	r, ok := f.window()
	return !ok || m.shows(r)
}

// staleWindow reports whether a command that failed was for a window the
// user pointed at that is no longer on the screen. They saw it go, so the
// failure is no news.
func (m Model) staleWindow(cmd domain.Command) bool {
	in, id, ok := domain.WindowOf(cmd)
	if !ok || in == 0 {
		return false
	}
	return in != m.snap.Session || !slices.ContainsFunc(m.snap.Windows, func(w domain.WindowView) bool { return w.ID == id })
}
