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
// screen if there is none, and starts a pane sized to fit in directory
// in, or else the split window's directory.
func (w *windowService) open(sess *domain.Session, from domain.WindowID, dir domain.Direction, in string) error {
	split, _, err := sess.Target(from)
	if err != nil {
		return fmt.Errorf("split %w", err)
	}
	win, err := sess.OpenWindow(w.title, split.ID, dir, w.server.NewPaneID())
	if err != nil {
		return err
	}
	w.start(sess, win, in, split.Pane, domain.Program{})
	return nil
}

// openAt adds a window at frame, on top of the others, and starts a pane
// sized to fit.
func (w *windowService) openAt(sess *domain.Session, frame domain.Rect) error {
	focused, _ := sess.Focused()
	win, err := sess.OpenAt(w.title, w.server.NewPaneID(), frame)
	if err != nil {
		return err
	}
	w.start(sess, win, "", focused.Pane, domain.Program{})
	return nil
}

// create opens a window for a script, splitting one or floating, and
// starts its pane: c.Program in c.Dir, or else the shell, or the
// directory of the window it splits or the focused one. It returns the
// window, focused; the caller sends it to the back if asked.
func (w *windowService) create(sess *domain.Session, c domain.CreateWindow) (domain.Window, error) {
	var (
		win  domain.Window
		like domain.Window
		err  error
	)
	if c.Split {
		split, ok, targetErr := sess.Target(c.ID)
		if targetErr != nil {
			return domain.Window{}, fmt.Errorf("split %w", targetErr)
		}
		if ok {
			like = split
		}
		if win, err = sess.OpenWindow(w.title, split.ID, c.Side, w.server.NewPaneID()); err != nil {
			return domain.Window{}, err
		}
	} else {
		like, _ = sess.Focused()
		if win, err = sess.OpenAt(w.title, w.server.NewPaneID(), domain.Rect{}); err != nil {
			return domain.Window{}, err
		}
	}
	w.start(sess, win, c.Dir, like.Pane, c.Program)
	return win, nil
}

// retitle gives the window showing a pane a new title. It reports whether
// the title changed.
func (w *windowService) retitle(sess *domain.Session, pane domain.PaneID, title string) bool {
	win, ok := sess.WindowForPane(pane)
	return ok && sess.SetTitle(win.ID, title)
}

// start runs the pane for a newly opened window: prog, or the shell when it
// is empty, in dir or else the directory of the pane like, so new windows
// open where you were working. A pane that cannot start is reported as
// exited, which closes the window again.
func (w *windowService) start(sess *domain.Session, win domain.Window, dir string, like domain.PaneID, prog domain.Program) {
	size := w.layout.contentSize(sess, win.ID)
	w.host.Spawn(win.Pane, size, dir, like, prog)
	w.layout.track(win.Pane, size)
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
