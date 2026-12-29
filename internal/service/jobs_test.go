package service

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// crew is a lead in pane 1 and a helper in pane 2, both at rest.
func crew(t *testing.T) (*harness, *testClient) {
	t.Helper()
	h := start(t, newFakeHost())
	twoWindows(h)
	script := h.connect()
	for _, pane := range []domain.PaneID{1, 2} {
		h.host.setBusy(pane, true)
		h.agentIs(pane, domain.AgentIdle, "")
	}
	return h, script
}

func (c *testClient) must(cmd domain.Command) domain.Result {
	c.t.Helper()
	r := result(c.t, c.c.Request(cmd))
	if r.Err != nil {
		c.t.Fatal(r.Err)
	}
	return r
}

func (c *testClient) task(name string) domain.Task {
	c.t.Helper()
	return *c.must(domain.ShowTask{Name: name}).Task
}

// types waits for the nth thing pasted in a pane.
func (h *harness) types(pane domain.PaneID, n int, want string) {
	h.t.Helper()
	eventually(h.t, func() bool { p, _ := h.pasted(pane); return len(p) >= n })
	if p, _ := h.pasted(pane); len(p) != n || !strings.Contains(p[n-1], want) {
		h.t.Fatalf("typed %q into %d, want %d things and the last with %q", p, pane, n, want)
	}
}

// pass lets time go by once the service has set its timers.
func (h *harness) pass(c *testClient, d time.Duration) {
	c.must(domain.ListJobs{})
	h.clock.advance(d)
	time.Sleep(10 * time.Millisecond)
	c.must(domain.ListJobs{})
}

func (h *harness) works(pane domain.PaneID) {
	h.t.Helper()
	h.clock.advance(time.Millisecond)
	h.agentIs(pane, domain.AgentWorking, "")
}

func (h *harness) rests(pane domain.PaneID) {
	h.t.Helper()
	h.clock.advance(time.Millisecond)
	h.agentIs(pane, domain.AgentIdle, "")
}

func TestATaskIsHandedOverAndItsGiverTold(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	h.works(1)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(2)
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "GET /x"})
	h.rests(2)
	h.pass(c, time.Second)
	if p, _ := h.pasted(1); len(p) != 0 {
		t.Fatalf("the lead was told while it works: %q", p)
	}
	h.rests(1)
	h.types(1, 1, "> GET /x")
	h.pass(c, time.Hour)
	h.types(1, 1, "> GET /x")
}

func TestAWaitingGiverIsNotToldTwice(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	h.works(1)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(2)
	waited := c.c.Request(domain.ShowTask{Name: "api", Wait: true, From: 1})
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "GET /x"})
	if r := result(t, waited); r.Err != nil || r.Task.Report != "GET /x" {
		t.Fatalf("got %+v", r)
	}
	h.rests(1)
	h.pass(c, time.Minute)
	if p, _ := h.pasted(1); len(p) != 0 {
		t.Fatalf("told again: %q", p)
	}
}

func TestAnAgentThatRestsIsRemindedOnceThenItsTaskStops(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it"})
	h.types(2, 1, "build it")
	h.works(2)
	h.rests(2)
	h.pass(c, taskGrace)
	h.types(2, 2, "still open")
	h.works(2)
	h.rests(2)
	h.pass(c, taskGrace)
	if j := c.task("api"); j.State != domain.TaskStopped {
		t.Fatalf("the task is %s", j.State)
	}
	h.types(2, 2, "still open")
}

func TestATaskGoesOnWhileItsAgentWaitsForWhatItLeftRunning(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	leaves := func(running bool) {
		h.works(2)
		h.clock.advance(time.Millisecond)
		h.agents[2].says(observed.TurnEnded{How: agent.Completed, Waits: running})
	}
	leaves(true)
	h.pass(c, taskGrace)
	h.types(2, 2, "still open")
	leaves(true)
	h.pass(c, time.Hour)
	if j := c.task("api"); j.State != domain.TaskWorking {
		t.Fatalf("the task is %s while its agent waits for its tests: %q", j.State, j.Report)
	}
	if p, _ := h.pasted(1); len(p) != 0 {
		t.Fatalf("its giver was told %q", p)
	}
	// What it waited for wakes it, and it rests with nothing left to wait for.
	leaves(false)
	h.pass(c, taskGrace)
	if j := c.task("api"); j.State != domain.TaskStopped {
		t.Fatalf("the task is %s", j.State)
	}
	h.types(2, 2, "still open")
}

