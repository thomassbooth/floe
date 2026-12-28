package service

import (
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

var overloads = observed.TurnEnded{How: agent.Failed, Why: "overloaded", Kind: agent.Passing}

// fails has the turn of the agent in a pane fail.
func (h *harness) fails(pane domain.PaneID, how observed.TurnEnded) {
	h.t.Helper()
	h.works(pane)
	h.agents[pane].says(how)
}

// retries waits until a task is to be tried again, which is not due yet.
func (c *testClient) retries(name string, tries int) domain.Task {
	c.t.Helper()
	got := c.task(name)
	if !got.Retrying() || got.Tries != tries {
		c.t.Fatalf("%s is %s, tried %d times: %s", name, got.Status(), got.Tries, got.Report)
	}
	return got
}

func retryAtMost(times int) func(*domain.ApplyJob) {
	return func(a *domain.ApplyJob) { a.Spec.Tasks[0].Retry = domain.Retry{Set: true, Times: times} }
}

const goOn = "Go on with it where you left off"

func TestATaskPassesAfterTwoFailedTurns(t *testing.T) {
	h, c, checks, api := checkedJob(t, nil)
	h.fails(api, overloads)
	c.retries("api", 1)
	h.pass(c, 29*time.Second)
	h.types(api, 1, "build it")
	h.pass(c, time.Second)
	h.types(api, 2, goOn)
	h.fails(api, overloads)
	c.retries("api", 2)
	h.pass(c, 59*time.Second)
	h.types(api, 2, goOn)
	h.pass(c, time.Second)
	h.types(api, 3, goOn)
	if p, _ := h.pasted(1); len(p) != 0 {
		t.Errorf("its leader was told %q", p)
	}
	h.works(api)
	c.done(api, "GET /x")
	h.rests(api)
	check, _ := checks.nth(t, 1)
	checks.end(check.ID, domain.CheckFailure{})
	h.types(1, 1, "> GET /x")
}

func TestATaskThatFailsTooOftenStops(t *testing.T) {
	h, c, _, api := checkedJob(t, retryAtMost(1))
	h.fails(api, overloads)
	c.retries("api", 1)
	h.pass(c, 30*time.Second)
	h.types(api, 2, goOn)
	h.fails(api, overloads)
	h.types(1, 1, "it was tried 2 times, and the last time its turn failed: overloaded")
	h.pass(c, time.Hour)
	h.types(api, 2, goOn)
}

func TestAFailedCheckAndAFailedTurnCountTogether(t *testing.T) {
	h, c, checks, api := checkedJob(t, retryAtMost(2))
	c.done(api, "GET /x")
	h.rests(api)
	check, _ := checks.nth(t, 1)
	checks.end(check.ID, red)
	h.types(api, 2, "its check failed")
	h.pass(c, time.Millisecond)
	h.fails(api, overloads)
	c.retries("api", 2)
	h.pass(c, 30*time.Second)
	h.types(api, 3, goOn)
	h.fails(api, overloads)
	h.types(1, 1, "it was tried 3 times, and the last time its turn failed: overloaded. Before that, its check failed")
}

func TestATaskThatIsNeverRetriedStopsWithItsTurn(t *testing.T) {
	h, c, _, api := checkedJob(t, retryAtMost(0))
	h.fails(api, overloads)
	h.types(1, 1, "its turn failed: overloaded")
	h.pass(c, time.Hour)
	h.types(api, 1, "build it")
}

func TestATaskWhoseTurnFailsWhileItIsCheckedWaitsToHearOfThat(t *testing.T) {
	h, c, checks, api := checkedJob(t, nil)
	c.done(api, "GET /x")
	h.agents[api].says(overloads)
	check, _ := checks.nth(t, 1)
	checks.end(check.ID, red)
	eventually(t, func() bool { return c.task("api").Retrying() })
	h.pass(c, 30*time.Second)
	h.types(api, 2, "its check failed, with exit code 1")
	if got := c.task("api"); got.Untold || got.Retrying() {
		t.Errorf("got %+v", got)
	}
}

func TestATaskWaitsForItsLimitToReset(t *testing.T) {
	limited := observed.TurnEnded{How: agent.Failed, Why: "limit", Kind: agent.Limited}
	begin := func(t *testing.T) (*harness, *testClient, domain.PaneID) {
		h, c, _, api := checkedJob(t, nil)
		limited.Resets = h.clock.Now().Add(2 * time.Hour)
		h.fails(api, limited)
		c.retries("api", 1)
		h.pass(c, 2*time.Hour)
		h.types(api, 1, "build it")
		return h, c, api
	}
	t.Run("then goes on", func(t *testing.T) {
		h, c, api := begin(t)
		h.pass(c, 5*time.Minute)
		h.types(api, 2, goOn)
	})
	t.Run("unless its agent did by itself", func(t *testing.T) {
		h, c, api := begin(t)
		h.works(api)
		if got := c.task("api"); got.Retrying() || got.Tries != 0 {
			t.Errorf("got %+v", got)
		}
		h.pass(c, time.Hour)
		h.types(api, 1, "build it")
	})
	t.Run("and stops if it does not say when", func(t *testing.T) {
		h, _, _, api := checkedJob(t, nil)
		h.fails(api, observed.TurnEnded{How: agent.Failed, Why: "limit", Kind: agent.Limited})
		h.types(1, 1, "It did not say when its limit resets")
	})
}

func TestATaskThatNeedsAPersonStops(t *testing.T) {
	for name, kind := range map[string]agent.FailureKind{"unknown": agent.FailureUnknown, "needs a person": agent.NeedsPerson} {
		t.Run(name, func(t *testing.T) {
			h, _, _, api := checkedJob(t, nil)
			h.fails(api, observed.TurnEnded{How: agent.Failed, Why: "no", Kind: kind})
			h.types(1, 1, "its turn failed: no")
		})
	}
}

func TestAnInterruptedTurnIsNotTriedAgain(t *testing.T) {
	h, c, _, api := checkedJob(t, nil)
	h.fails(api, overloads)
	c.retries("api", 1)
	h.pass(c, 30*time.Second)
	h.types(api, 2, goOn)
	h.works(api)
	h.agents[api].says(observed.TurnEnded{How: agent.Interrupted})
	h.pass(c, interruptedGrace)
	h.types(1, 1, "it was interrupted")
	h.types(api, 2, goOn)
}

func TestWhatHappensWhileATaskWaitsToBeTriedAgain(t *testing.T) {
	for name, does := range map[string]func(*harness, *testClient, domain.PaneID){
		"someone types": func(h *harness, c *testClient, api domain.PaneID) {
			h.pass(c, 20*time.Second)
			c.must(domain.Scripted{Pane: api, Command: domain.SendKeys{Keys: []domain.Key{{Code: 'h', Text: "h"}}}})
			h.pass(c, draftGrace-time.Second)
			h.types(api, 1, "build it")
			h.pass(c, time.Second)
			h.types(api, 2, goOn)
		},
		"someone prompts it": func(h *harness, c *testClient, api domain.PaneID) {
			c.must(domain.PromptAgent{Pane: api, Text: "try the other model"})
			h.works(api)
			if got := c.task("api"); got.Retrying() || got.Tries != 0 || got.State != domain.TaskWorking {
				h.t.Errorf("got %+v", got)
			}
			// What comes of that is as if nothing had failed.
			h.rests(api)
			h.pass(c, taskGrace)
			h.types(api, 3, "still open")
		},
		"someone interrupts what they asked": func(h *harness, c *testClient, api domain.PaneID) {
			h.works(api)
			h.agents[api].says(observed.TurnEnded{How: agent.Interrupted})
			h.pass(c, interruptedGrace)
			h.types(1, 1, "it was interrupted")
			h.types(api, 1, "build it")
		},
		"it asks something": func(h *harness, c *testClient, api domain.PaneID) {
			h.agents[api].says(observed.Asked{Kind: agent.Permission, Text: "Allow it?"})
			h.pass(c, time.Hour)
			h.types(api, 1, "build it")
			if got := c.task("api"); got.Status() != "needs you" {
				h.t.Errorf("it is %s", got.Status())
			}
			// Once answered it works.
			h.works(api)
			if got := c.task("api"); got.Retrying() || got.Tries != 0 {
				h.t.Errorf("got %+v", got)
			}
		},
		"its window closes": func(h *harness, _ *testClient, api domain.PaneID) {
			h.host.Kill(api)
			h.types(1, 1, "its agent's window was closed. Before that, its turn failed: overloaded")
		},
		"its agent exits": func(h *harness, c *testClient, api domain.PaneID) {
			h.agentIs(api, domain.AgentNone, "")
			h.pass(c, taskGrace)
			h.types(1, 1, "its agent exited. Before that, its turn failed: overloaded")
		},
		"another agent takes its place": func(h *harness, c *testClient, api domain.PaneID) {
			h.agentIs(api, domain.AgentNone, "")
			h.agentIs(api, domain.AgentIdle, "")
			h.types(1, 1, "another agent or conversation took the place of its own")
			h.pass(c, time.Hour)
			h.types(api, 1, "build it")
		},
		"it begins another conversation": func(h *harness, c *testClient, api domain.PaneID) {
			a := h.agents[api]
			a.who.Conversation = "c1"
			a.says(observed.Began{})
			c.retries("api", 1) // it had only not told which it is in
			a.who.Conversation = "c2"
			a.says(observed.Began{})
			h.types(1, 1, "another agent or conversation took the place of its own")
			h.pass(c, time.Hour)
			h.types(api, 1, "build it")
		},
		"it is dropped": func(h *harness, c *testClient, api domain.PaneID) {
			c.must(domain.DropTask{Name: "api", From: 1})
			h.pass(c, time.Hour)
			h.types(api, 1, "build it")
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, c, _, api := checkedJob(t, nil)
			h.fails(api, overloads)
			c.retries("api", 1)
			does(h, c, api)
		})
	}
}

