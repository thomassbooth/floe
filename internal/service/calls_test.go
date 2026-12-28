package service

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// saysAndRests ends a turn of the agent in a pane with a last message.
func (h *harness) saysAndRests(pane domain.PaneID, said string) {
	h.t.Helper()
	h.agents[pane].says(observed.TurnEnded{How: agent.Completed, Said: said})
}

// takes has the agent in a pane take in the nth thing typed to it, and rest with a last message.
func (h *harness) takes(pane domain.PaneID, n int, want, said string) {
	h.t.Helper()
	h.types(pane, n, want)
	h.works(pane)
	h.saysAndRests(pane, said)
}

var reasons = map[domain.CallReason]string{
	domain.CallState: "state", domain.CallAsks: "asks", domain.CallJobDone: "job done", domain.CallJobHalted: "halted",
	domain.CallCheckFailed: "check failed", domain.CallTaskStuck: "stuck", domain.CallTaskStopped: "stopped",
}

// calls returns what the user was called for since it was last asked, such as "1 job done".
func (c caller) calls() []string {
	var out []string
	for quiet := time.After(150 * time.Millisecond); ; {
		select {
		case ev := <-c.c.Events():
			if e, ok := ev.(domain.AgentNeedsYou); ok {
				out = append(out, fmt.Sprintf("%d %s", e.Agent.Pane, reasons[e.Agent.Agent.Call.Reason]))
			}
		case <-quiet:
			return out
		}
	}
}

func (c caller) want(what string, want ...string) {
	c.t.Helper()
	if got := c.calls(); !slices.Equal(got, want) {
		c.t.Errorf("%s: the user was called for %q, want %q", what, got, want)
	}
}

// ledJob is the job csv-export that the agent in pane 1 leads, whose task button comes
// after api, with agents in the panes that are returned.
func ledJob(t *testing.T) (h *harness, c *testClient, user caller, api, button domain.PaneID) {
	t.Helper()
	h, c = crew(t)
	user = h.callsFor(0)
	apply := csvExport()
	apply.From, apply.Lead = 1, true
	tasks := c.must(apply).Jobs[0].Tasks
	api, button = tasks[0].Agent.Pane, tasks[1].Agent.Pane
	h.rests(api)
	h.rests(button)
	h.types(api, 1, "build it")
	return h, c, user, api, button
}

func (h *harness) finishes(c *testClient, pane domain.PaneID) {
	h.t.Helper()
	h.works(pane)
	c.must(domain.EndTask{From: pane, State: domain.TaskDone, Report: "ok"})
	h.saysAndRests(pane, "I did it. Anything else?")
}

// userTypes sends a line to the agent in a pane.
func (h *harness) userTypes(pane domain.PaneID) {
	h.t.Helper()
	h.connect().must(domain.Scripted{Pane: pane, Command: domain.SendKeys{Keys: []domain.Key{{Text: "x", Code: 'x'}, {Code: domain.KeyEnter}}}})
}

func TestAJobCallsTheUserOnce(t *testing.T) {
	h, c, user, api, button := ledJob(t)
	h.finishes(c, api)
	h.takes(1, 1, `The task "api"`, "One is done.")
	h.types(button, 1, "add it")
	if a := c.agentUntil(1, domain.Agent.Done); !a.Attention() {
		t.Error("the leader does not count as done")
	}
	c.agentUntil(api, domain.Agent.Done)
	user.want("while it goes on")
	h.finishes(c, button)
	h.types(1, 2, "are done, 2 of 2")
	user.want("before its leader has reported")
	h.takes(1, 2, "", "All is done.")
	user.want("once it is done", "1 job done")

	h.pass(c, time.Hour)
	for pane, name := range map[domain.PaneID]string{button: "its agent", 1: "its leader"} {
		h.works(pane)
		h.saysAndRests(pane, "The build has ended.")
		user.want("after "+name+" went on by itself", fmt.Sprintf("%d state", pane))
	}
	h.userTypes(button)
	h.works(button)
	h.saysAndRests(button, "Yes.")
	user.want("after the user typed to its agent", fmt.Sprintf("%d state", button))
}