func TestFloeTypesNothingIntoAnAgentThatNeedsSomeone(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it"})
	h.types(2, 1, "build it")
	h.clock.advance(time.Millisecond)
	h.agentIs(2, domain.AgentBlocked, "Allow it?")
	h.pass(c, time.Hour)
	if j := c.task("api"); !j.NeedsYou || j.State != domain.TaskWorking {
		t.Fatalf("got %+v", j)
	}
	h.types(2, 1, "build it")
}

func TestATaskWaitsForWhatSomeoneIsTyping(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	h.clock.advance(time.Second)
	c.must(domain.Scripted{Pane: 2, Command: domain.SendKeys{Keys: []domain.Key{{Code: 'h', Text: "h"}}}})
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it"})
	h.pass(c, time.Minute)
	if p, _ := h.pasted(2); len(p) != 0 {
		t.Fatalf("typed %q into a draft", p)
	}
	h.pass(c, draftGrace)
	h.types(2, 1, "build it")
}

func TestHowTasksStop(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		does func(*harness)
		wait time.Duration
		want string
	}{
		"failed": {func(h *harness) {
			h.agents[2].says(observed.TurnEnded{How: agent.Failed, Why: "overloaded"})
		}, 0, "its turn failed"},
		"interrupted": {func(h *harness) {
			h.agents[2].says(observed.TurnEnded{How: agent.Interrupted})
		}, interruptedGrace, "interrupted"},
		"exited": {func(h *harness) { h.agentIs(2, domain.AgentNone, "") }, taskGrace, "exited"},
		"closed": {func(h *harness) { h.host.Kill(2) }, 0, "closed"},
	} {
		t.Run(name, func(t *testing.T) {
			h, c := crew(t)
			c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
			h.types(2, 1, "build it")
			h.works(2)
			h.clock.advance(time.Millisecond)
			tc.does(h)
			eventually(t, func() bool {
				h.pass(c, tc.wait/4)
				return c.task("api").State == domain.TaskStopped
			})
			if j := c.task("api"); !strings.Contains(j.Report, tc.want) {
				t.Fatalf("it stopped as %q", j.Report)
			}
			h.types(1, 1, "stopped")
			if p, _ := h.pasted(2); len(p) != 1 {
				t.Fatalf("typed %q", p)
			}
		})
	}
}

func TestAStuckTaskGoesOnOnceItsAgentIsHelped(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(2)
	c.must(domain.EndTask{From: 2, State: domain.TaskStuck, Report: "which port?"})
	h.types(1, 1, "> which port?")
	if j := c.task("api"); j.State != domain.TaskStuck {
		t.Fatalf("the task is %s while its agent ends its turn", j.State)
	}
	h.rests(2)
	c.must(domain.PromptAgent{Pane: 2, Text: "8080"})
	h.works(2)
	if j := c.task("api"); j.State != domain.TaskWorking {
		t.Fatalf("the task is %s", j.State)
	}
}

func TestTasksAreRefused(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	h.host.setBusy(1, false)
	h.agentIs(1, domain.AgentNone, "")
	if r := result(t, c.c.Request(domain.GiveTask{Pane: 1, Name: "a", Prompt: "b"})); !errors.Is(r.Err, errNoAgentRunning) {
		t.Fatalf("got %v", r.Err)
	}
	if r := result(t, c.c.Request(domain.GiveTask{Pane: 99, Name: "a", Prompt: "b"})); !errors.Is(r.Err, errWindowGone) {
		t.Fatalf("got %v", r.Err)
	}
	if r := result(t, c.c.Request(domain.EndTask{From: 2, State: domain.TaskDone, Report: "x"})); r.Err == nil {
		t.Fatal("ended a task there is not")
	}
	c.must(domain.GiveTask{Pane: 2, Name: "a", Prompt: "b"})
	waited := c.c.Request(domain.ShowTask{Name: "a", Wait: true})
	c.must(domain.DropTask{Name: "a"})
	if r := result(t, waited); !errors.Is(r.Err, domain.ErrTaskDropped) {
		t.Fatalf("got %v", r.Err)
	}
}

type fakeJobs struct {
	mu     sync.Mutex
	loaded []domain.Job
	saved  []domain.Job
}

func (s *fakeJobs) Load() ([]domain.Job, error) { return s.loaded, nil }
func (s *fakeJobs) Save(jobs []domain.Job) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = jobs
	return nil
}

