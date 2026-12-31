package service

import (
	"context"
	"errors"

	"github.com/thomassbooth/floe/internal/domain"
)

// handover is a request to pass everything on to a next server.
type handover struct {
	pass   func(h domain.Handover, endWork func()) error
	result chan<- error
}

// HandOver has pass get all that a next server needs to go on in this process. pass calls
// endWork, which ends the checks and git, once nothing but its last step can fail, and
// returns only if there is no next server: this one then goes on as if nothing had
// happened. Until ctx ends it waits for a job that is being applied, whose windows would
// be undone if it did not come to its end.
func (s *Service) HandOver(ctx context.Context, pass func(h domain.Handover, endWork func()) error) error {
	result := make(chan error, 1)
	select {
	case s.handovers <- handover{pass: pass, result: result}:
		return <-result
	case <-s.stopped:
		return errStopped
	case <-ctx.Done():
		return errors.New("floe is busy applying a job")
	}
}

// handoversDue is nil, which nothing comes from, while a job is being applied.
func (s *Service) handoversDue() <-chan handover {
	if len(s.opening) > 0 {
		return nil
	}
	return s.handovers
}

// handOver holds up the actor on purpose, as nothing may change any more.
func (s *Service) handOver(req handover) error {
	// What was sent before has been taken, and its result may be known.
	for _, r := range s.inbox.Drain() {
		s.handle(r)
	}
	if len(s.opening) > 0 {
		return errors.New("floe was just asked to apply a job")
	}
	if s.lifecycle.done() {
		return errStopped
	}
	now := s.persist.hold()
	defer s.persist.goOn()
	panes, err := s.host.HandOver()
	if err != nil {
		return err
	}
	defer s.host.TakeBack()
	h := s.server.HandOver(now.sessions)
	h.Jobs, h.Panes = now.jobs, panes
	return req.pass(h, func() {
		s.jobs.checks.interrupt()
		s.jobs.trees.interrupt()
		s.jobs.changed = true
	})
}

// takeOver goes on from where another server handed over.
func (s *Service) takeOver(h domain.Handover) error {
	if err := s.server.TakeOver(h, s.persist.title); err != nil {
		return err
	}
	if len(h.Sessions) > 0 {
		s.sessions.restored()
	}
	for _, p := range h.Panes {
		s.layout.track(p.ID, s.host.Adopt(p))
	}
	s.persist.takeOver(h.Sessions)
	s.jobs.restore(h.Jobs)

	held := make(map[domain.PaneID]bool, len(h.Panes))
	for _, p := range h.Panes {
		held[p.ID] = true
		if _, ok := s.server.SessionForPane(p.ID); !ok {
			s.host.Kill(p.ID)
		}
	}
	for _, sess := range h.Sessions {
		for _, w := range sess.Windows {
			if !held[w.Pane] {
				// Its program ended before the other server could take note.
				s.paneExited(domain.PaneExit{Pane: w.Pane})
			}
		}
	}
	return nil
}

// CanTakeOver reports why a service could not go on from h, apart from its panes. It
// changes nothing.
func CanTakeOver(h domain.Handover) error {
	return domain.NewServer().TakeOver(h, "")
}
