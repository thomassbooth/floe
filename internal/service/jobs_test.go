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

func (c *testClient) job(name string) domain.Job {
	c.t.Helper()
	return c.must(domain.ShowJob{Name: name}).Jobs[0]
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

func TestAJobIsHandedOverAndItsGiverTold(t *testing.T) {
	h, c := crew(t)
	h.works(1)
	c.must(domain.GiveJob{Pane: 2, Name: "api", Task: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(2)
	c.must(domain.EndJob{From: 2, State: domain.JobDone, Report: "GET /x"})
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
	h, c := crew(t)
	h.works(1)
	c.must(domain.GiveJob{Pane: 2, Name: "api", Task: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(2)
	waited := c.c.Request(domain.ShowJob{Name: "api", Wait: true, From: 1})
	c.must(domain.EndJob{From: 2, State: domain.JobDone, Report: "GET /x"})
	if r := result(t, waited); r.Err != nil || r.Jobs[0].Report != "GET /x" {
		t.Fatalf("got %+v", r)
	}
	h.rests(1)
	h.pass(c, time.Minute)
	if p, _ := h.pasted(1); len(p) != 0 {
		t.Fatalf("told again: %q", p)
	}
}

func TestAnAgentThatRestsIsRemindedOnceThenItsJobStops(t *testing.T) {
	h, c := crew(t)
	c.must(domain.GiveJob{Pane: 2, Name: "api", Task: "build it"})
	h.types(2, 1, "build it")
	h.works(2)
	h.rests(2)
	h.pass(c, jobGrace)
	h.types(2, 2, "still open")
	h.works(2)
	h.rests(2)
	h.pass(c, jobGrace)
	if j := c.job("api"); j.State != domain.JobStopped {
		t.Fatalf("the job is %s", j.State)
	}
	h.types(2, 2, "still open")
}

func TestAJobGoesOnWhileItsAgentWaitsForWhatItLeftRunning(t *testing.T) {
	h, c := crew(t)
	c.must(domain.GiveJob{Pane: 2, Name: "api", Task: "build it", From: 1})
	h.types(2, 1, "build it")
	leaves := func(running bool) {
		h.works(2)
		h.clock.advance(time.Millisecond)
		h.agents[2].says(observed.TurnEnded{How: agent.Completed, Waits: running})
	}
	leaves(true)
	h.pass(c, jobGrace)
	h.types(2, 2, "still open")
	leaves(true)
	h.pass(c, time.Hour)
	if j := c.job("api"); j.State != domain.JobWorking {
		t.Fatalf("the job is %s while its agent waits for its tests: %q", j.State, j.Report)
	}
	if p, _ := h.pasted(1); len(p) != 0 {
		t.Fatalf("its giver was told %q", p)
	}
	// What it waited for wakes it, and it rests with nothing left to wait for.
	leaves(false)
	h.pass(c, jobGrace)
	if j := c.job("api"); j.State != domain.JobStopped {
		t.Fatalf("the job is %s", j.State)
	}
	h.types(2, 2, "still open")
}

func TestFloeTypesNothingIntoAnAgentThatNeedsSomeone(t *testing.T) {
	h, c := crew(t)
	c.must(domain.GiveJob{Pane: 2, Name: "api", Task: "build it"})
	h.types(2, 1, "build it")
	h.clock.advance(time.Millisecond)
	h.agentIs(2, domain.AgentBlocked, "Allow it?")
	h.pass(c, time.Hour)
	if j := c.job("api"); !j.NeedsYou || j.State != domain.JobWorking {
		t.Fatalf("got %+v", j)
	}
	h.types(2, 1, "build it")
}

func TestAJobWaitsForWhatSomeoneIsTyping(t *testing.T) {
	h, c := crew(t)
	h.clock.advance(time.Second)
	c.must(domain.Scripted{Pane: 2, Command: domain.SendKeys{Keys: []domain.Key{{Code: 'h', Text: "h"}}}})
	c.must(domain.GiveJob{Pane: 2, Name: "api", Task: "build it"})
	h.pass(c, time.Minute)
	if p, _ := h.pasted(2); len(p) != 0 {
		t.Fatalf("typed %q into a draft", p)
	}
	h.pass(c, draftGrace)
	h.types(2, 1, "build it")
}

func TestHowJobsStop(t *testing.T) {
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
		"exited": {func(h *harness) { h.agentIs(2, domain.AgentNone, "") }, jobGrace, "exited"},
		"closed": {func(h *harness) { h.host.Kill(2) }, 0, "closed"},
	} {
		t.Run(name, func(t *testing.T) {
			h, c := crew(t)
			c.must(domain.GiveJob{Pane: 2, Name: "api", Task: "build it", From: 1})
			h.types(2, 1, "build it")
			h.works(2)
			h.clock.advance(time.Millisecond)
			tc.does(h)
			eventually(t, func() bool {
				h.pass(c, tc.wait/4)
				return c.job("api").State == domain.JobStopped
			})
			if j := c.job("api"); !strings.Contains(j.Report, tc.want) {
				t.Fatalf("it stopped as %q", j.Report)
			}
			h.types(1, 1, "stopped")
			if p, _ := h.pasted(2); len(p) != 1 {
				t.Fatalf("typed %q", p)
			}
		})
	}
}

func TestAStuckJobGoesOnOnceItsAgentIsHelped(t *testing.T) {
	h, c := crew(t)
	c.must(domain.GiveJob{Pane: 2, Name: "api", Task: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(2)
	c.must(domain.EndJob{From: 2, State: domain.JobStuck, Report: "which port?"})
	h.types(1, 1, "> which port?")
	if j := c.job("api"); j.State != domain.JobStuck {
		t.Fatalf("the job is %s while its agent ends its turn", j.State)
	}
	h.rests(2)
	c.must(domain.PromptAgent{Pane: 2, Text: "8080"})
	h.works(2)
	if j := c.job("api"); j.State != domain.JobWorking {
		t.Fatalf("the job is %s", j.State)
	}
}

func TestJobsAreRefused(t *testing.T) {
	h, c := crew(t)
	h.host.setBusy(1, false)
	h.agentIs(1, domain.AgentNone, "")
	if r := result(t, c.c.Request(domain.GiveJob{Pane: 1, Name: "a", Task: "b"})); !errors.Is(r.Err, errNoAgentRunning) {
		t.Fatalf("got %v", r.Err)
	}
	if r := result(t, c.c.Request(domain.GiveJob{Pane: 99, Name: "a", Task: "b"})); !errors.Is(r.Err, errWindowGone) {
		t.Fatalf("got %v", r.Err)
	}
	if r := result(t, c.c.Request(domain.EndJob{From: 2, State: domain.JobDone, Report: "x"})); r.Err == nil {
		t.Fatal("ended a job there is not")
	}
	c.must(domain.GiveJob{Pane: 2, Name: "a", Task: "b"})
	waited := c.c.Request(domain.ShowJob{Name: "a", Wait: true})
	c.must(domain.DropJob{Name: "a"})
	if r := result(t, waited); !errors.Is(r.Err, domain.ErrJobDropped) {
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
	jobs := &fakeJobs{loaded: []domain.Job{{
		ID: 4, Name: "api", Task: "build it", State: domain.JobWorking, Begun: time.Unix(1, 0),
		Agent: domain.Party{Name: "server", Session: "work", Window: 2},
	}}}
	h := startWith(t, newFakeHost(), Options{Jobs: jobs, Store: &fakeStore{loaded: []domain.SavedSession{{
		Name: "work", Area: domain.Rect{W: 80, H: 24},
		Windows: []domain.SavedWindow{{ID: 2, Name: "server", Frame: domain.Rect{W: 80, H: 24}}},
	}}}})
	c := h.connect()
	if j := c.job("api"); j.State != domain.JobStopped || j.Agent.Pane != 1 {
		t.Fatalf("got %+v", j)
	}
	c.must(domain.EndJob{From: 1, State: domain.JobDone, Report: "done after all"})
	eventually(t, func() bool {
		jobs.mu.Lock()
		defer jobs.mu.Unlock()
		return len(jobs.saved) == 1 && jobs.saved[0].Report == "done after all"
	})
}

func TestAJobShowsThatItsAgentWentQuiet(t *testing.T) {
	h := start(t, newFakeHost())
	c := h.open()
	h.host.setBusy(1, true)
	h.looks(domain.AgentIdle, true)
	agentOf(t, c, 1, inState(domain.AgentIdle))
	script := h.connect()
	script.must(domain.GiveJob{Pane: 1, Name: "api", Task: "build it"})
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
	if j := script.job("api"); j.Status() != "quiet" || j.State != domain.JobWorking {
		t.Fatalf("got %+v", j)
	}
	h.types(1, 1, "build it")
}

func TestWatchingClientsAreToldOfJobs(t *testing.T) {
	h, c := crew(t)
	next := func(w *testClient, state domain.JobState) domain.Job {
		t.Helper()
		for {
			if ev, ok := w.next().(domain.JobsChanged); ok && len(ev.Jobs) == 1 && ev.Jobs[0].State == state {
				return ev.Jobs[0]
			}
		}
	}
	first := h.ask()
	first.apply(domain.Watch{})
	h.works(1)
	c.must(domain.GiveJob{Pane: 2, Name: "api", Task: strings.Repeat("é", 3*maxJobText), From: 1})
	h.works(2)
	if j := next(first, domain.JobWorking); len([]rune(j.Task)) != maxJobText {
		t.Errorf("a long task is sent as %d runes", len([]rune(j.Task)))
	}
	c.must(domain.EndJob{From: 2, State: domain.JobStuck, Report: "which port?"})
	if j := next(first, domain.JobStuck); j.Report != "which port?" {
		t.Errorf("the report is %q", j.Report)
	}
	// One that comes later has them too.
	late := h.ask()
	late.apply(domain.Watch{})
	next(late, domain.JobStuck)
	if j := c.job("api"); len([]rune(j.Task)) != 3*maxJobText {
		t.Errorf("floe job show has %d runes of the task", len([]rune(j.Task)))
	}
}

func TestAJobTakenUpAfterAStuckOneLeavesThatStuck(t *testing.T) {
	h, c := crew(t)
	c.must(domain.GiveJob{Pane: 2, Name: "api", Task: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(2)
	c.must(domain.EndJob{From: 2, State: domain.JobStuck, Report: "which port?"})
	h.rests(2)
	c.must(domain.GiveJob{Pane: 2, Name: "docs", Task: "write them", From: 1})
	h.types(2, 2, "write them")
	h.works(2)
	if j := c.job("api"); j.State != domain.JobStuck {
		t.Fatalf("the first job is %s", j.State)
	}
	c.must(domain.EndJob{From: 2, State: domain.JobDone, Report: "wrote them"})
	if api, docs := c.job("api"), c.job("docs"); api.State != domain.JobStuck || docs.Report != "wrote them" {
		t.Fatalf("got %+v and %+v", api, docs)
	}
}

func TestFloeWaitsForADraftBegunWhileTheAgentWorked(t *testing.T) {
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
			c.must(domain.GiveJob{Pane: 2, Name: "api", Task: "build it", From: 1})
			h.types(2, 1, "build it")
			h.works(1)
			for _, cmd := range tc.does {
				c.must(cmd)
			}
			before, _ := h.pasted(1)
			c.must(domain.EndJob{From: 2, State: domain.JobDone, Report: "ok"})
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
	h, c := crew(t)
	c.must(domain.GiveJob{Pane: 2, Name: "api", Task: "build it", From: 1})
	h.types(2, 1, "build it")
	h.works(1)
	h.clock.advance(time.Millisecond)
	h.agentIs(1, domain.AgentBlocked, "Allow it?")
	c.must(domain.Scripted{Pane: 1, Command: domain.SendKeys{Keys: []domain.Key{{Code: '1', Text: "1"}}}})
	h.works(1)
	c.must(domain.EndJob{From: 2, State: domain.JobDone, Report: "ok"})
	h.rests(1)
	h.types(1, 1, "is done")
}

func TestAFirstPromptIsKeptWhileTheAgentAsksSomething(t *testing.T) {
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
	t.Run("typed once, before a job", func(t *testing.T) {
		h, c := blocked(t)
		c.must(domain.GiveJob{Pane: 2, Name: "api", Task: "build it"})
		if j := c.job("api"); !j.NeedsYou || j.State != domain.JobWaiting {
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

func TestAJobThatWaitsNeedsNobodyForWhatItsAgentAsksOfAnother(t *testing.T) {
	h, c := crew(t)
	c.must(domain.GiveJob{Pane: 2, Name: "api", Task: "build it"})
	h.types(2, 1, "build it")
	c.must(domain.GiveJob{Pane: 2, Name: "docs", Task: "write them"})
	h.clock.advance(time.Millisecond)
	h.agentIs(2, domain.AgentBlocked, "Allow it?")
	if api, docs := c.job("api"), c.job("docs"); !api.NeedsYou || docs.NeedsYou {
		t.Fatalf("got %+v and %+v", api, docs)
	}
}