func TestALeaderInMidJobCallsForWhatItAsks(t *testing.T) {
	for name, tc := range map[string]struct {
		rest func(h *harness)
		want []string
	}{
		"nothing":            {func(h *harness) { h.saysAndRests(1, "One is done.") }, nil},
		"a question":         {func(h *harness) { h.saysAndRests(1, "One is done.\n\nCSV or JSON?") }, []string{"1 asks"}},
		"it did not say":     {func(h *harness) { h.rests(1) }, []string{"1 state"}},
		"it was interrupted": {func(h *harness) { h.agents[1].says(observed.TurnEnded{How: agent.Interrupted}) }, []string{"1 state"}},
		"its turn failed":    {func(h *harness) { h.fails(1, overloads) }, []string{"1 state"}},
		"the user typed too": {func(h *harness) { h.userTypes(1); h.saysAndRests(1, "One is done.") }, []string{"1 state"}},
		"an agent typed too": {func(h *harness) {
			h.connect().must(domain.PromptAgent{Pane: 1, Text: "?"})
			h.saysAndRests(1, "One is done.")
		}, []string{"1 state"}},
		"its own agent typed too": {func(h *harness) {
			for _, w := range h.connect().must(domain.ListWindows{}).Windows {
				if w.Leader == 1 {
					h.connect().must(domain.PromptAgent{Pane: 1, Text: "?", From: w.Pane})
					break
				}
			}
			h.saysAndRests(1, "One is done.")
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			h, c, user, api, button := ledJob(t)
			h.finishes(c, api)
			h.types(button, 1, "add it")
			h.works(button)
			h.types(1, 1, `The task "api"`)
			h.works(1)
			tc.rest(h)
			user.want(name, tc.want...)
			h.pass(c, time.Hour)
			user.want("later")
		})
	}
}

func TestTheUserTypesToALeaderWhileNewsIsOnItsWay(t *testing.T) {
	h, c, user, api, button := ledJob(t)
	h.host.setDeaf(1, true)
	h.finishes(c, api)
	h.pass(c, time.Second)
	h.userTypes(1)
	h.host.setDeaf(1, false)
	h.types(button, 1, "add it")
	h.works(button)
	h.works(1)
	h.pass(c, time.Second)
	h.told(1, 0)
	h.saysAndRests(1, "It goes well.")
	user.want("for the user's turn", "1 state")
	h.takes(1, 1, `The task "api"`, "One is done.")
	user.want("for the news")
}

func TestATurnTakesInAllThatIsDone(t *testing.T) {
	h, c, user, api, button := ledJob(t)
	h.works(1)
	h.finishes(c, api)
	h.types(button, 1, "add it")
	h.finishes(c, button)
	h.saysAndRests(1, "I looked at the file.")
	h.takes(1, 1, "are done, 2 of 2", "All is done.")
	user.want("once", "1 state", "1 job done")
}

func TestALeaderThatWaitedForItsJobCallsOnce(t *testing.T) {
	h, c, user, api, button := ledJob(t)
	h.userTypes(1)
	h.works(1)
	reply := c.c.Request(domain.ShowJob{Name: "csv-export", Wait: true, From: 1})
	h.finishes(c, api)
	h.types(button, 1, "add it")
	h.finishes(c, button)
	result(t, reply)
	h.saysAndRests(1, "All is done.")
	h.pass(c, time.Minute)
	h.told(1, 0)
	user.want("in the user's own turn", "1 job done")
}

func TestAJobThatIsDoneAgainCallsAgain(t *testing.T) {
	h, c, user, api, button := ledJob(t)
	h.works(1)
	h.finishes(c, api)
	h.types(button, 1, "add it")
	h.finishes(c, button)
	h.saysAndRests(1, "I looked at it.")
	user.want("as it knows of nothing yet", "1 state")
	h.takes(1, 1, "are done, 2 of 2", "All is done.")
	user.want("first", "1 job done")
	c.must(domain.GiveTask{Pane: api, Name: "fix", Prompt: "fix it", From: 1})
	h.types(api, 2, "fix it")
	user.want("with more to do")
	h.finishes(c, api)
	h.takes(1, 2, "", "That too.")
	h.pass(c, time.Minute)
	user.want("again", "1 job done")
}