func TestJobsComeBackWithTheirWindows(t *testing.T) {
	t.Parallel()
	jobs := &fakeJobs{loaded: []domain.Job{{ID: 1, Tasks: []domain.Task{{
		ID: 4, Name: "api", Prompt: "build it", State: domain.TaskWorking, Begun: time.Unix(1, 0),
		Agent: domain.Party{Name: "server", Session: "work", Window: 2},
	}}}}}
	h := startWith(t, newFakeHost(), Options{Jobs: jobs, Store: &fakeStore{loaded: []domain.SavedSession{{
		Name: "work", Area: domain.Rect{W: 80, H: 24},
		Windows: []domain.SavedWindow{{ID: 2, Name: "server", Frame: domain.Rect{W: 80, H: 24}}},
	}}}})
	c := h.connect()
	// Nobody started its agent but by hand, and floe has nothing to bring back.
	eventually(t, func() bool { return c.task("api").State == domain.TaskStopped })
	if j := c.task("api"); !strings.Contains(j.Report, "floe was restarted") || j.Agent.Pane != 1 {
		t.Fatalf("got %+v", j)
	}
	c.must(domain.EndTask{From: 1, State: domain.TaskDone, Report: "done after all"})
	eventually(t, func() bool {
		jobs.mu.Lock()
		defer jobs.mu.Unlock()
		return len(jobs.saved) == 1 && jobs.saved[0].Tasks[0].Report == "done after all"
	})
}

func TestATaskShowsThatItsAgentWentQuiet(t *testing.T) {
	t.Parallel()
	h := start(t, newFakeHost())
	c := h.open()
	h.host.setBusy(1, true)
	h.looks(domain.AgentIdle, true)
	agentOf(t, c, 1, inState(domain.AgentIdle))
	script := h.connect()
	script.must(domain.GiveTask{Pane: 1, Name: "api", Prompt: "build it"})
	h.types(1, 1, "build it")
	h.looks(domain.AgentWorking, false)
	eventually(t, func() bool {
		h.pass(script, blinkGrace)
		return script.must(domain.ListWindows{}).Windows[0].Agent.State == domain.AgentWorking
	})
	h.clock.advance(time.Minute)
	h.looks(domain.AgentQuiet, false)
	agentOf(t, c, 1, inState(domain.AgentQuiet))
	h.pass(script, time.Hour)
	if j := script.task("api"); j.Status() != "quiet" || j.State != domain.TaskWorking {
		t.Fatalf("got %+v", j)
	}
	h.types(1, 1, "build it")
}

func TestWatchingClientsAreToldOfJobs(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	next := func(w *testClient, state domain.TaskState) domain.Task {
		t.Helper()
		for {
			if ev, ok := w.next().(domain.JobsChanged); ok && len(ev.Jobs) == 1 && ev.Jobs[0].Tasks[0].State == state {
				return ev.Jobs[0].Tasks[0]
			}
		}
	}
	first := h.ask()
	first.apply(domain.Watch{})
	h.works(1)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: strings.Repeat("é", 3*maxTaskText), From: 1})
	h.works(2)
	if j := next(first, domain.TaskWorking); len([]rune(j.Prompt)) != maxTaskText {
		t.Errorf("a long task is sent as %d runes", len([]rune(j.Prompt)))
	}
	c.must(domain.EndTask{From: 2, State: domain.TaskStuck, Report: "which port?"})
	if j := next(first, domain.TaskStuck); j.Report != "which port?" {
		t.Errorf("the report is %q", j.Report)
	}
	// One that comes later has them too.
	late := h.ask()
	late.apply(domain.Watch{})
	next(late, domain.TaskStuck)
	if j := c.task("api"); len([]rune(j.Prompt)) != 3*maxTaskText {
		t.Errorf("floe task show has %d runes of the task", len([]rune(j.Prompt)))
	}
}

func TestATaskTakenUpAfterAStuckOneLeavesThatStuck(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(2)
	c.must(domain.EndTask{From: 2, State: domain.TaskStuck, Report: "which port?"})
	h.rests(2)
	c.must(domain.GiveTask{Pane: 2, Name: "docs", Prompt: "write them", From: 1})
	h.types(2, 2, "write them")
	h.works(2)
	if j := c.task("api"); j.State != domain.TaskStuck {
		t.Fatalf("the first task is %s", j.State)
	}
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "wrote them"})
	if api, docs := c.task("api"), c.task("docs"); api.State != domain.TaskStuck || docs.Report != "wrote them" {
		t.Fatalf("got %+v and %+v", api, docs)
	}
}

