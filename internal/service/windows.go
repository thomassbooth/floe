package service

import (
	"fmt"

	"github.com/thomassbooth/floe/internal/domain"
)

// windowService opens and closes windows and keeps them paired with running
// panes: a window exists exactly as long as its pane's process does.
type windowService struct {
	server *domain.Server
	host   PaneHost
	layout *layoutService
	title  string
}

func newWindowService(server *domain.Server, host PaneHost, layout *layoutService, title string) *windowService {
	return &windowService{server: server, host: host, layout: layout, title: title}
}

// open splits a window, or the focused one when from is zero, or fills the
// screen if there is none, and starts a pane sized to fit in the split
// window's directory.
func (w *windowService) open(sess *domain.Session, from domain.WindowID, dir domain.Direction) error {
	split, _, err := sess.Target(from)
	if err != nil {
		return fmt.Errorf("split %w", err)
	}
	win, err := sess.OpenWindow(w.title, split.ID, dir, w.server.NewPaneID())
	if err != nil {
		return err
	}
	return w.start(sess, win, split.Pane)
}

// openAt adds a window at frame, on top of the others, and starts a pane
// sized to fit.
func (w *windowService) openAt(sess *domain.Session, frame domain.Rect) error {
	focused, _ := sess.Focused()
	win, err := sess.OpenAt(w.title, w.server.NewPaneID(), frame)
	if err != nil {
		return err
	}
	return w.start(sess, win, focused.Pane)
}

// retitle gives the window showing a pane a new title. It reports whether
// the title changed.
func (w *windowService) retitle(sess *domain.Session, pane domain.PaneID, title string) bool {
	win, ok := sess.WindowForPane(pane)
	return ok && sess.SetTitle(win.ID, title)
}

// start runs the pane for a newly opened window, closing the window again
// if the pane cannot start. The pane starts in the directory of the window
// that was focused before, so new windows open where you were working.
func (w *windowService) start(sess *domain.Session, win domain.Window, from domain.PaneID) error {
	var dir string
	if from != 0 {
		dir, _ = w.host.WorkingDir(from)
	}
	size := w.layout.contentSize(sess, win.ID)
	if err := w.host.Spawn(win.Pane, size, dir); err != nil {
		_ = sess.CloseWindow(win.ID)
		return err
	}
	w.layout.track(win.Pane, size)
	return nil
}

// close ends a window's pane, or the focused window's when id is zero. The
// window itself closes when the pane's exit is reported, the same path as a
// shell exiting.
func (w *windowService) close(sess *domain.Session, id domain.WindowID) error {
	win, ok, err := sess.Target(id)
	if !ok {
		return err
	}
	w.host.Kill(win.Pane)
	return nil
}

// paneExited closes the window showing a pane that has exited. It returns
// the window's session and whether a window closed.
func (w *windowService) paneExited(id domain.PaneID) (*domain.Session, bool) {
	w.layout.forget(id)
	sess, ok := w.server.SessionForPane(id)
	if !ok {
		return nil, false
	}
	win, _ := sess.WindowForPane(id)
	_ = sess.CloseWindow(win.ID)
	return sess, true
}
