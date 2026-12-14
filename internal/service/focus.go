package service

import "github.com/thomassbooth/floe/internal/domain"

// focusService decides which window in a session has focus.
type focusService struct{}

func newFocusService() *focusService {
	return &focusService{}
}

// direction moves focus to the window next to from, or to the focused one
// when from is zero, in dir. It reports whether focus changed.
func (f *focusService) direction(sess *domain.Session, from domain.WindowID, dir domain.Direction) bool {
	return sess.FocusDirection(from, dir)
}

// window focuses a specific window. It reports whether focus changed.
func (f *focusService) window(sess *domain.Session, id domain.WindowID) bool {
	return sess.Focus(id)
}

// cycle moves focus along the windows in order. It reports whether focus
// changed.
func (f *focusService) cycle(sess *domain.Session, delta int) bool {
	return sess.CycleFocus(delta)
}