func TestFloeWaitsForADraftBegunWhileTheAgentWorked(t *testing.T) {
	t.Parallel()
	key := func(code rune, text string) domain.Command {
		return domain.Scripted{Pane: 1, Command: domain.SendKeys{Keys: []domain.Key{{Code: code, Text: text}}}}
	}
	for name, tc := range map[string]struct {
		does  []domain.Command
		waits bool
	}{
		"draft":          {[]domain.Command{key('h', "h")}, true},
		"sent":           {[]domain.Command{key('h', "h"), key(domain.KeyEnter, "")}, false},
		"no text":        {[]domain.Command{key(domain.KeyUp, "")}, false},
		"sent by script": {[]domain.Command{key('h', "h"), domain.PromptAgent{Pane: 1, Text: "go on"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			h, c := crew(t)
			c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
			h.types(2, 1, "build it")
			h.works(1)
			for _, cmd := range tc.does {
				c.must(cmd)
			}
			before, _ := h.pasted(1)
			c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "ok"})
			// A draft is as old as the turn is long.
			h.pass(c, time.Hour)
			h.rests(1)
			h.pass(c, time.Second)
			if tc.waits {
				if p, _ := h.pasted(1); len(p) != 0 {
					t.Fatalf("typed %q into a draft", p)
				}
				h.pass(c, draftGrace)
			}
			h.types(1, len(before)+1, "is done")
		})
	}
}

func TestADraftIsNotWhatAnswersAnAgent(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(1)
	h.clock.advance(time.Millisecond)
	h.agentIs(1, domain.AgentBlocked, "Allow it?")
	c.must(domain.Scripted{Pane: 1, Command: domain.SendKeys{Keys: []domain.Key{{Code: '1', Text: "1"}}}})
	h.works(1)
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "ok"})
	h.rests(1)
	h.types(1, 1, "is done")
}

func TestAFirstPromptIsKeptWhileTheAgentAsksSomething(t *testing.T) {
	t.Parallel()
	first := domain.PromptAgent{Pane: 2, Text: "lead them", First: true}
	blocked := func(t *testing.T) (*harness, *testClient) {
		h, c := crew(t)
		h.clock.advance(time.Millisecond)
		h.agentIs(2, domain.AgentBlocked, "Trust this folder?")
		if r := c.must(first); !r.PromptKept {
			t.Fatalf("got %+v", r)
		}
		h.pass(c, time.Hour)
		if p, _ := h.pasted(2); len(p) != 0 {
			t.Fatalf("typed %q into a question", p)
		}
		return h, c
	}
	t.Run("typed once, before a task", func(t *testing.T) {
		h, c := blocked(t)
		c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it"})
		if j := c.task("api"); !j.NeedsYou || j.State != domain.TaskWaiting {
			t.Fatalf("got %+v", j)
		}
		h.rests(2)
		h.types(2, 1, "lead them")
		h.works(2)
		h.rests(2)
		h.types(2, 2, "build it")
	})
	t.Run("not into a draft", func(t *testing.T) {
		h, c := blocked(t)
		h.works(2)
		c.must(domain.Scripted{Pane: 2, Command: domain.SendKeys{Keys: []domain.Key{{Code: 'h', Text: "h"}}}})
		h.rests(2)
		h.pass(c, time.Second)
		if p, _ := h.pasted(2); len(p) != 0 {
			t.Fatalf("typed %q into a draft", p)
		}
		h.pass(c, draftGrace)
		h.types(2, 1, "lead them")
	})
	t.Run("only one that rests is typed to at once", func(t *testing.T) {
		h, c := crew(t)
		if r := c.must(first); r.PromptKept {
			t.Fatalf("got %+v", r)
		}
		h.types(2, 1, "lead them")
		h.pass(c, time.Hour)
		h.types(2, 1, "lead them")
	})
}

func TestATaskThatWaitsNeedsNobodyForWhatItsAgentAsksOfAnother(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it"})
	h.types(2, 1, "build it")
	c.must(domain.GiveTask{Pane: 2, Name: "docs", Prompt: "write them"})
	h.clock.advance(time.Millisecond)
	h.agentIs(2, domain.AgentBlocked, "Allow it?")
	if api, docs := c.task("api"), c.task("docs"); !api.NeedsYou || docs.NeedsYou {
		t.Fatalf("got %+v and %+v", api, docs)
	}
}

