package service

import (
	"bytes"
	"context"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/queue"
)

type fakeProcesses struct {
	mu      sync.Mutex
	watched []lifecycle.Process
	over    *queue.Unbounded[lifecycle.Process]
}

func (f *fakeProcesses) Watch(p lifecycle.Process) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.watched = append(f.watched, p)
}
func (f *fakeProcesses) Ended() <-chan struct{}         { return f.over.Ready() }
func (f *fakeProcesses) TakeEnded() []lifecycle.Process { return f.over.Drain() }

func (f *fakeProcesses) watches() []lifecycle.Process {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]lifecycle.Process(nil), f.watched...)
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// compared is a service with an agent in pane 1 that says all it does twice,
// as a report and as an observation.
type compared struct {
	*harness
	viewer, script *testClient
	processes      *fakeProcesses
	log            *syncBuffer
	seq            int64
	marks          int
}

func startCompared(t *testing.T) *compared {
	t.Helper()
	c := &compared{processes: &fakeProcesses{over: queue.New[lifecycle.Process]()}, log: &syncBuffer{}}
	was := log.Writer()
	log.SetOutput(c.log)
	ctx, cancel := context.WithCancel(context.Background())
	clk := &clock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	host := newFakeHost()
	c.harness = &harness{t: t, host: host, clock: clk, cancel: cancel, errc: make(chan error, 1)}
	c.svc = New(host, Options{Title: "sh", Now: clk.Now, After: clk.After, Processes: c.processes})
	go func() { c.errc <- c.svc.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		_ = c.stopped()
		log.SetOutput(was)
	})
	c.viewer = c.open()
	c.script = c.connect()
	return c
}

func (c *compared) report(st domain.AgentState) {
	c.t.Helper()
	c.seq++
	if err := result(c.t, c.script.c.Request(domain.ReportAgent{Pane: 1, Kind: "robot", State: st, Seq: c.seq})).Err; err != nil {
		c.t.Fatal(err)
	}
	c.settle()
}

// settle waits until the last request is dealt with in full, which is after its
// answer: only then does the next one begin.
func (c *compared) settle() {
	c.t.Helper()
	result(c.t, c.script.c.Request(domain.ListWindows{}))
}

func robot(pid int) lifecycle.Origin {
	return lifecycle.Origin{Harness: "claude", Window: "1", Process: lifecycle.Process{PID: pid, Started: 1}}
}

func (c *compared) observe(who lifecycle.Origin, what ...lifecycle.Claim) {
	c.t.Helper()
	var all []lifecycle.Observation
	for _, w := range what {
		c.clock.advance(time.Millisecond)
		all = append(all, lifecycle.Observation{Who: who, At: c.clock.Now(), What: w})
	}
	if err := result(c.t, c.script.c.Request(domain.ObserveAgent{Observations: all})).Err; err != nil {
		c.t.Fatal(err)
	}
	c.settle()
}

// logs waits until all that came before is dealt with, and checks what was
// logged since last time.
func (c *compared) logs(when string, want ...string) {
	c.t.Helper()
	// What came by other ways than a request may not be in yet, so a timer that
	// is due is only sure to have run once the next event has.
	deadline := time.Now().Add(2 * time.Second)
	for {
		c.marks++
		c.viewer.stateAfter(c.harness, 1, strings.Repeat("m", c.marks))
		got := c.log.String()
		if strings.Count(got, "\n") >= len(want) && len(want) > 0 || time.Now().After(deadline) || len(want) == 0 && c.marks%5 == 0 {
			if n := strings.Count(got, "\n"); n != len(want) {
				c.t.Fatalf("%s: %d lines logged, want %d:\n%s", when, n, len(want), got)
			}
			for i, line := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
				if len(want) > 0 && !strings.Contains(line, want[i]) {
					c.t.Fatalf("%s: logged %q, want %q in it", when, line, want[i])
				}
			}
			c.log.mu.Lock()
			c.log.b.Reset()
			c.log.mu.Unlock()
			return
		}
	}
}

func TestWhereTheTwoAgreeNothingIsLogged(t *testing.T) {
	c := startCompared(t)
	r := robot(10)
	c.report(domain.AgentIdle)
	c.observe(r, lifecycle.Began{})
	c.clock.advance(time.Minute)
	c.report(domain.AgentWorking)
	c.clock.advance(apartAfter / 2) // the hooks came apart
	c.observe(r, lifecycle.PromptTaken{})
	c.clock.advance(time.Minute)
	c.report(domain.AgentNone)
	c.observe(r, lifecycle.Ended{Reason: agent.Finished})
	c.clock.advance(time.Minute)
	c.logs("all along")
}

func TestWhereTheTwoStayApartIsLogged(t *testing.T) {
	c := startCompared(t)
	r := robot(10)
	c.report(domain.AgentWorking)
	c.observe(r, lifecycle.Began{}, lifecycle.PromptTaken{})
	c.clock.advance(time.Minute)
	c.logs("both work")

	c.observe(r, lifecycle.Asked{Kind: agent.Permission, Text: "secret plans"})
	c.clock.advance(apartAfter)
	c.logs("one asks", "agent in pane 1: shown as working, but by its lifecycle blocked; last heard lifecycle.Asked 1s ago; screen says none")
	c.clock.advance(time.Minute)
	c.logs("still so")

	c.observe(r, lifecycle.Settled{}, lifecycle.TurnEnded{How: agent.Completed})
	c.clock.advance(apartAfter)
	c.logs("apart in another way", "shown as working, but by its lifecycle idle")
	c.report(domain.AgentIdle)
	c.logs("one again", "agent in pane 1: both say idle, after 1m2.002s apart")
}

