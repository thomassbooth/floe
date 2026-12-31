package service

import (
	"cmp"
	"maps"
	"slices"

	"github.com/thomassbooth/floe/internal/domain"
)

// defaultMaxChecks is few enough that whole test suites leave room for the user's own work.
const defaultMaxChecks = 3

// checkService keeps the checks that run to those that domain.Jobs says are to, as many at
// once as may.
type checkService struct {
	runner CheckRunner
	max    int
	// queue are the checks that are wanted, in the order in which they came to be, those
	// that run included: one that is interrupted keeps its place.
	queue []domain.CheckID
	// running are the checks that have not ended, with their folders, and stopped those
	// of them that nobody waits for any more.
	running map[domain.CheckID]string
	stopped map[domain.CheckID]bool
	// envs has the environment of whoever last applied each job. It can hold secrets, so
	// it is only ever kept here and passed on to the server that takes the place of this
	// one, in a file without a name. It is never saved, sent or logged.
	envs map[domain.JobID][]string
}

func newCheckService(runner CheckRunner, most int) *checkService {
	return &checkService{
		runner: runner, max: cmp.Or(most, defaultMaxChecks), running: make(map[domain.CheckID]string), stopped: make(map[domain.CheckID]bool),
		envs: make(map[domain.JobID][]string),
	}
}

func (s *checkService) applied(job domain.JobID, env []string) { s.envs[job] = env }

// env is the environment that the checks of a job run with, or none for the server's.
// The agent that reviews a task of the job gets it too.
func (s *checkService) env(job domain.JobID) []string { return s.envs[job] }

// limit sets how many checks run at once from the next keepTo on, or the default with 0. It
// ends none that runs.
func (s *checkService) limit(most int) { s.max = cmp.Or(most, defaultMaxChecks) }

// waits reports whether a check is wanted and has yet to start.
func (s *checkService) waits(id domain.CheckID) bool {
	_, runs := s.running[id]
	return !runs && slices.Contains(s.queue, id)
}

// keepTo starts and stops checks so that those in want run, or wait for their turn. One
// that is being ended counts until it is over, and holds up any in its folder until then, as
// it can be an earlier run of the same check. Two in one folder that are both wanted can run
// at once, as the agents whose work they check do. It reports whether it changed which wait.
func (s *checkService) keepTo(want []domain.Check, there func(domain.JobID) bool) (changed bool) {
	maps.DeleteFunc(s.envs, func(id domain.JobID, _ []string) bool { return !there(id) })
	if s.runner == nil || len(want)+len(s.running)+len(s.queue) == 0 {
		return false
	}
	waited := s.waiting()
	wanted := make(map[domain.CheckID]domain.Check, len(want))
	for _, c := range want {
		wanted[c.ID] = c
		if !slices.Contains(s.queue, c.ID) {
			s.queue = append(s.queue, c.ID)
		}
	}
	s.queue = slices.DeleteFunc(s.queue, func(id domain.CheckID) bool { _, ok := wanted[id]; return !ok })
	ending := make(map[string]bool)
	for id, dir := range s.running {
		if _, ok := wanted[id]; ok {
			continue
		}
		if !s.stopped[id] {
			s.stopped[id] = true
			s.runner.Stop(id)
		}
		ending[dir] = true
	}
	for _, id := range s.waiting() {
		if c := wanted[id]; len(s.running) < s.max && !ending[c.Dir] {
			s.running[id] = c.Dir
			s.runner.Start(c, s.envs[c.Job])
		}
	}
	return !slices.Equal(waited, s.waiting())
}

func (s *checkService) waiting() []domain.CheckID {
	var out []domain.CheckID
	for _, id := range s.queue {
		if s.waits(id) {
			out = append(out, id)
		}
	}
	return out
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
