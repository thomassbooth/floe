package service

import (
	"errors"
	"fmt"

	"github.com/thomassbooth/floe/internal/domain"
)

var errSplitOnPage = errors.New("a window that splits another opens on the page of that one, so no page can be named")

// windowService keeps windows paired with running panes: a window exists
// exactly as long as its pane's process does.
type windowService struct {
	server *domain.Server
	host   PaneHost
	layout *layoutService
	title  string
}

func newWindowService(server *domain.Server, host PaneHost, layout *layoutService, title string) *windowService {
	return &windowService{server: server, host: host, layout: layout, title: title}
}

// open splits from, or the focused window when zero, or fills the screen if
// there is none. The pane starts in in, else the split window's directory.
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

func (w *windowService) openAt(sess *domain.Session, frame domain.Rect) error {
	focused, _ := sess.Focused()
	win, err := sess.OpenAt(w.title, w.server.NewPaneID(), frame)
	if err != nil {
		return err
	}
	w.start(sess, win, "", focused.Pane, domain.Program{})
	return nil
}

// create returns the new window focused; the caller sends it to the back if
// asked.
func (w *windowService) create(sess *domain.Session, c domain.CreateWindow) (domain.Window, error) {
	var (
		win  domain.Window
		like domain.Window
		err  error
	)
	title := c.Program.Title(w.title)
	if c.Split {
		if c.Page != (domain.ToPage{}) {
			return domain.Window{}, errSplitOnPage
		}
		split, ok, targetErr := sess.Target(c.ID)
		if targetErr != nil {
			return domain.Window{}, fmt.Errorf("split %w", targetErr)
		}
		if ok {
			like = split
		}
		if win, err = sess.OpenWindow(title, split.ID, c.Side, w.server.NewPaneID()); err != nil {
			return domain.Window{}, err
		}
	} else {
		if like, _ = sess.Window(c.Page.Of); like.ID == 0 {
			like, _ = sess.Focused()
		}
		if win, err = sess.OpenOn(title, w.server.NewPaneID(), c.Page); err != nil {
			return domain.Window{}, err
		}
	}
	if c.Tiled {
		// Before its program starts, which then has its size from the start.
		sess.TileWith(win.ID)
	}
	w.start(sess, win, c.Dir, like.Pane, c.Program)
	return win, nil
}

func (w *windowService) retitle(sess *domain.Session, pane domain.PaneID, title string) bool {
	win, ok := sess.WindowForPane(pane)
	return ok && sess.SetTitle(win.ID, title)
}

// start opens new windows in the directory of the pane like when dir is
// empty, so they open where you were working. A pane that cannot start is
// reported as exited, which closes the window again.
func (w *windowService) start(sess *domain.Session, win domain.Window, dir string, like domain.PaneID, prog domain.Program) {
	size := w.layout.contentSize(sess, win.ID)
	w.host.Spawn(win.Pane, size, dir, like, prog)
	w.layout.track(win.Pane, size)
}

// close only kills the pane; the window closes when the exit is reported,
// the same path as a shell exiting.
func (w *windowService) close(sess *domain.Session, id domain.WindowID) error {
	win, ok, err := sess.Target(id)
	if !ok {
		return err
	}
	w.host.Kill(win.Pane)
	return nil
}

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
