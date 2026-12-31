package service

import (
	"maps"

	"github.com/thomassbooth/floe/internal/domain"
)

// checkService keeps the checks that run to those that domain.Jobs says are to.
type checkService struct {
	runner CheckRunner
	// running are the checks that have not ended, with their folders, and stopped those
	// of them that nobody waits for any more.
	running map[domain.CheckID]string
	stopped map[domain.CheckID]bool
	// envs has the environment of whoever last applied each job. It can hold secrets, so
	// it is only ever kept here and passed on to the server that takes the place of this
	// one, in a file without a name. It is never saved, sent or logged.
	envs map[domain.JobID][]string
}

func newCheckService(runner CheckRunner) *checkService {
	return &checkService{
		runner: runner, running: make(map[domain.CheckID]string), stopped: make(map[domain.CheckID]bool),
		envs: make(map[domain.JobID][]string),
	}
}

func (s *checkService) applied(job domain.JobID, env []string) { s.envs[job] = env }

// env is the environment that the checks of a job run with, or none for the server's.
// The agent that reviews a task of the job gets it too.
func (s *checkService) env(job domain.JobID) []string { return s.envs[job] }

// keepTo starts and stops checks so that those in want run. One waits for any that is
// still being ended in its folder, as that can be an earlier run of the same check. Two that
// are both wanted run at once, as the agents whose work they check do.
func (s *checkService) keepTo(want []domain.Check, there func(domain.JobID) bool) {
	maps.DeleteFunc(s.envs, func(id domain.JobID, _ []string) bool { return !there(id) })
	if s.runner == nil || len(want)+len(s.running) == 0 {
		return
	}
	wanted := make(map[domain.CheckID]bool, len(want))
	for _, c := range want {
		wanted[c.ID] = true
	}
	ending := make(map[string]bool)
	for id, dir := range s.running {
		if wanted[id] {
			continue
		}
		if !s.stopped[id] {
			s.stopped[id] = true
			s.runner.Stop(id)
		}
		ending[dir] = true
	}
	for _, c := range want {
		if _, runs := s.running[c.ID]; !runs && !ending[c.Dir] {
			s.running[c.ID] = c.Dir
			s.runner.Start(c, s.envs[c.Job])
		}
	}
}

func (s *checkService) ended() <-chan struct{} {
	if s.runner == nil {
		return nil
	}
	return s.runner.Ended()
}

func (s *checkService) take() []domain.CheckEnd {
	ends := s.runner.TakeEnded()
	for _, end := range ends {
		delete(s.running, end.ID)
		delete(s.stopped, end.ID)
	}
	return ends
}

// interrupt ends all checks. Those that are still wanted start again at the next keepTo.
func (s *checkService) interrupt() {
	if s.runner == nil {
		return
	}
	s.runner.Interrupt()
	clear(s.running)
	clear(s.stopped)
}
