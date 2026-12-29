package service

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

func pickOne(text string) *domain.Question {
	return &domain.Question{Kind: domain.QuestionChoice, Items: []domain.QuestionItem{{
		Text: text, Options: []domain.QuestionOption{{Label: "CSV", Description: "for sheets"}, {Label: "JSON"}},
	}}}
}

// asks has the agent in a pane open a question that a program can answer.
func (h *harness) asks(pane domain.PaneID, request agent.RequestID, kind agent.RequestKind, q *domain.Question) {
	h.t.Helper()
	if r := h.agents[pane].send(domain.ObserveAgent{Question: q}, observed.Asked{Request: request, Kind: kind, Text: q.Items[0].Text}); r.Err != nil {
		h.t.Fatal(r.Err)
	}
}

// agentUntil waits for what is listed of the agent in a pane.
func (c *testClient) agentUntil(pane domain.PaneID, ok func(domain.Agent) bool) domain.Agent {
	c.t.Helper()
	var last domain.Agent
	eventually(c.t, func() bool {
		for _, w := range c.windows() {
			if w.Pane == pane {
				last = w.Agent
			}
		}
		return ok(last)
	})
	return last
}

func asksLeader(a domain.Agent) bool { return a.AsksLeader && a.Question != nil }
func asksUser(a domain.Agent) bool   { return a.AsksUser() }

// atWork is a helper in pane 2 at work on a task that the agent in pane 1 gave, which rests.
func atWork(t *testing.T) (*harness, *testClient) {
	t.Helper()
	h, c := crew(t)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "floe task stuck")
	h.works(2)
	return h, c
}

func (c *testClient) statusIs(want string) {
	c.t.Helper()
	if got := c.task("api"); got.Status() != want {
		c.t.Errorf("the task is %q, want %q", got.Status(), want)
	}
}

func TestALeaderIsToldOnceOfEachQuestion(t *testing.T) {
	t.Parallel()
	h, c := atWork(t)
	h.works(1)
	h.asks(2, "r1", agent.Input, pickOne("Which format?"))
	c.agentUntil(2, asksLeader)
	c.statusIs("asks leader")
	h.pass(c, time.Minute)
	if p, _ := h.pasted(1); len(p) != 0 {
		t.Fatalf("it was told while it works: %q", p)
	}
	h.rests(1)
	h.types(1, 1, "> 1. CSV: for sheets\n> 2. JSON")
	h.works(1)
	h.rests(1)
	h.pass(c, time.Hour)
	h.types(1, 1, "Which format?")

	h.agents[2].says(observed.Settled{Request: "r1"})
	h.asks(2, "r2", agent.Input, pickOne("Which header?"))
	h.types(1, 2, "Which header?")
}

func TestAQuestionAnsweredMeanwhileIsNotTold(t *testing.T) {
	t.Parallel()
	h, c := atWork(t)
	h.works(1)
	h.asks(2, "r1", agent.Input, pickOne("Which format?"))
	c.agentUntil(2, asksLeader)
	h.agents[2].says(observed.Settled{Request: "r1"})
	if a := c.agentUntil(2, func(a domain.Agent) bool { return a.State == domain.AgentWorking }); a.AsksLeader {
		t.Error("it still asks its leader")
	}
	h.rests(1)
	h.pass(c, time.Minute)
	if p, _ := h.pasted(1); len(p) != 0 {
		t.Errorf("told %q", p)
	}
}

func TestOnlyWhatIsSurelyNoPermissionIsForAnAgent(t *testing.T) {
	t.Parallel()
	permission := pickOne("Run rm?")
	permission.Kind = domain.QuestionPermission
	for name, ask := range map[string]func(*harness){
		"a permission":                    func(h *harness) { h.asks(2, "r1", agent.Permission, permission) },
		"a permission taken for a choice": func(h *harness) { h.asks(2, "r1", agent.Permission, pickOne("Run rm?")) },
		"a choice said to be neither":     func(h *harness) { h.asks(2, "r1", agent.Input, permission) },
	} {
		t.Run(name, func(t *testing.T) {
			h, c := atWork(t)
			ask(h)
			a := c.agentUntil(2, func(a domain.Agent) bool { return a.State == domain.AgentBlocked })
			if a.AsksLeader {
				t.Error("it is for the leader")
			}
			c.statusIs("needs you")
			if a.Question != nil {
				r := result(t, c.c.Request(domain.AnswerAgent{Pane: 2, Question: a.Question.ID, Answers: []domain.Answer{{Picks: []int{1}}}, From: 1}))
				if !errors.Is(r.Err, domain.ErrOnlyUser) {
					t.Errorf("an agent may answer: %v", r.Err)
				}
			}
			h.pass(c, time.Minute)
			if p, _ := h.pasted(1); len(p) != 0 {
				t.Errorf("the leader was told %q", p)
			}
		})
	}
}

