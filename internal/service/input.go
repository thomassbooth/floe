package service

import (
	"fmt"

	"github.com/thomassbooth/floe/internal/domain"
)

// inputService delivers keyboard and mouse input to a session's panes.
type inputService struct {
	host     PaneHost
	activity *activityService
}

func newInputService(host PaneHost, activity *activityService) *inputService {
	return &inputService{host: host, activity: activity}
}

// sendKey types a key into a window's pane, the focused window's when id is
// zero.
func (i *inputService) sendKey(sess *domain.Session, id domain.WindowID, key domain.Key) error {
	if id == 0 {
		if w, ok := sess.Focused(); ok {
			i.activity.typed(w.Pane)
			i.host.SendKey(w.Pane, key)
		}
		return nil
	}
	for _, w := range sess.Snapshot().Windows {
		if w.ID == id {
			i.activity.typed(w.Pane)
			i.host.SendKey(w.Pane, key)
			return nil
		}
	}
	return fmt.Errorf("send key to window %d: %w", id, domain.ErrUnknownWindow)
}

// sendMouse passes a mouse event to a window's program.
func (i *inputService) sendMouse(sess *domain.Session, id domain.WindowID, ev domain.MouseEvent) error {
	for _, w := range sess.Snapshot().Windows {
		if w.ID == id {
			i.activity.typed(w.Pane)
			i.host.SendMouse(w.Pane, ev)
			return nil
		}
	}
	return fmt.Errorf("send mouse to window %d: %w", id, domain.ErrUnknownWindow)
}

func (i *inputService) paste(sess *domain.Session, text string) {
	if w, ok := sess.Focused(); ok {
		i.activity.typed(w.Pane)
		i.host.Paste(w.Pane, text)
	}
}

// sendKeys types keys into a window's pane, the focused window's when id
// is zero, minimized or not.
func (i *inputService) sendKeys(sess *domain.Session, id domain.WindowID, keys []domain.Key) error {
	w, ok, err := sess.Target(id)
	if !ok {
		return orNoWindow(err)
	}
	i.activity.typed(w.Pane)
	for _, k := range keys {
		i.host.SendKey(w.Pane, k)
	}
	return nil
}

// run types a command line into a window's shell and presses enter, if
// the shell is at its prompt. Asking the terminal which process is in
// front is a single system call that never waits, so the actor may make
// it. The line goes in as a paste, so a shell that reads pastes whole
// takes even a line with newlines in it as one command.
func (i *inputService) run(sess *domain.Session, id domain.WindowID, line string) error {
	w, ok, err := sess.Target(id)
	if !ok {
		return orNoWindow(err)
	}
	atPrompt, known := i.host.AtPrompt(w.Pane)
	switch {
	case !known:
		return errWindowGone
	case !atPrompt:
		return fmt.Errorf("%w, as a program is running in it; floe send-keys types into it anyway", errNotAtPrompt)
	}
	i.activity.typed(w.Pane)
	i.host.Paste(w.Pane, line)
	i.host.SendKey(w.Pane, domain.Key{Code: domain.KeyEnter})
	return nil
}

// orNoWindow is the error for a command whose window was not found: err,
// or when there was no window to look for, errNoWindow.
func orNoWindow(err error) error {
	if err != nil {
		return err
	}
	return errNoWindow
}
