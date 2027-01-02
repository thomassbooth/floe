package service

import (
	"cmp"
	"fmt"

	"github.com/thomassbooth/floe/internal/domain"
)

type sessionService struct {
	server  *domain.Server
	host    PaneHost
	windows *windowService

	anyCreated bool
	// startIn is where the first window of a session made with a directory
	// starts, until it has started.
	startIn map[domain.SessionID]string
	// startedIn is Options.StartedIn.
	startedIn string
}

func newSessionService(server *domain.Server, host PaneHost, windows *windowService) *sessionService {
	return &sessionService{server: server, host: host, windows: windows, startIn: make(map[domain.SessionID]string)}
}

func (s *sessionService) create(name, dir string) (*domain.Session, error) {
	sess, err := s.server.CreateSession(name)
	if err != nil {
		return nil, err
	}
	s.anyCreated = true
	if dir != "" {
		s.startIn[sess.ID()] = dir
	}
	return sess, nil
}

// find takes an empty name as the most recently used session, created if
// there are none.
func (s *sessionService) find(name string) (*domain.Session, error) {
	if name == "" {
		if sess, ok := s.server.MostRecentSession(0); ok {
			return sess, nil
		}
		return s.create("", "")
	}
	sess, ok := s.server.SessionByName(name)
	if !ok {
		return nil, fmt.Errorf("session %q: %w", name, domain.ErrUnknownSession)
	}
	return sess, nil
}

func (s *sessionService) rename(sess *domain.Session, name string) error {
	return s.server.RenameSession(sess.ID(), name)
}

func (s *sessionService) ensureStarted(sess *domain.Session) (bool, error) {
	if sess.Started() || sess.Area().Empty() {
		return false, nil
	}
	if err := s.windows.first(sess, cmp.Or(s.startIn[sess.ID()], s.startedIn)); err != nil {
		return false, err
	}
	delete(s.startIn, sess.ID())
	return true, nil
}

// kill reports true when the session already has no windows; otherwise it
// is removed once all its panes have exited.
func (s *sessionService) kill(sess *domain.Session) bool {
	sess.End()
	for _, w := range sess.Snapshot().Windows {
		s.host.Kill(w.Pane)
	}
	return sess.Len() == 0
}

func (s *sessionService) remove(sess *domain.Session) {
	delete(s.startIn, sess.ID())
	_ = s.server.RemoveSession(sess.ID())
}

func (s *sessionService) killAll() {
	for _, sess := range s.server.Sessions() {
		s.kill(sess)
	}
}

// restored counts as a creation: a session saved before its first window
// waits for an area like a new one.
func (s *sessionService) restored() {
	s.anyCreated = true
}

func (s *sessionService) created() bool { return s.anyCreated }