func TestALeaderThatLeavesAJobAtAStandstillCalls(t *testing.T) {
	setup := func(t *testing.T) (*harness, *testClient, caller, domain.PaneID) {
		h, c, user, api, _ := ledJob(t)
		h.works(api)
		c.must(domain.EndTask{From: api, State: domain.TaskStuck, Report: "which name?"})
		h.saysAndRests(api, "I am stuck.")
		h.types(1, 1, "is stuck")
		h.works(1)
		user.want("as its leader hears")
		return h, c, user, api
	}
	t.Run("without help", func(t *testing.T) {
		h, _, user, _ := setup(t)
		h.saysAndRests(1, "It is stuck.")
		user.want("as nothing goes on", "1 halted")
	})
	t.Run("that asks", func(t *testing.T) {
		h, _, user, _ := setup(t)
		h.saysAndRests(1, "Which name?")
		user.want("once", "1 asks")
	})
	t.Run("with help", func(t *testing.T) {
		h, c, user, api := setup(t)
		h.pass(c, time.Second)
		c.must(domain.PromptAgent{Pane: api, Text: "take csv"})
		h.saysAndRests(1, "I helped it.")
		user.want("as it goes on")
		h.finishes(c, api)
		user.want("once the task is done")
	})
	t.Run("by dropping its last task", func(t *testing.T) {
		h, c, user, _ := setup(t)
		c.must(domain.DropTask{Name: "button", From: 1})
		c.must(domain.DropTask{Name: "api", From: 1})
		h.saysAndRests(1, "I dropped them.")
		user.want("as there is nothing left to do", "1 halted")
	})
}

func TestADroppedTaskCanBeTheLast(t *testing.T) {
	h, c, user, api, _ := ledJob(t)
	h.finishes(c, api)
	h.takes(1, 1, `The task "api"`, "One is done.")
	user.want("before")
	c.must(domain.DropTask{Name: "button"})
	h.takes(1, 2, "are done, 1 of 1", "All is done.")
	user.want("once", "1 job done")
}

func TestTheAgentOfALeadersTaskIsTheUsersOnceTheyType(t *testing.T) {
	h, _, user, api, _ := ledJob(t)
	h.works(api)
	h.userTypes(api)
	h.saysAndRests(api, "As you say.")
	user.want("for its rest", fmt.Sprintf("%d state", api))
}

func TestAPermissionInAJobStillCalls(t *testing.T) {
	h, _, user, api, _ := ledJob(t)
	h.agentIs(api, domain.AgentBlocked, "Run rm?")
	user.want("for it", fmt.Sprintf("%d state", api))
}

func TestAJobWithoutALeader(t *testing.T) {
	setup := func(t *testing.T) (*harness, *testClient, caller, domain.PaneID, domain.PaneID) {
		h, c := crew(t)
		user := h.callsFor(0)
		tasks := c.must(csvExport()).Jobs[0].Tasks
		api, button := tasks[0].Agent.Pane, tasks[1].Agent.Pane
		h.rests(api)
		h.rests(button)
		h.types(api, 1, "build it")
		return h, c, user, api, button
	}
	t.Run("is done", func(t *testing.T) {
		h, c, user, api, button := setup(t)
		h.works(api)
		c.must(domain.EndTask{From: api, State: domain.TaskDone, Report: "ok"})
		h.saysAndRests(api, "Done.")
		h.types(button, 1, "add it")
		user.want("with one to go")
		h.works(button)
		c.must(domain.EndTask{From: button, State: domain.TaskDone, Report: "ok"})
		user.want("at once", fmt.Sprintf("%d job done", button))
		h.saysAndRests(button, "Done. More?")
		h.pass(c, time.Hour)
		user.want("as its agent rests")
	})
	t.Run("is stuck", func(t *testing.T) {
		h, c, user, api, _ := setup(t)
		h.works(api)
		c.must(domain.EndTask{From: api, State: domain.TaskStuck, Report: "which name?"})
		h.saysAndRests(api, "Which name?")
		h.pass(c, time.Hour)
		user.want("once", fmt.Sprintf("%d stuck", api))
	})
	t.Run("stops", func(t *testing.T) {
		h, c, user, api, _ := setup(t)
		h.takes(api, 1, "", "I wrote it.")
		user.want("as it only rests")
		h.pass(c, taskGrace)
		h.takes(api, 2, "still open", "Yes.")
		h.pass(c, taskGrace)
		user.want("once", fmt.Sprintf("%d stopped", api))
	})
	t.Run("does not say what it said", func(t *testing.T) {
		h, _, user, api, _ := setup(t)
		h.works(api)
		h.rests(api)
		user.want("once", fmt.Sprintf("%d state", api))
	})
	t.Run("asks in its text", func(t *testing.T) {
		h, _, user, api, _ := setup(t)
		h.takes(api, 1, "", "CSV or JSON?")
		user.want("once", fmt.Sprintf("%d asks", api))
	})
	t.Run("fails", func(t *testing.T) {
		h, _, user, api, _ := setup(t)
		h.works(api)
		h.fails(api, observed.TurnEnded{How: agent.Failed, Why: "log in"})
		user.want("once", fmt.Sprintf("%d state", api))
	})
}