func TestAQuestionThatFloeCannotReadIsTheUsers(t *testing.T) {
	t.Parallel()
	h, c := atWork(t)
	h.agents[2].says(observed.Asked{Request: "r1", Kind: agent.Input, Text: "Which format?"})
	c.agentUntil(2, func(a domain.Agent) bool { return a.State == domain.AgentBlocked })
	h.pass(c, domain.QuestionGrace+time.Second)
	c.agentUntil(2, asksUser)
	c.statusIs("needs you")
}

func TestAQuestionIsNotLostWithItsLeader(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (*harness, *testClient) {
		h, c := atWork(t)
		h.asks(2, "r1", agent.Input, pickOne("Which format?"))
		h.types(1, 1, "Which format?")
		c.agentUntil(2, asksLeader)
		return h, c
	}
	t.Run("whose window closes", func(t *testing.T) {
		h, c := setup(t)
		viewer := h.open()
		viewer.apply(domain.CloseWindow{ID: 1})
		c.agentUntil(2, asksUser)
		c.statusIs("needs you")
	})
	t.Run("whose turn fails", func(t *testing.T) {
		h, c := setup(t)
		h.fails(1, observed.TurnEnded{How: agent.Failed, Why: "overloaded"})
		c.agentUntil(2, asksUser)
		h.works(1)
		c.agentUntil(2, asksLeader)
		h.rests(1)
		h.types(1, 2, "Which format?")
	})
	t.Run("that asks something itself", func(t *testing.T) {
		h, c := setup(t)
		h.agentIs(1, domain.AgentBlocked, "Allow it?")
		c.agentUntil(1, asksUser)
		h.pass(c, time.Minute)
		c.agentUntil(2, asksLeader)
	})
}

func TestALeaderThatWaitsIsAskedAtOnce(t *testing.T) {
	t.Parallel()
	h, c := atWork(t)
	h.works(1)
	reply := c.c.Request(domain.ShowTask{Name: "api", Wait: true, From: 1})
	other := h.connect()
	others := other.c.Request(domain.ShowTask{Name: "api", Wait: true})
	h.asks(2, "r1", agent.Input, pickOne("Which format?"))
	if r := result(t, reply); !strings.Contains(r.Asked, "floe agent answer") || !strings.Contains(r.Asked, "Which format?") {
		t.Fatalf("got %+v", r)
	}
	h.rests(1)
	h.pass(c, time.Minute)
	if p, _ := h.pasted(1); len(p) != 0 {
		t.Errorf("told again: %q", p)
	}
	select {
	case r := <-others:
		t.Errorf("someone else's wait ended with %+v", r)
	default:
	}
}

func TestAHelperWithoutATaskAsksTheUser(t *testing.T) {
	t.Parallel()
	h, c := atWork(t)
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "ok"})
	h.pass(c, time.Minute)
	h.rests(2)
	h.pass(c, time.Minute)
	h.works(2)
	h.asks(2, "r1", agent.Input, pickOne("Which format?"))
	c.agentUntil(2, asksUser)
}

func TestWhatTheUsersAgentAsksIsTheUsers(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it"})
	h.types(2, 1, "build it")
	if p, _ := h.pasted(2); strings.Contains(p[0], "Do not ask the user") {
		t.Errorf("told of a leader it has not: %q", p[0])
	}
	h.works(2)
	h.asks(2, "r1", agent.Input, pickOne("Which format?"))
	c.agentUntil(2, asksUser)
}

func TestOneThatLeadsBelowAnotherIsAskedByItsOwnAgents(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	viewer := h.open()
	viewer.apply(domain.SplitWindow{Dir: domain.Down})
	viewer.layoutUntil(windows(3))
	h.host.setBusy(3, true)
	h.agentIs(3, domain.AgentIdle, "")
	c.must(domain.GiveTask{Pane: 3, Name: "css", Prompt: "style it", From: 2})
	h.types(3, 1, "style it")
	h.works(3)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(2)

	h.asks(3, "r1", agent.Input, pickOne("Which color?"))
	c.agentUntil(3, asksLeader)
	h.rests(2)
	h.types(2, 2, "Which color?")
	if p, _ := h.pasted(1); len(p) != 0 {
		t.Errorf("the one above was told %q", p)
	}

	// About its own task it asks the one above, and after that the user.
	h.works(2)
	h.asks(2, "r2", agent.Input, pickOne("Which format?"))
	h.types(1, 1, "Which format?")
	h.agents[2].says(observed.Settled{Request: "r2"})
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "ok"})
	h.rests(2)
	h.works(2)
	h.asks(2, "r3", agent.Input, pickOne("Which goal?"))
	c.agentUntil(2, asksUser)
	c.agentUntil(3, asksLeader)
}

