package cli

import (
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// slowChecks ends each check after a time, and says that it passed.
type slowChecks struct {
	takes time.Duration
	ended chan struct{}
	ends  []domain.CheckEnd
}

func (c *slowChecks) Start(check domain.Check, _ []string) {
	time.AfterFunc(c.takes, func() {
		c.ends = append(c.ends, domain.CheckEnd{ID: check.ID, Ran: true})
		c.ended <- struct{}{}
	})
}
func (c *slowChecks) Ended() <-chan struct{} { return c.ended }
func (c *slowChecks) TakeEnded() []domain.CheckEnd {
	ends := c.ends
	c.ends = nil
	return ends
}
func (c *slowChecks) Close() {}

// applyServer plans a job whose one check is run before the work, and begins it when asked.
type applyServer struct {
	Server
	applied int
}

func (s *applyServer) Request(cmd domain.Command) <-chan domain.Result {
	reply := make(chan domain.Result, 1)
	switch c := cmd.(type) {
	case domain.ApplyJob:
		plan := domain.JobPlan{Prove: []string{"tests"}, Added: []string{"api"}}
		r := domain.Result{Plan: &plan}
		if !c.DryRun {
			s.applied++
			r.Jobs = []domain.Job{{ID: 1, Name: "export", Goal: c.Spec.Goal}}
		}
		reply <- r
	default:
		reply <- domain.Result{}
	}
	return reply
}

// The server has a minute to answer once it is asked. The checks before the work, which
// whoever applies the job runs first, take as long as they do.
func TestTheTimeToApplyAJobBeginsOnceItsChecksBeforeTheWorkAreOver(t *testing.T) {
	spec := domain.JobSpec{Name: "export", Goal: "People can download any report",
		Criteria: []domain.CriterionSpec{{Name: "tests", Check: "make test", Before: domain.BeforePasses}},
		Tasks:    []domain.TaskSpec{{Name: "api", Agent: []string{"sh"}, Prompt: "Add the endpoint"}}}
	dir := t.TempDir()
	// Go begins to listen for signals the first time someone asks, which must not be
	// under the test's own clock.
	first := make(chan os.Signal, 1)
	signal.Notify(first, syscall.SIGUSR2)
	signal.Stop(first)
	var err error
	server := &applyServer{}
	out := printed(t, func() {
		synctest.Test(t, func(t *testing.T) {
			conn := &serverConn{client: server}
			checks := func() Checks { return &slowChecks{takes: 2 * applyTimeout, ended: make(chan struct{}, 1)} }
			err = conn.apply(domain.ApplyJob{Spec: spec, Dir: dir}, jobSource{file: "export.yaml"}, Options{Checks: checks, Worktrees: gitSays{}}, nil)
		})
	})
	if err != nil || server.applied != 1 || !strings.Contains(out, `The job "export" has begun.`) {
		t.Errorf("job apply: %v, applied %d times, and printed\n%s", err, server.applied, out)
	}
}