func TestTheCheckOfAJobComesFirst(t *testing.T) {
	setup := func(t *testing.T, lead bool) (*harness, *testClient, *fakeChecks, caller, domain.PaneID) {
		h, c, checks, api := checkedJob(t, func(a *domain.ApplyJob) {
			a.Spec.Tasks[0].Check = ""
			a.Spec.Check = "make test"
			if a.Lead = lead; !lead {
				a.From = 0
			}
		})
		user := h.callsFor(0)
		c.must(domain.EndTask{From: api, State: domain.TaskDone, Report: "ok"})
		h.saysAndRests(api, "Done.")
		return h, c, checks, user, api
	}
	t.Run("with a leader", func(t *testing.T) {
		h, _, checks, user, _ := setup(t, true)
		h.takes(1, 1, "its check passes", "It is being checked.")
		user.want("while it runs")
		check, _ := checks.nth(t, 1)
		checks.end(check.ID, red)
		h.takes(1, 2, "failed", "It failed.")
		user.want("as its leader leaves it so", "1 halted")
	})
	t.Run("without a leader", func(t *testing.T) {
		h, c, checks, user, api := setup(t, false)
		user.want("while it runs")
		check, _ := checks.nth(t, 1)
		checks.end(check.ID, red)
		user.want("as it failed", fmt.Sprintf("%d check failed", api))
		again := csvExport()
		again.Spec.Tasks = again.Spec.Tasks[:1]
		c.must(again)
		check, _ = checks.nth(t, 2)
		checks.end(check.ID, domain.CheckFailure{})
		h.pass(c, time.Minute)
		user.want("as it passed", fmt.Sprintf("%d job done", api))
	})
}

func TestTasksGivenByHand(t *testing.T) {
	t.Run("by the user", func(t *testing.T) {
		h, c := crew(t)
		user := h.callsFor(0)
		c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it"})
		h.types(2, 1, "build it")
		h.finishes(c, 2)
		user.want("once", "2 job done")
	})
	t.Run("two by the user", func(t *testing.T) {
		h, c := crew(t)
		user := h.callsFor(0)
		c.must(domain.GiveTask{Pane: 1, Name: "a", Prompt: "do a"})
		c.must(domain.GiveTask{Pane: 2, Name: "b", Prompt: "do b"})
		h.types(1, 1, "do a")
		h.types(2, 1, "do b")
		h.finishes(c, 1)
		h.pass(c, time.Minute)
		user.want("for the first", "1 job done")
		h.finishes(c, 2)
		h.pass(c, time.Minute)
		user.want("for the second", "2 job done")
	})
	t.Run("by an agent", func(t *testing.T) {
		h, c := crew(t)
		user := h.callsFor(0)
		c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
		h.types(2, 1, "build it")
		h.finishes(c, 2)
		h.takes(1, 1, `The task "api"`, "It is done.")
		user.want("once", "1 job done")
	})
}

func TestALeaderThatIsGoneOrNeverBeginsDoesNotHideThatItsJobIsDone(t *testing.T) {
	t.Run("gone", func(t *testing.T) {
		h, c, user, api, button := ledJob(t)
		h.finishes(c, api)
		h.takes(1, 1, `The task "api"`, "One is done.")
		h.agentIs(1, domain.AgentNone, "")
		h.host.setBusy(1, false)
		h.finishes(c, button)
		h.pass(c, taskGrace+time.Second)
		user.want("once", fmt.Sprintf("%d job done", button))
	})
	t.Run("never begins", func(t *testing.T) {
		h, c, user, api, button := ledJob(t)
		h.finishes(c, api)
		h.takes(1, 1, `The task "api"`, "One is done.")
		h.finishes(c, button)
		h.types(1, 2, "are done, 2 of 2")
		h.pass(c, taskGrace+time.Second)
		user.want("once", fmt.Sprintf("%d job done", button))
	})
}

