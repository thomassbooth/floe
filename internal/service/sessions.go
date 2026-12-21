package service

import (
	"fmt"

	"github.com/thomassbooth/floe/internal/domain"
)

// sessionService creates, finds, renames and ends sessions, and opens each
// session's first window once it has room for one.
type sessionService struct {
	server  *domain.Server
	host    PaneHost
	windows *windowService

	anyCreated bool
	// startIn holds, for sessions made with a directory and not started
	// yet, where their first window starts.
	startIn map[domain.SessionID]string
}

func newSessionService(server *domain.Server, host PaneHost, windows *windowService) *sessionService {
	return &sessionService{server: server, host: host, windows: windows, startIn: make(map[domain.SessionID]string)}
}

// create makes a session whose first window starts in dir, or where the
// server would start it when dir is empty.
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

// find returns the session called name. An empty name means the most
// recently used session, created if there are none.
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

// ensureStarted opens a session's first window once the session has an
// area. It reports whether it opened one.
func (s *sessionService) ensureStarted(sess *domain.Session) (bool, error) {
	if sess.Started() || sess.Area().Empty() {
		return false, nil
	}
	if err := s.windows.open(sess, 0, domain.Right, s.startIn[sess.ID()]); err != nil {
		return false, err
	}
	delete(s.startIn, sess.ID())
	return true, nil
}

// kill ends every pane in a session. The session is removed once they have
// all exited; kill reports true when it already has no windows.
func (s *sessionService) kill(sess *domain.Session) bool {
	sess.End()
	for _, w := range sess.Snapshot().Windows {
		s.host.Kill(w.Pane)
	}
	return sess.Len() == 0
}

// remove forgets a session whose windows have all closed.
func (s *sessionService) remove(sess *domain.Session) {
	delete(s.startIn, sess.ID())
	_ = s.server.RemoveSession(sess.ID())
}

func (s *sessionService) killAll() {
	for _, sess := range s.server.Sessions() {
		s.kill(sess)
	}
}

// restored records that a session was brought back from disk. One saved
// before its first window waits for an area like a new session.
func (s *sessionService) restored() {
	s.anyCreated = true
}

// created reports whether any session has ever existed.
func (s *sessionService) created() bool { return s.anyCreated }
