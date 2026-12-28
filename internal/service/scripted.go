package service

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/thomassbooth/floe/internal/domain"
)

var (
	errWindowGone  = errors.New("the window has closed")
	errNoSession   = errors.New("there is no floe session")
	errNoWindow    = errors.New("the session has no window to act on")
	errNotAtPrompt = errors.New("the window's shell is not at its prompt")
	// errNoProgram: the server's PATH is not the caller's, so the caller must
	// resolve the program.
	errNoProgram = errors.New("open a window: the program must be an absolute path")
)

// scripted runs a command in the session it names, or the session of the
// pane it ran in, on that pane's window where the command takes one.
func (s *Service) scripted(c domain.Scripted) domain.Result {
	sess, win, err := s.scriptPlace(c)
	if err != nil {
		return domain.Result{Err: err}
	}
	cmd, err := aim(c.Command, win)
	if err != nil {
		return domain.Result{Err: err}
	}
	switch c := cmd.(type) {
	case domain.KillSession:
		if c.ID == 0 {
			c.ID = sess.ID()
		}
		return domain.Result{Err: s.killSession(c.ID)}
	case domain.CreateWindow:
		w, err := s.createWindow(sess, c)
		if err != nil {
			return domain.Result{Err: err}
		}
		return domain.Result{Windows: []domain.WindowInfo{w}}
	case domain.SendKeys:
		return domain.Result{Err: s.input.sendKeys(sess, c)}
	case domain.RunCommand:
		return domain.Result{Err: s.input.run(sess, c.Window, c.Line)}
	case domain.FocusWindow:
		return s.focusWindow(sess, c)
	}
	return domain.Result{Err: s.applyTo(sess, cmd)}
}

// scriptPlace also returns the window a command means when it names none:
// zero for the session's focused one.
func (s *Service) scriptPlace(c domain.Scripted) (*domain.Session, domain.WindowID, error) {
	switch {
	case c.Session != 0:
		sess, ok := s.server.Session(c.Session)
		if !ok {
			return nil, 0, fmt.Errorf("session %d: %w", c.Session, domain.ErrUnknownSession)
		}
		return sess, 0, nil
	case c.Pane != 0:
		sess, ok := s.server.SessionForPane(c.Pane)
		if !ok {
			return nil, 0, errWindowGone
		}
		w, _ := sess.WindowForPane(c.Pane)
		return sess, w.ID, nil
	}
	sess, ok := s.server.MostRecentSession(0)
	if !ok {
		return nil, 0, errNoSession
	}
	return sess, 0, nil
}

// focusWindow focuses a window and answers which client shows it. With
// Switch it makes sure one does, if there is any.
func (s *Service) focusWindow(sess *domain.Session, cmd domain.FocusWindow) domain.Result {
	// Focus first: attaching marks the focused window seen, which must not
	// be one the user never asked for.
	if err := s.applyTo(sess, cmd); err != nil {
		return domain.Result{Err: err}
	}
	c, ok := s.server.MostRecentClientOf(sess.ID())
	if !ok && cmd.Switch {
		if c, ok = s.server.MostRecentClient(); ok {
			if err := s.attach(c.ID, sess); err != nil {
				return domain.Result{Err: err}
			}
		}
	}
	return domain.Result{ClientPID: c.PID}
}

// aim fills in win for commands that take a window and name none. It refuses
// commands that would change what someone is looking at, such as attaching,
// and any new command until someone decides what it means from a script.
// FocusWindow with Switch is the exception: the script asks for that change.
func aim(cmd domain.Command, win domain.WindowID) (domain.Command, error) {
	fill := func(id *domain.WindowID) {
		if *id == 0 {
			*id = win
		}
	}
	switch c := cmd.(type) {
	case domain.SplitWindow:
		fill(&c.ID)
		return c, nil
	case domain.FocusDirection:
		fill(&c.ID)
		return c, nil
	case domain.ResizeWindow:
		fill(&c.ID)
		return c, nil
	case domain.MoveWindow:
		fill(&c.ID)
		return c, nil
	case domain.MoveToPage:
		fill(&c.ID)
		return c, nil
	case domain.TogglePin:
		fill(&c.ID)
		return c, nil
	case domain.ToggleMaximize:
		fill(&c.ID)
		return c, nil
	case domain.MinimizeWindow:
		fill(&c.ID)
		return c, nil
	case domain.RenameWindow:
		fill(&c.ID)
		return c, nil
	case domain.CloseWindow:
		fill(&c.ID)
		return c, nil
	case domain.FocusWindow:
		fill(&c.ID)
		return c, nil
	case domain.SendKey:
		fill(&c.Window)
		return c, nil
	case domain.SendKeys:
		fill(&c.Window)
		return c, nil
	case domain.RunCommand:
		fill(&c.Window)
		return c, nil
	case domain.CreateWindow:
		if c.Split {
			fill(&c.ID)
		}
		return c, nil
	case domain.RenameSession, domain.KillSession, domain.NewWindow,
		domain.CycleFocus, domain.CyclePage, domain.PlaceWindow,
		domain.ResizeWindowEdge, domain.SnapWindow, domain.Tidy,
		domain.RestoreMinimized:
		return c, nil
	}
	return nil, fmt.Errorf("%T cannot be sent from a script", cmd)
}

func (s *Service) createWindow(sess *domain.Session, c domain.CreateWindow) (domain.WindowInfo, error) {
	if !c.Program.IsShell() && !filepath.IsAbs(c.Program.Args[0]) {
		return domain.WindowInfo{}, errNoProgram
	}
	if sess.Area().Empty() {
		return domain.WindowInfo{}, fmt.Errorf("session %q has not been shown yet, so it has no room for a window", sess.Name())
	}
	lead, led := s.server.WindowOfPane(c.Leader)
	if led = led && lead.Agent.Active(); led {
		if err := s.server.MayLead(c.Leader); err != nil {
			return domain.WindowInfo{}, err
		}
	}
	prev, _ := sess.Focused()
	page := sess.Page()
	win, err := s.windows.create(sess, c)
	if err != nil {
		return domain.WindowInfo{}, err
	}
	if c.Name != "" {
		sess.RenameWindow(win.ID, c.Name)
	}
	if led {
		s.server.Assign(win.Pane, c.Leader)
	}
	switch {
	case c.Minimized:
		sess.StartMinimized(win.ID, page)
	case c.Background:
		sess.Background(win.ID, prev.ID, page)
	}
	s.markDirty(sess.ID())
	for _, w := range s.server.Windows() {
		if w.Pane == win.Pane {
			return w, nil
		}
	}
	return domain.WindowInfo{}, errWindowGone
}