func TestALeaderBelowALeaderCallsForItsOwnJob(t *testing.T) {
	h, c := crew(t)
	c.must(domain.GiveTask{Pane: 2, Name: "part", Prompt: "do it", From: 1})
	h.types(2, 1, "do it")
	h.finishes(c, 2)
	user := h.callsFor(0)
	apply := csvExport()
	apply.From, apply.Lead = 2, true
	apply.Spec.Tasks = apply.Spec.Tasks[:1]
	delete(apply.Agents, "button")
	api := c.must(apply).Jobs[0].Tasks[0].Agent.Pane
	h.rests(api)
	h.types(api, 1, "build it")
	h.takes(1, 1, `The task "part"`, "It is done.")
	user.want("for the outer job", "1 job done")
	c.must(domain.Scripted{Pane: 1, Command: domain.FocusWindow{}}) // or someone looks at the other
	h.finishes(c, api)
	h.takes(2, 2, "are done, 1 of 1", "All is done.")
	h.pass(c, time.Minute)
	user.want("for the inner one, of which the other leader does not hear", "2 job done")
}

func TestALeaderDoesNotHideWhatIsStuckOrFailed(t *testing.T) {
	stuck := func(t *testing.T) (*harness, *testClient, caller, domain.PaneID) {
		h, c, user, api, _ := ledJob(t)
		h.works(api)
		c.must(domain.EndTask{From: api, State: domain.TaskStuck, Report: "which name?"})
		h.saysAndRests(api, "I am stuck.")
		h.types(1, 1, "is stuck")
		return h, c, user, api
	}
	exits := func(h *harness, c *testClient) {
		h.agentIs(1, domain.AgentNone, "")
		h.host.setBusy(1, false)
		h.pass(c, taskGrace+time.Second)
		h.pass(c, time.Hour)
	}
	t.Run("as it never begins on it", func(t *testing.T) {
		h, c, user, api := stuck(t)
		h.pass(c, taskGrace+time.Second)
		user.want("once", fmt.Sprintf("%d stuck", api))
		h.works(1)
		h.saysAndRests(1, "It is stuck.")
		h.pass(c, time.Hour)
		user.want("as it begins late")
	})
	t.Run("as its agent exits", func(t *testing.T) {
		h, c, user, api := stuck(t)
		h.works(1)
		exits(h, c)
		user.want("once", fmt.Sprintf("%d stuck", api))
	})
	t.Run("once it has called for it", func(t *testing.T) {
		h, c, user, _ := stuck(t)
		h.works(1)
		h.saysAndRests(1, "It is stuck.")
		exits(h, c)
		user.want("once", "1 halted")
	})
	t.Run("in a check of the job", func(t *testing.T) {
		h, c, checks, api := checkedJob(t, func(a *domain.ApplyJob) {
			a.Spec.Tasks[0].Check, a.Spec.Check, a.Lead = "", "make test", true
		})
		user := h.callsFor(0)
		c.must(domain.EndTask{From: api, State: domain.TaskDone, Report: "ok"})
		h.saysAndRests(api, "Done.")
		h.takes(1, 1, "its check passes", "It is being checked.")
		check, _ := checks.nth(t, 1)
		checks.end(check.ID, red)
		h.types(1, 2, "failed")
		h.pass(c, taskGrace+time.Second)
		h.pass(c, time.Hour)
		user.want("once", fmt.Sprintf("%d check failed", api))
	})
}

func TestAnAgentWhoseTaskIsOverIsAsOneWithout(t *testing.T) {
	h, c := crew(t)
	user := h.callsFor(0)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it"})
	h.types(2, 1, "build it")
	h.finishes(c, 2)
	user.want("as the task is done", "2 job done")
	c.must(domain.Scripted{Pane: 1, Command: domain.FocusWindow{}})
	h.pass(c, time.Hour)
	h.works(2)
	h.saysAndRests(2, "The build that I left running failed.")
	user.want("as it went on by itself", "2 state")
}

func TestADraftOfTheUsersThatFloeSendsMakesTheTurnTheirs(t *testing.T) {
	h, c, user, api, button := ledJob(t)
	h.connect().must(domain.Scripted{Pane: 1, Command: domain.SendKeys{Keys: []domain.Key{{Text: "also rename it", Code: 'a'}}}})
	h.finishes(c, api)
	h.types(button, 1, "add it")
	h.works(button)
	h.pass(c, draftGrace+time.Second)
	h.takes(1, 1, `The task "api"`, "One is done, and I renamed it.")
	user.want("once", "1 state")
}