func TestAQuestionIsTheUsersWhileFloeCannotReachItsLeader(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	viewer := twoWindows(h)
	c := h.connect()
	h.host.setBusy(1, true)
	h.host.setBusy(2, true)
	h.looks(domain.AgentWorking, false)
	agentOf(t, viewer, 1, inState(domain.AgentWorking))
	h.agentIs(2, domain.AgentIdle, "")
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(2)
	h.asks(2, "r1", agent.Input, pickOne("Which format?"))
	c.agentUntil(2, asksLeader)
	h.clock.advance(time.Minute)
	h.looks(domain.AgentQuiet, false)
	c.agentUntil(1, inState(domain.AgentQuiet))
	c.agentUntil(2, asksUser)

	h.looks(domain.AgentIdle, true)
	c.agentUntil(2, asksLeader)
	h.types(1, 1, "Which format?")
}

// answerAs answers what the agent in pane 2 asks, from a pane or with 0 as the user, and
// has that agent take the answer.
func answerAs(t *testing.T, h *harness, c *testClient, from domain.PaneID, q *domain.Question, pick int) {
	t.Helper()
	// What floe typed there last is long enough ago by then.
	h.pass(c, time.Minute)
	reply := c.c.Request(domain.AnswerAgent{Pane: 2, Question: q.ID, Answers: []domain.Answer{{Picks: []int{pick}}}, From: from})
	asker := h.agents[2].c
	for passed := false; !passed; {
		select {
		case r := <-reply:
			t.Fatalf("it was not passed on: %v", r.Err)
		case ev := <-asker.c.Events():
			if p, ok := ev.(domain.PassAnswer); ok {
				if r := result(t, asker.c.Request(domain.AnswerPassed{ID: p.ID, How: domain.AnswerAccepted})); r.Err != nil {
					t.Fatal(r.Err)
				}
				passed = true
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the answer was neither passed on nor refused")
		}
	}
	if r := result(t, reply); r.Err != nil {
		t.Fatal(r.Err)
	}
}

func TestWhatALeaderAnswersForTheUserIsKeptWithTheJob(t *testing.T) {
	t.Parallel()
	h, c := atWork(t)
	h.asks(2, "r1", agent.Input, pickOne("Which format?"))
	q := c.agentUntil(2, asksLeader).Question
	// One that is refused is no answer.
	if r := result(t, c.c.Request(domain.AnswerAgent{Pane: 2, Question: q.ID, Answers: []domain.Answer{{Picks: []int{9}}}, From: 1})); r.Err == nil {
		t.Fatal("there is no ninth option")
	}
	answerAs(t, h, c, 1, q, 2)
	jobs := c.must(domain.ListJobs{}).Jobs
	if len(jobs) != 1 || len(jobs[0].Answers) != 1 {
		t.Fatalf("got %+v", jobs)
	}
	a := jobs[0].Answers[0]
	want := domain.AnsweredItem{Text: "Which format?", Options: []string{"1. CSV", "2. JSON"}, Answer: "2. JSON"}
	if a.Task != "api" || a.Asker != jobs[0].Tasks[0].Agent.Name || a.By != jobs[0].Leader.Name || a.At.IsZero() || len(a.Items) != 1 || !reflect.DeepEqual(a.Items[0], want) {
		t.Errorf("got %+v", a)
	}

	// What the user answers is in nobody's place.
	h.agents[2].says(observed.Settled{Request: "r1"})
	h.asks(2, "r2", agent.Input, pickOne("Which header?"))
	next := c.agentUntil(2, func(a domain.Agent) bool { return a.Question != nil && a.Question.ID != q.ID }).Question
	answerAs(t, h, c, 0, next, 1)
	if jobs := c.must(domain.ListJobs{}).Jobs; len(jobs[0].Answers) != 1 {
		t.Errorf("the user's own answer was kept: %+v", jobs[0].Answers)
	}
}

func TestAnAnswerToAnAgentWithoutATaskIsKeptNowhere(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	h.asks(2, "r1", agent.Input, pickOne("Which format?"))
	q := c.agentUntil(2, func(a domain.Agent) bool { return a.Question != nil }).Question
	answerAs(t, h, c, 1, q, 1)
	if jobs := c.must(domain.ListJobs{}).Jobs; len(jobs) != 0 {
		t.Errorf("got %+v", jobs)
	}
}

func TestAnAnswerToAnAgentWhoseTaskIsStuckIsKeptToo(t *testing.T) {
	t.Parallel()
	h, c := atWork(t)
	c.must(domain.EndTask{From: 2, State: domain.TaskStuck, Report: "which format?"})
	// In a later turn the question is no longer about the task that it has just ended.
	h.pass(c, time.Minute)
	h.rests(2)
	h.pass(c, time.Minute)
	h.works(2)
	h.asks(2, "r1", agent.Input, pickOne("Which format?"))
	q := c.agentUntil(2, func(a domain.Agent) bool { return a.Question != nil }).Question
	answerAs(t, h, c, 1, q, 1)
	jobs := c.must(domain.ListJobs{}).Jobs
	if len(jobs) != 1 || len(jobs[0].Answers) != 1 || jobs[0].Answers[0].Task != "api" || jobs[0].Answers[0].Items[0].Answer != "1. CSV" {
		t.Errorf("got %+v", jobs)
	}
}
