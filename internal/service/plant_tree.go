package service

import (
	"errors"

	"github.com/thomassbooth/floe/internal/domain"
)

// plantTree answers a PlantTree. For a window that will be in a sandbox the worktree is
// made here, through the one check of which repository a sandbox's folder is of, and never
// by whoever asks with the user's own git: what ran in a sandbox can have written what
// that git goes by.
func (s *Service) plantTree(c domain.PlantTree, reply func(domain.Result)) {
	boxed, err := s.windows.boxed(c.Sandbox, c.Agent)
	switch {
	case err != nil:
		reply(domain.Result{Err: err})
		return
	case !boxed && !c.Unmake:
		reply(domain.Result{Tree: &domain.Planted{}})
		return
	case s.jobs.trees.port == nil:
		reply(domain.Result{Err: errors.New("this floe cannot make a worktree for a sandbox")})
		return
	}
	id := s.jobs.jobs.NewRun()
	r := domain.TreeRequest{ID: id, Kind: domain.TreeMake, Dir: c.Dir, Branch: c.Branch}
	if c.Unmake {
		r.Kind, r.Made, r.NewBranch = domain.TreeUnmake, c.Made, c.NewBranch
	}
	s.jobs.asks[id] = func(r domain.TreeResult) {
		switch {
		case r.Err != "":
			reply(domain.Result{Err: errors.New(r.Err)})
		case c.Unmake:
			reply(domain.Result{})
		case r.Made == "":
			reply(domain.Result{Err: errors.New("git did not say where the worktree is")})
		default:
			reply(domain.Result{Tree: &domain.Planted{Boxed: true, Path: r.Made, Created: r.Created, NewBranch: r.NewBranch}})
		}
	}
	s.jobs.trees.port.Start(r)
}