func TestTwoTasksThatFailAtOnceComeBackApart(t *testing.T) {
	rolls := []float64{0, 1}
	h := startWith(t, newFakeHost(), Options{Roll: func() float64 {
		roll := rolls[0]
		rolls = append(rolls[1:], roll)
		return roll
	}})
	twoWindows(h)
	c := h.connect()
	h.host.setBusy(1, true)
	h.agentIs(1, domain.AgentIdle, "")
	apply := csvExport()
	apply.From, apply.Lead = 1, true
	apply.Spec.Tasks[0].After, apply.Spec.Tasks[1].After = nil, nil
	panes := make([]domain.PaneID, 2)
	for i, task := range c.must(apply).Jobs[0].Tasks {
		panes[i] = task.Agent.Pane
		h.host.setBusy(panes[i], true)
		h.rests(panes[i])
		h.types(panes[i], 1, "[floe] Your task")
	}
	h.works(panes[0])
	h.works(panes[1])
	h.agents[panes[0]].says(overloads)
	h.agents[panes[1]].says(overloads)
	h.pass(c, 30*time.Second)
	h.types(panes[0], 2, goOn)
	h.types(panes[1], 1, "[floe] Your task")
	h.pass(c, 6*time.Second)
	h.types(panes[1], 2, goOn)
	for _, task := range c.must(domain.ListJobs{}).Jobs[0].Tasks {
		if task.State != domain.TaskWorking || task.Tries != 1 || strings.Contains(task.Report, "failed") {
			t.Errorf("got %+v", task)
		}
	}
}

