package service

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
)

func (c *testClient) pause()  { c.t.Helper(); c.must(domain.PauseJob{Name: "csv-export"}) }
func (c *testClient) resume() { c.t.Helper(); c.must(domain.ResumeJob{Name: "csv-export"}) }

func (h *harness) typedNothing(pane domain.PaneID, but int) {
	h.t.Helper()
	if p, _ := h.pasted(pane); len(p) != but {
		h.t.Fatalf("typed %q into %d, want %d things", p, pane, but)
	}
}

func TestACheckThatAPauseEndedRunsAgainOnceTheJobGoesOn(t *testing.T) {
	t.Parallel()
	h, c, checks, api := checkedJob(t, nil)
	c.done(api, "GET /x")
	first, _ := checks.nth(t, 1)
	c.pause()
	eventually(t, func() bool {
		checks.mu.Lock()
		defer checks.mu.Unlock()
		return slices.Equal(checks.stopped, []domain.CheckID{first.ID})
	})
	h.rests(api)
	c.resume()
	// Only now has the run that was ended come to its end.
	checks.end(first.ID, red)
	again, _ := checks.nth(t, 2)
	if again.ID == first.ID || again.Command != first.Command {
		t.Errorf("ran %+v after %+v", again, first)
	}
	if got := c.task("api"); got.State != domain.TaskChecking || got.Tries != 0 {
		t.Errorf("the task is %s, tried %d times", got.State, got.Tries)
	}
	checks.end(again.ID, domain.CheckFailure{})
	h.types(1, 1, `The task "api"`)
	h.types(api, 1, "build it")
}

func TestATaskThatRetriesWaitsForItsJobToGoOn(t *testing.T) {
	t.Parallel()
	h, c, _, api := checkedJob(t, nil)
	h.fails(api, overloads)
	c.retries("api", 1)
	c.pause()
	// Nobody deals with its failure for now, so it shows.
	c.agentUntil(api, func(a domain.Agent) bool { return a.Failed })
	h.pass(c, time.Hour)
	h.typedNothing(api, 1)
	c.resume()
	h.types(api, 2, goOn)
}

func TestAnAgentIsNotRemindedOfItsTaskWhileTheJobIsPaused(t *testing.T) {
	t.Parallel()
	h, c, _, api := checkedJob(t, nil)
	c.pause()
	h.rests(api)
	h.pass(c, time.Hour)
	h.typedNothing(api, 1)
	c.resume()
	h.pass(c, time.Second)
	h.typedNothing(api, 1)
	h.pass(c, taskGrace)
	h.types(api, 2, "is still open")
}

func TestALeaderHearsNothingOfAPausedJob(t *testing.T) {
	t.Parallel()
	h, c, _, api := checkedJob(t, nil)
	c.pause()
	h.asks(api, "r1", agent.Input, pickOne("Which format?"))
	c.agentUntil(api, asksLeader)
	h.pass(c, time.Minute)
	h.typedNothing(1, 0)
	c.resume()
	h.types(1, 1, "Which format?")
}

func TestAStuckTaskThatWasHelpedDuringAPauseIsAtWorkOnceTheJobGoesOn(t *testing.T) {
	t.Parallel()
	h, c, _, api := checkedJob(t, nil)
	c.pause()
	c.must(domain.EndTask{From: api, State: domain.TaskStuck, Report: "which format?"})
	h.rests(api)
	h.pass(c, time.Minute)
	h.works(api)
	if got := c.task("api"); got.State != domain.TaskStuck {
		t.Fatalf("while the job is paused it is %s", got.State)
	}
	c.resume()
	eventually(t, func() bool { return c.task("api").State == domain.TaskWorking })
	h.typedNothing(1, 0)
}

func TestWhoeverWaitsHearsThatTheJobIsPaused(t *testing.T) {
	t.Parallel()
	h, c, _, api := checkedJob(t, nil)
	job := h.connect()
	jobs := job.c.Request(domain.ShowJob{Name: "csv-export", Wait: true})
	task := h.connect()
	tasks := task.c.Request(domain.ShowTask{Name: "api", Wait: true})
	c.must(domain.ListJobs{})
	c.must(domain.PauseJob{Name: "csv-export", From: 1})
	for _, r := range []domain.Result{result(t, jobs), result(t, tasks)} {
		if r.Err != nil || len(r.Jobs) != 1 || r.Jobs[0].Why != "paused by its leader" {
			t.Errorf("got %+v", r)
		}
	}
	for _, cmd := range []domain.Command{
		domain.ResumeJob{Name: "csv-export", From: api}, domain.PauseJob{Name: "csv-export", From: 1},
	} {
		if r := result(t, c.c.Request(cmd)); r.Err == nil || !strings.Contains(r.Err.Error(), "csv-export") {
			t.Errorf("%T came to %+v", cmd, r)
		}
	}
	if j := c.must(domain.ListJobs{}).Jobs[0]; j.Status() != "paused" {
		t.Errorf("it is %s", j.Status())
	}
}
