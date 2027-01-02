package service

import (
	"context"
	"errors"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// handover is a request to pass everything on to a next server.
type handover struct {
	pass   func(h domain.Handover, endWork func()) error
	result chan<- error
}

// HandOver has pass get all that a next server needs to go on in this process. pass calls
// endWork, which ends the checks and git, once nothing but its last step can fail, and
// returns only if there is no next server: this one then goes on as if nothing had
// happened. Until ctx ends it waits for what would be left halfway: see busy.
func (s *Service) HandOver(ctx context.Context, pass func(h domain.Handover, endWork func()) error) error {
	result := make(chan error, 1)
	select {
	case s.handovers <- handover{pass: pass, result: result}:
		return <-result
	case <-s.stopped:
		return errStopped
	case <-ctx.Done():
		return errBusy
	}
}

var errBusy = errors.New("floe is still applying a job, or typing a prompt or an answer to an agent")

// busy reports whether something goes on that another server could not end: a job that is
// being applied, whose windows would be undone, or a prompt or an answer that would be
// lost or typed only in part. None of it takes longer than promptReady.
func (s *Service) busy() bool {
	return len(s.opening) > 0 || len(s.answers.open) > 0 || len(s.replies.open) > 0 || s.prompts.owes()
}

// handoversDue is nil, which nothing comes from, while the service is busy.
func (s *Service) handoversDue() <-chan handover {
	if s.busy() {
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
	s.show()
	if s.busy() {
		return errBusy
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
	h.Jobs, h.Agents, h.Panes = s.jobs.jobs.HandOver(), s.holdAgents(), panes
	h.Jobs.Envs = s.jobs.checks.envs
	h.Confined = s.confined.handOver()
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
	s.confined.takeOver(h.Confined)
	if err := s.takeAgents(h.Agents); err != nil {
		return err
	}
	s.jobs.takeOver(h.Jobs)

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
	s.show()
	return nil
}

// CanTakeOver reports why a service could not go on from h, apart from its panes. It
// changes nothing.
func CanTakeOver(h domain.Handover) error {
	if err := domain.NewServer().TakeOver(h, ""); err != nil {
		return err
	}
	return lifecycle.New().GoOn(h.Agents.Standing, h.Agents.Made)
}