func TestASubagentOnlyOneKnowsOfIsLogged(t *testing.T) {
	c := startCompared(t)
	r := robot(10)
	c.report(domain.AgentWorking)
	c.observe(r, lifecycle.Began{}, lifecycle.PromptTaken{})
	child := r
	child.Child = "a1"
	c.observe(child, lifecycle.Began{})
	c.clock.advance(apartAfter)
	c.logs("a child", "shown as working, but by its lifecycle working (subagents: 1)")
	// Closing its window ends the matter.
	c.viewer.apply(domain.SplitWindow{Dir: domain.Right})
	c.viewer.apply(domain.CloseWindow{ID: 1})
	c.viewer.layoutUntil(func(s domain.Snapshot) bool { return len(s.Windows) == 1 && s.Windows[0].Pane != 1 })
	late := lifecycle.Observation{Who: robot(11), At: c.clock.Now(), What: lifecycle.Began{}}
	if err := result(t, c.script.c.Request(domain.ObserveAgent{Observations: []lifecycle.Observation{late}})).Err; err != errWindowGone {
		t.Errorf("news from a closed window: %v, want it refused", err)
	}
	c.clock.advance(time.Minute)
	for range 20 { // a timer that is due gets its turn among these
		c.settle()
	}
	if got := c.log.String(); got != "" {
		t.Errorf("logged of a closed window: %s", got)
	}
}

func TestAnAgentWhoseProcessEndsIsGone(t *testing.T) {
	c := startCompared(t)
	r := robot(10)
	c.report(domain.AgentWorking)
	c.observe(r, lifecycle.Began{}, lifecycle.PromptTaken{})
	c.observe(r, lifecycle.ToolBegan{Call: "t", Tool: "Bash"})
	if got := c.processes.watches(); len(got) != 1 || got[0] != r.Process {
		t.Fatalf("watches %v, want its process once", got)
	}
	c.processes.over.Push(r.Process)
	c.logs("not yet")
	c.clock.advance(apartAfter)
	c.logs("it was killed", "shown as working, but by its lifecycle none")
	// The screen shows it too, in the end.
	c.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, AtPrompt: true})
	c.logs("back at the shell", "both say none")
}

func TestAnAgentKnownFromItsScreenAloneIsTheSameToBoth(t *testing.T) {
	c := startCompared(t)
	for _, st := range []domain.AgentState{domain.AgentIdle, domain.AgentWorking, domain.AgentBlocked, domain.AgentWorking, domain.AgentIdle} {
		c.seeAgent(1, st, false)
		c.logs("as it goes")
		c.clock.advance(time.Minute)
		c.logs("a while later")
	}
	c.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, AtPrompt: true})
	c.logs("it exits")
	c.clock.advance(time.Minute)
	c.logs("long gone")

}

func TestAnAgentThatReportsStatesAloneIsTheSameToBoth(t *testing.T) {
	c := startCompared(t)
	robot := lifecycle.Origin{Harness: "robot", Window: "1"}
	for _, says := range []struct {
		state domain.AgentState
		claim lifecycle.Claim
	}{
		{domain.AgentWorking, lifecycle.NowIs{Status: agent.StatusWorking}},
		{domain.AgentBlocked, lifecycle.NowIs{Status: agent.StatusNeedsInput}},
		{domain.AgentIdle, lifecycle.NowIs{Status: agent.StatusIdle}},
		{domain.AgentNone, lifecycle.Ended{Reason: agent.Finished}},
		{domain.AgentWorking, lifecycle.NowIs{Status: agent.StatusWorking}},
	} {
		c.report(says.state)
		c.observe(robot, says.claim)
		c.clock.advance(time.Minute)
		c.logs("it is " + says.state.String())
	}
	if got := c.processes.watches(); len(got) > 0 {
		t.Errorf("watches %v, which may not be the agent", got)
	}
	// It never says that it exits.
	c.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, AtPrompt: true})
	c.logs("back at the shell")
	c.clock.advance(time.Minute)
	c.logs("long gone")
}

func TestWhatTheScreenShowsCountsAsShown(t *testing.T) {
	c := startCompared(t)
	c.seeAgent(1, domain.AgentIdle, true)
	c.observe(robot(10), lifecycle.Began{})
	c.logs("it has not reported yet")
	c.clock.advance(time.Minute)
	c.logs("nor later")
}

func TestEachWindowIsLoggedInItsOwnTime(t *testing.T) {
	c := startCompared(t)
	c.viewer.apply(domain.SplitWindow{Dir: domain.Right})
	c.viewer.layoutUntil(windows(2))
	other := robot(20)
	other.Window = "2"
	c.observe(robot(10), lifecycle.Began{})
	c.clock.advance(apartAfter / 2)
	c.observe(other, lifecycle.Began{})
	c.clock.advance(apartAfter / 2)
	c.logs("the first", "agent in pane 1: shown as none, but by its lifecycle idle")
	c.clock.advance(apartAfter)
	c.logs("the second", "agent in pane 2")
}
