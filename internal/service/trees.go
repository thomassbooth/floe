package service

import (
	"maps"

	"github.com/thomassbooth/floe/internal/domain"
)

// treeService asks git, through the Worktrees port, which commit a task begins from and
// what it changed since.
type treeService struct {
	port Worktrees
	// running are the requests for what tasks changed that have not ended.
	running map[domain.CheckID]bool
	// asked are the requests for the commit that a task begins from, by task, and
	// baseless the tasks that begin without one, as git could not say.
	asked    map[domain.TaskID]domain.CheckID
	baseless map[domain.TaskID]bool
	// scratch are the folders of the checkouts that git made for reviews, and that floe
	// has not had removed yet.
	scratch map[string]bool
}

func newTreeService(port Worktrees) *treeService {
	return &treeService{
		port: port, running: make(map[domain.CheckID]bool),
		asked: make(map[domain.TaskID]domain.CheckID), baseless: make(map[domain.TaskID]bool),
		scratch: make(map[string]bool),
	}
}

// keepTo starts and stops requests so that those in want run. Two for one folder can run
// at once, as they only read. waits says whether a task is still to be handed out.
func (s *treeService) keepTo(want []domain.TreeRequest, waits func(domain.TaskID) bool) {
	if s.port == nil {
		return
	}
	maps.DeleteFunc(s.baseless, func(id domain.TaskID, _ bool) bool { return !waits(id) })
	maps.DeleteFunc(s.asked, func(id domain.TaskID, request domain.CheckID) bool {
		if !waits(id) {
			s.port.Stop(request)
		}
		return !waits(id)
	})
	wanted := make(map[domain.CheckID]bool, len(want))
	for _, r := range want {
		wanted[r.ID] = true
		if !s.running[r.ID] {
			s.running[r.ID] = true
			s.port.Start(r)
		}
	}
	maps.DeleteFunc(s.running, func(id domain.CheckID, _ bool) bool {
		if !wanted[id] {
			s.port.Stop(id)
		}
		return !wanted[id]
	})
}

// ground reports whether a task can be handed out without the commit it begins from, and
// asks for that otherwise.
func (s *treeService) ground(t domain.Task, request func(domain.Task) domain.TreeRequest) bool {
	if s.baseless[t.ID] || s.port == nil {
		return true
	}
	if _, asked := s.asked[t.ID]; !asked {
		r := request(t)
		s.asked[t.ID] = r.ID
		s.port.Start(r)
	}
	return false
}

// begins reports whether a request was for the commit that a task begins from, and which.
func (s *treeService) begins(id domain.CheckID) (domain.TaskID, bool) {
	for task, request := range s.asked {
		if request == id {
			return task, true
		}
	}
	return 0, false
}

// grounded notes what came of asking for the commit that a task begins from.
func (s *treeService) grounded(id domain.TaskID, goesOn bool) {
	delete(s.asked, id)
	if goesOn {
		s.baseless[id] = true
	}
}

func (s *treeService) ended() <-chan struct{} {
	if s.port == nil {
		return nil
	}
	return s.port.Ended()
}

func (s *treeService) take() []domain.TreeResult {
	results := s.port.TakeEnded()
	for _, r := range results {
		delete(s.running, r.ID)
		if r.Scratch != "" {
			s.scratch[r.Scratch] = true
		}
	}
	return results
}

// discard has git remove the checkouts that it made and that are not among needed, so
// that none stays when a review is over or its task is gone. discard makes the request.
func (s *treeService) discard(needed map[string]bool, discard func(dir string) domain.TreeRequest) {
	maps.DeleteFunc(s.scratch, func(dir string, _ bool) bool {
		if !needed[dir] {
			s.port.Start(discard(dir))
		}
		return !needed[dir]
	})
}

// interrupt gives all requests up. Those that are still wanted start again at the next
// keepTo or ground.
func (s *treeService) interrupt() {
	if s.port == nil {
		return
	}
	s.port.Interrupt()
	clear(s.running)
	clear(s.asked)
}