func TestAFailureShowsOnlyOnceItsTaskHasStopped(t *testing.T) {
	h, c, _, api := checkedJob(t, retryAtMost(1))
	viewer := h.open()
	viewer.apply(domain.TerminalFocus{Focused: true})
	agentNow := func() domain.Agent {
		t.Helper()
		for _, w := range c.windows() {
			if w.Pane == api {
				return w.Agent
			}
		}
		t.Fatal("its window is gone")
		return domain.Agent{}
	}
	// quiet has what clients were told since it last ran, and none of it the failure.
	quiet := func() {
		t.Helper()
		viewer.apply(domain.CreateSession{Name: "marker" + h.clock.Now().Format("150405.000"), Detached: true})
		n := len(viewer.sessions.Sessions)
		for _, ev := range viewer.eventsUntil(func(ev domain.Event) bool {
			s, ok := ev.(domain.SessionsChanged)
			return ok && len(s.Sessions) > n
		}) {
			if e, ok := ev.(domain.AgentNeedsYou); ok && e.Agent.Pane == api {
				t.Errorf("it called the user: %+v", e.Agent.Agent)
			}
			if e, ok := ev.(domain.AgentsChanged); ok {
				for _, w := range e.Agents {
					if w.Pane == api && w.Agent.Failed {
						t.Error("it was sent as failed")
					}
				}
			}
		}
	}
	h.fails(api, overloads)
	c.retries("api", 1)
	if a := agentNow(); a.State != domain.AgentWorking || a.Attention() || a.Message != "" {
		t.Errorf("while it waits: %+v", a)
	}
	quiet()
	h.pass(c, 30*time.Second)
	h.types(api, 2, goOn)
	if a := agentNow(); a.State != domain.AgentWorking {
		t.Errorf("before it takes that in: %+v", a)
	}
	quiet()
	h.fails(api, overloads)
	if a := agentNow(); !a.Failed || !a.Unseen || a.Message != "overloaded" {
		t.Errorf("once its task has stopped: %+v", a)
	}
	viewer.eventsUntil(func(ev domain.Event) bool {
		e, ok := ev.(domain.AgentNeedsYou)
		return ok && e.Agent.Pane == api && e.Agent.Agent.Failed
	})
}

func TestAnAgentThatDoesNotGoOnWhenAskedIsNotLeftWaiting(t *testing.T) {
	h, c, _, api := checkedJob(t, nil)
	h.fails(api, overloads)
	c.retries("api", 1)
	h.pass(c, 30*time.Second)
	h.types(api, 2, goOn)
	h.pass(c, taskGrace)
	h.types(api, 3, "still open")
	h.pass(c, taskGrace)
	h.types(1, 1, "came to rest without saying that it is done")
}