func TestWholeJobs(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	h.works(1)
	c.must(domain.Scripted{Pane: 1, Command: domain.RenameWindow{Name: "export"}})
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	c.must(domain.GiveTask{Pane: 2, Name: "docs", Prompt: "write them", From: 1})
	waited := c.c.Request(domain.ShowJob{Name: "export", Wait: true, From: 1})
	h.works(2)
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "GET /x"})
	h.rests(2)
	h.types(2, 2, "write them")
	if r := c.must(domain.ShowJob{Name: "export"}); r.Task != nil || len(r.Jobs[0].Tasks) != 2 || r.Jobs[0].Status() != "working" {
		t.Fatalf("got %+v", r)
	}
	h.works(2)
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "wrote them"})
	if r := result(t, waited); r.Err != nil || r.Jobs[0].Done() != 2 {
		t.Fatalf("got %+v", r)
	}
	// It has the reports now, so they are not typed to it as well.
	h.rests(1)
	h.pass(c, time.Minute)
	if p, _ := h.pasted(1); len(p) != 0 {
		t.Fatalf("told again: %q", p)
	}
	c.must(domain.DropJob{Name: "export", From: 1})
	if r := c.must(domain.ListJobs{}); len(r.Jobs) != 0 {
		t.Fatalf("left: %+v", r.Jobs)
	}
}

func TestLookingAtAJobIsNotHearingWhatCameOfIt(t *testing.T) {
	t.Parallel()
	h, c := crew(t)
	h.works(1)
	c.must(domain.Scripted{Pane: 1, Command: domain.RenameWindow{Name: "export"}})
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it", From: 1})
	h.types(2, 1, "build it")
	c.must(domain.EndTask{From: 2, State: domain.TaskDone, Report: "GET /x"})
	c.must(domain.ShowJob{Name: "export", From: 1})
	h.rests(1)
	h.types(1, 1, "> GET /x")
}

func TestATaskStillAnswersToTheCommandsForJobs(t *testing.T) {
	t.Parallel()
	_, c := crew(t)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it"})
	if r := c.must(domain.ShowJob{Name: "api"}); r.Task == nil || r.Task.Prompt != "build it" {
		t.Fatalf("got %+v", r)
	}
	waited := c.c.Request(domain.ShowJob{Name: "api", Wait: true})
	if r := c.must(domain.DropJob{Name: "api"}); r.Task == nil || r.Task.Name != "api" {
		t.Fatalf("got %+v", r)
	}
	if r := result(t, waited); !errors.Is(r.Err, domain.ErrTaskDropped) {
		t.Fatalf("got %v", r.Err)
	}
	for _, cmd := range []domain.Command{domain.ShowJob{Name: "api"}, domain.DropJob{Name: "api"}} {
		if r := result(t, c.c.Request(cmd)); !errors.Is(r.Err, domain.ErrNoJob) {
			t.Errorf("%T of nothing: %v", cmd, r.Err)
		}
	}
}

func TestADroppedJobEndsTheWaitForIt(t *testing.T) {
	t.Parallel()
	_, c := crew(t)
	c.must(domain.GiveTask{Pane: 2, Name: "api", Prompt: "build it"})
	waited := c.c.Request(domain.ShowJob{Name: "you", Wait: true})
	c.must(domain.DropJob{Name: "you"})
	if r := result(t, waited); !errors.Is(r.Err, domain.ErrJobDropped) {
		t.Fatalf("got %v", r.Err)
	}
}

func TestDroppingATaskCalledAsAWindowLeavesThatWindowsJob(t *testing.T) {
	t.Parallel()
	_, c := crew(t)
	c.must(domain.Scripted{Pane: 1, Command: domain.RenameWindow{Name: "api"}})
	c.must(domain.GiveTask{Pane: 2, Name: "sub", Prompt: "x", From: 1})
	c.must(domain.GiveTask{Pane: 1, Name: "api", Prompt: "build it"})
	if r := c.must(domain.DropJob{Name: "api"}); r.Task == nil || r.Task.Name != "api" {
		t.Fatalf("got %+v", r)
	}
	if j := c.task("sub"); j.Name != "sub" {
		t.Fatalf("got %+v", j)
	}
}
