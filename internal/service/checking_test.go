package service

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func (c *testClient) agentIn(pane domain.PaneID) domain.Agent {
	c.t.Helper()
	for _, w := range c.windows() {
		if w.Pane == pane {
			return w.Agent
		}
	}
	c.t.Fatal("its window is gone")
	return domain.Agent{}
}

func TestAnAgentIsAtWorkWhileItsTaskIsChecked(t *testing.T) {
	t.Parallel()
	for name, led := range map[string]bool{"with a leader": true, "without one": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, c, checks, api := checkedJob(t, func(a *domain.ApplyJob) { a.Lead = led })
			calls := h.callsFor(api)
			checking := func(want bool) {
				t.Helper()
				if a := c.agentIn(api); a.State != domain.AgentWorking || a.Checked != want || a.Attention() || (a.Message.ForUser() == "checking") != want {
					t.Errorf("it shows as %+v", a)
				}
			}
			c.done(api, "GET /x")
			checking(false) // its turn is not over
			h.rests(api)
			check, _ := checks.nth(t, 1)
			h.pass(c, time.Hour)
			checking(true)

			// It hears that the check failed before it shows as anything else.
			checks.end(check.ID, red)
			h.types(api, 2, "its check failed, with exit code 1")
			checking(false)
			h.works(api)
			c.done(api, "GET /x, better")
			h.rests(api)
			check, _ = checks.nth(t, 2)
			checking(true)
			if n := calls.n(); n != 0 {
				t.Errorf("it called the user %d times while its task was checked", n)
			}

			checks.end(check.ID, domain.CheckFailure{})
			eventually(t, func() bool { return c.task("api").State == domain.TaskDone })
			if a := c.agentIn(api); !a.Done() || a.Checked || a.Message.ForUser() != "" || a.Hushed != led {
				t.Errorf("once it is done it shows as %+v", a)
			}
			want := 1
			if led {
				want = 0 // its leader hears of it
			}
			if n := calls.n(); n != want {
				t.Errorf("it called the user %d times once it was done, want %d", n, want)
			}
		})
	}
}

func TestAnAgentWhoseTurnFailedIsAtWorkWhileItsTaskIsChecked(t *testing.T) {
	t.Parallel()
	h, c, checks, api := checkedJob(t, nil)
	c.done(api, "GET /x")
	h.fails(api, overloads)
	check, _ := checks.nth(t, 1)
	if a := c.agentIn(api); a.State != domain.AgentWorking || a.Failed || a.Message.ForUser() != "checking" {
		t.Errorf("it shows as %+v", a)
	}
	// Its task is done all the same, and then the failure is its own.
	checks.end(check.ID, domain.CheckFailure{})
	eventually(t, func() bool { return c.task("api").State == domain.TaskDone })
	if a := c.agentIn(api); !a.Failed || a.Message.ForUser() != "overloaded" {
		t.Errorf("once it is done it shows as %+v", a)
	}
}

func TestAnAgentThatAsksWhileItsTaskIsCheckedShowsThat(t *testing.T) {
	t.Parallel()
	h, c, _, api := checkedJob(t, func(a *domain.ApplyJob) { a.Lead = false })
	c.done(api, "GET /x")
	h.rests(api)
	if a := c.agentIn(api); a.Message.ForUser() != "checking" {
		t.Fatalf("it shows as %+v", a)
	}
	h.agentIs(api, domain.AgentBlocked, "Allow it?")
	if a := c.agentIn(api); a.State != domain.AgentBlocked || a.Checked || a.Message.ForUser() != "Allow it?" {
		t.Errorf("it shows as %+v", a)
	}
}
