package service

import (
	"fmt"

	"github.com/thomassbooth/floe/internal/domain"
)

type inputService struct {
	server   *domain.Server
	host     PaneHost
	activity *activityService
}

func newInputService(server *domain.Server, host PaneHost, activity *activityService) *inputService {
	return &inputService{server: server, host: host, activity: activity}
}

// sendKey types into the focused window's pane when id is zero.
func (i *inputService) sendKey(sess *domain.Session, id domain.WindowID, key domain.Key) error {
	if id == 0 {
		if w, ok := sess.Focused(); ok {
			i.activity.drafts(w.Pane, w.Agent.State, key)
			i.host.SendKey(w.Pane, key)
		}
		return nil
	}
	for _, w := range sess.Snapshot().Windows {
		if w.ID == id {
			i.activity.drafts(w.Pane, w.Agent.State, key)
			i.host.SendKey(w.Pane, key)
			return nil
		}
	}
	return fmt.Errorf("send key to window %d: %w", id, domain.ErrUnknownWindow)
}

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

// paste pastes into the focused window's pane when id is zero.
func (i *inputService) paste(sess *domain.Session, id domain.WindowID, text string) error {
	w, ok := sess.Focused()
	if id != 0 {
		if w, ok = sess.Window(id); !ok {
			return fmt.Errorf("paste into window %d: %w", id, domain.ErrUnknownWindow)
		}
	}
	if ok {
		i.activity.drafts(w.Pane, w.Agent.State, domain.Key{Text: text})
		i.host.Paste(w.Pane, text)
	}
	return nil
}

// sendKeys types into the focused window's pane when id is zero, minimized
// or not.
func (i *inputService) sendKeys(sess *domain.Session, c domain.SendKeys) error {
	w, ok, err := sess.Target(c.Window)
	if !ok {
		return orNoWindow(err)
	}
	if w.Agent.State == domain.AgentBlocked && runsAgent(i.server, c.From) {
		return domain.ErrOnlyUser
	}
	i.activity.drafts(w.Pane, w.Agent.State, c.Keys...)
	for _, k := range c.Keys {
		i.host.SendKey(w.Pane, k)
	}
	return nil
}

// run types the line only if the shell is at its prompt. Asking that takes a few
// system calls that never wait, so the actor may make them.
// The line goes in as a paste so a line with newlines is one command.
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
	if !i.host.TypeLine(w.Pane, line) {
		return fmt.Errorf("%w, as %w; floe send-keys types into it anyway", errNotAtPrompt, domain.ErrLineBefore)
	}
	i.activity.sent(w.Pane)
	return nil
}

func orNoWindow(err error) error {
	if err != nil {
		return err
	}
	return errNoWindow
}
